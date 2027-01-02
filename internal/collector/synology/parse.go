package synology

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/netip"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// devKey: a Synology collector reports one NAS.
const devKey = "nas"

func decode[T any](raw collector.Raw, file string) (*T, error) {
	b, ok := raw[file]
	if !ok {
		return nil, nil
	}
	var env Envelope[T]
	if err := json.Unmarshal(b, &env); err != nil {
		return nil, fmt.Errorf("synology %s: %w", file, err)
	}
	if !env.Success {
		return nil, nil
	}
	return env.Data, nil
}

var reVersion = regexp.MustCompile(`^DSM\s+`)

func parse(name string, raw collector.Raw, host string) (*collector.Snapshot, error) {
	snap := collector.NewSnapshot(name, Kind)
	info, err := decode[DSMInfo](raw, FileInfo)
	if err != nil {
		return nil, err
	}
	if info == nil {
		return nil, fmt.Errorf("synology: %s missing", FileInfo)
	}
	dev := model.Device{Key: devKey, Kind: model.KindNAS, Vendor: "Synology", Model: strings.TrimSpace(info.Model),
		Serial: strings.TrimSpace(info.Serial), OS: "DSM", OSVersion: reVersion.ReplaceAllString(strings.TrimSpace(info.VersionString), ""),
		Status: model.StatusUp, Source: Kind}
	if a, err := netip.ParseAddr(host); err == nil {
		dev.MgmtIP = a.String()
	}

	net, err := decode[Network](raw, FileNetwork)
	if err != nil {
		snap.Warnf("SYNO.DSM.Network: unreadable interface list")
	}
	if net != nil {
		dev.Name, dev.Hostname = net.Hostname, net.Hostname
		parseNetwork(snap, net)
	}
	if net.needsSystemView() {
		parsePortDetails(snap, raw, net)
	}
	if dev.Name == "" {
		dev.Name = dev.Model
	}
	snap.Devices = append(snap.Devices, dev)

	if err := parsePackages(snap, raw); err != nil {
		return nil, err
	}
	if err := parseContainers(snap, raw); err != nil {
		return nil, err
	}
	if err := parseVMs(snap, raw); err != nil {
		return nil, err
	}
	if err := parseStorage(snap, raw); err != nil {
		return nil, err
	}
	if err := parseShares(snap, raw); err != nil {
		return nil, err
	}
	// The shared folders failed for now: report no storage, so the last
	// reading stays whole.
	if _, failed := raw[FileSharesFailed]; failed {
		snap.Storage = nil
	}
	if err := parseBackups(snap, raw); err != nil {
		return nil, err
	}
	if raw[FileStorage] != nil || raw[FileBackups] != nil {
		snap.HealthRead = append(snap.HealthRead, devKey)
		if st, err := decode[Storage](raw, FileStorage); err != nil || st == nil || len(st.Disks) == 0 {
			snap.HealthPartly = append(snap.HealthPartly, devKey) // no word about the drives: they aren't gone
		}
	}
	if m, ok := raw[FileMissing]; ok {
		for _, l := range strings.Split(strings.TrimSpace(string(m)), "\n") {
			snap.Warnf("not read: %s", l)
		}
	}
	snap.Sort()
	return snap, nil
}

// --- network ---

func isLAN(kind string) bool {
	kind = strings.TrimSpace(kind)
	return kind == "" || strings.EqualFold(kind, "lan")
}

// DSM's ethN is labelled LAN N+1. Do not assign sockets to logical interfaces.
func lanIndex(name string) int {
	s, ok := strings.CutPrefix(name, "eth")
	if !ok {
		return 0
	}
	n, err := strconv.ParseUint(s, 10, 16)
	if err != nil || strconv.FormatUint(n, 10) != s {
		return 0
	}
	return int(n) + 1
}

func (n *Network) hasPortMAC() bool {
	if n == nil {
		return false
	}
	for _, i := range n.Interfaces {
		if isLAN(i.Type) && lanIndex(i.ID) != 0 && model.UsableMAC(model.MustMAC(i.MAC)) {
			return true
		}
	}
	return false
}

// isBond reports DSM's bonds (bond0), whatever type it gives them.
func isBond(id string) bool {
	n, ok := strings.CutPrefix(id, "bond")
	_, err := strconv.ParseUint(n, 10, 16)
	return ok && err == nil
}

// Under Open vSwitch the logical interface keeps its DSM name. A bridge
// name by itself does not establish that it is a bond.
func isOVSBond(id, kind string) bool {
	name, ok := strings.CutPrefix(id, "ovs_")
	return ok && kind == "ovsbond" && isBond(name)
}

func (n *Network) hasBond() bool {
	if n == nil {
		return false
	}
	for _, i := range n.Interfaces {
		if isBond(i.ID) || isOVSBond(i.ID, i.Type) {
			return true
		}
	}
	return false
}

// needsSystemView: the first list doesn't say which ports the NAS has. With a
// bond it leaves out the ports in it (issue 147).
func (n *Network) needsSystemView() bool { return !n.hasPortMAC() || n.hasBond() }

// usableIP: a link-local address is no address, and no sign of a link: DSM
// lists one on ports with nothing plugged in.
func usableIP(s string) (netip.Addr, bool) {
	ip, err := netip.ParseAddr(s)
	return ip, err == nil && !ip.IsLoopback() && !ip.IsLinkLocalUnicast()
}

func parseNetwork(snap *collector.Snapshot, n *Network) {
	for _, i := range n.Interfaces {
		ovsBond := isOVSBond(i.ID, i.Type)
		if !isLAN(i.Type) && !isBond(i.ID) && !ovsBond {
			continue // pppoe, VPN tunnels
		}
		x := model.Interface{DeviceKey: devKey, Name: i.ID, Source: Kind}
		for _, a := range i.IP {
			if _, ok := usableIP(a.Address); ok {
				x.OperUp = true
			}
		}
		switch {
		case ovsBond || strings.HasPrefix(i.ID, "bond"):
			x.Kind = model.IfBond
		case strings.HasPrefix(i.ID, "ovs_"):
			x.Kind = model.IfBridge // Open vSwitch (Virtual Machine Manager): carries its port's MAC
		case strings.Contains(i.ID, "."):
			x.Kind = model.IfVLAN
			_, tag, _ := strings.Cut(i.ID, ".")
			x.NativeVLAN, _ = strconv.Atoi(tag)
		default:
			x.Kind = model.IfEthernet
			if mac := model.MustMAC(i.MAC); model.UsableMAC(mac) {
				x.MAC = mac
			}
			if p := lanIndex(i.ID); p > 0 {
				x.PortIndex, x.Label = p, fmt.Sprintf("LAN %d", p)
			}
		}
		snap.Interfaces = append(snap.Interfaces, x)
		for _, a := range i.IP {
			ip, ok := usableIP(a.Address)
			if !ok {
				continue
			}
			snap.Addresses = append(snap.Addresses, model.Address{DeviceKey: devKey, Interface: i.ID, IP: ip.String(),
				PrefixLen: model.MaskBits(a.Netmask), Source: Kind})
		}
	}
}

// Either optional view may supply the ports missing from Network (issue 147).
func parsePortDetails(snap *collector.Snapshot, raw collector.Raw, primary *Network) {
	added := 0
	n, err := decode[SystemNetwork](raw, FileSystemNetwork)
	if err != nil {
		snap.Warnf("SYNO.Core.System: unreadable network information")
	} else if n != nil {
		added = parseSystemNetwork(snap, n, primary)
	}
	if primary.hasBond() {
		added += parseBonds(snap, raw, primary, n)
	}
	if added != 0 {
		return
	}
	if n != nil {
		snap.Warnf("SYNO.Core.System: no unique physical port MAC among %d interfaces", len(n.Interfaces))
	} else if primary != nil && !primary.hasPortMAC() && raw[FileSystemNetwork] == nil {
		snap.Warnf("SYNO.DSM.Network: no physical port MAC (%d interfaces reported, %d retained)", len(primary.Interfaces), len(snap.Interfaces))
	}
}

func parseSystemNetwork(snap *collector.Snapshot, n *SystemNetwork, primary *Network) int {
	// A repeated ID or a shared MAC cannot identify a single socket.
	ids, macs := map[string]int{}, map[string]int{}
	for _, i := range n.Interfaces {
		if lanIndex(i.ID) != 0 {
			ids[i.ID]++
			macs[model.MustMAC(i.MAC)]++
		}
	}
	added := parseOVSPorts(snap, primary, n)
	bonded := primary.hasBond()
	for _, i := range n.Interfaces {
		port, mac := lanIndex(i.ID), model.MustMAC(i.MAC)
		if port == 0 || !model.UsableMAC(mac) || ids[i.ID] != 1 || (macs[mac] != 1 && !bonded) {
			continue
		}
		if macs[mac] != 1 {
			mac = "" // the ports of a bond can share its MAC: they are still two ports
		}
		added++
		addr, _ := netip.ParseAddr(i.Addr)
		status := strings.ToLower(strings.TrimSpace(i.Status))
		up := status == "connected" || status == "up" || (status == "" && addr.IsGlobalUnicast())
		if j := slices.IndexFunc(snap.Interfaces, func(x model.Interface) bool { return x.Name == i.ID }); j >= 0 {
			snap.Interfaces[j].MAC = cmp.Or(mac, snap.Interfaces[j].MAC)
			if snap.Interfaces[j].OperUp {
				continue // already has addresses from Network
			}
			snap.Interfaces[j].OperUp = up
		} else {
			snap.Interfaces = append(snap.Interfaces, model.Interface{
				DeviceKey: devKey, Name: i.ID, Kind: model.IfEthernet, Source: Kind, MAC: mac,
				PortIndex: port, Label: fmt.Sprintf("LAN %d", port), OperUp: up,
			})
		}
		if up && addr.IsGlobalUnicast() && !bonded { // a bond's address is the bond's
			snap.Addresses = append(snap.Addresses, model.Address{
				DeviceKey: devKey, Interface: i.ID, IP: addr.String(), Source: Kind,
			})
		}
	}
	return added
}

// With Open vSwitch enabled, DSM can expose only ovs_ethN, of type ovseth.
// Require both views to identify the same dedicated adapter. A bridge name
// alone is insufficient. Leave native ethN records to the normal path.
func parseOVSPorts(snap *collector.Snapshot, primary *Network, system *SystemNetwork) int {
	if primary == nil {
		return 0
	}
	added := 0
	for _, i := range system.Interfaces {
		name, ok := strings.CutPrefix(i.ID, "ovs_")
		port, mac := lanIndex(name), model.MustMAC(i.MAC)
		if !ok || port == 0 || port > 256 || !isOVSEthernet(i.Type) || !model.UsableMAC(mac) {
			continue
		}
		if !uniqueOVSPort(primary, system, i.ID, name, mac) {
			continue
		}
		up := strings.EqualFold(i.Status, "connected") || strings.EqualFold(i.Status, "up")
		if !up && !strings.EqualFold(i.Status, "disconnected") && !strings.EqualFold(i.Status, "down") {
			continue
		}
		nic := model.Interface{
			DeviceKey: devKey, Name: name, Aliases: []string{i.ID}, Kind: model.IfEthernet,
			Source: Kind, MAC: mac, PortIndex: port, Label: fmt.Sprintf("LAN %d", port), OperUp: up,
		}
		if up {
			nic.SpeedMbps = linkSpeed(i.Speed)
		}
		snap.Interfaces = append(snap.Interfaces, nic)
		added++
		if addr, err := netip.ParseAddr(i.Addr); up && err == nil && addr.IsGlobalUnicast() {
			snap.Addresses = append(snap.Addresses, model.Address{
				DeviceKey: devKey, Interface: name, IP: addr.String(), PrefixLen: model.MaskBits(i.Mask), Source: Kind,
			})
		}
	}
	return added
}

func isOVSEthernet(kind string) bool { return strings.EqualFold(strings.TrimSpace(kind), "ovseth") }

// Count every use of the name or address, including bonds and VLANs.
// Require one matching row per view and no competing physical interface.
func uniqueOVSPort(primary *Network, system *SystemNetwork, id, name, mac string) bool {
	matches := 0
	for _, x := range primary.Interfaces {
		addr := model.MustMAC(x.MAC)
		if x.ID != id {
			if x.ID == name || addr == mac {
				return false
			}
			continue
		}
		if addr != mac || !isOVSEthernet(x.Type) {
			return false
		}
		matches++
	}
	if matches != 1 {
		return false
	}
	matches = 0
	for _, x := range system.Interfaces {
		if x.ID == name {
			return false
		}
		if x.ID == id || model.MustMAC(x.MAC) == mac {
			matches++
		}
	}
	return matches == 1
}

// --- guests ---

// parsePackages: the packages the owner installed are the NAS's apps.
// DSM's own (install_type system / system_hidden) are left out.
func parsePackages(snap *collector.Snapshot, raw collector.Raw) error {
	p, err := decode[Packages](raw, FilePackages)
	if err != nil || p == nil {
		return err
	}
	for _, x := range p.Packages {
		if x.ID == "" || strings.HasPrefix(x.Additional.InstallType, "system") {
			continue
		}
		st := model.StatusUnknown
		switch strings.ToLower(x.Additional.Status) {
		case "running":
			st = model.StatusUp
		case "stop", "stopped":
			st = model.StatusDown
		}
		name := x.Name
		if name == "" {
			name = x.ID
		}
		snap.Guests = append(snap.Guests, model.Device{Key: "pkg:" + x.ID, Kind: model.KindOther, Name: name, ParentKey: devKey,
			GuestKind: model.GuestApp, GuestID: x.ID, Status: st, Source: Kind})
	}
	return nil
}

func parseContainers(snap *collector.Snapshot, raw collector.Raw) error {
	c, err := decode[Containers](raw, FileContainers)
	if err != nil || c == nil {
		return err
	}
	for _, x := range c.Containers {
		name := strings.TrimPrefix(x.Name, "/")
		if name == "" {
			continue
		}
		status := strings.ToLower(x.Status)
		if status == "" && x.State != nil {
			status = strings.ToLower(x.State.Status)
			if x.State.Running {
				status = "running"
			}
		}
		st := model.StatusUnknown
		switch status {
		case "running":
			st = model.StatusUp
		case "stopped", "exited", "paused", "created", "dead":
			st = model.StatusDown
		}
		g := model.Device{Key: "ct:" + name, Kind: model.KindOther, Name: name, ParentKey: devKey,
			GuestKind: model.GuestContainer, GuestID: name, Status: st, Source: Kind}
		snap.Guests = append(snap.Guests, g)
		ports := x.PortBindings
		if len(ports) == 0 && x.Profile != nil {
			ports = x.Profile.PortBindings
		}
		seen := map[int]bool{}
		for _, p := range ports {
			if p.HostPort <= 0 || p.HostPort > 65535 || seen[p.HostPort] || (p.Type != "" && !strings.EqualFold(p.Type, "tcp")) {
				continue
			}
			seen[p.HostPort] = true
			snap.Services = append(snap.Services, model.Service{DeviceKey: g.Key, Port: p.HostPort, Source: Kind})
		}
	}
	return nil
}

func parseVMs(snap *collector.Snapshot, raw collector.Raw) error {
	v, err := decode[VMs](raw, FileVMs)
	if err != nil || v == nil {
		return err
	}
	for _, g := range v.Guests {
		if g.GuestID == "" {
			continue
		}
		st := model.StatusDown
		switch strings.ToLower(g.Status) {
		case "running":
			st = model.StatusUp
		case "", "unknown":
			st = model.StatusUnknown
		}
		snap.Guests = append(snap.Guests, model.Device{Key: "vm:" + g.GuestID, Kind: model.KindOther, Name: g.Name, ParentKey: devKey,
			GuestKind: model.GuestVM, GuestID: g.GuestID, Status: st, Source: Kind})
	}
	return nil
}

// --- health ---

// grade maps a DSM status word to a status: "normal" is fine; words meaning
// broken are degraded; anything else needs a look.
func grade(s string) model.HealthStatus {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "normal", "initialized", "not_initialized", "background", "background_scrubbing", "":
		// background_scrubbing: DSM puts it in place of "normal" on a pool and its volumes while data
		// scrubbing runs. A failed drive still shows in disk_failure_number and on the drive (issue 14).
		return model.HealthOK
	case "crashed", "degraded", "failing", "failed", "abnormal", "damage", "damaged", "critical", "broken", "missing":
		return model.HealthDegraded
	}
	return model.HealthWarning
}

func words(s string) string { return strings.ReplaceAll(strings.ToLower(s), "_", " ") }

// parseShares lists the shared folders (decision 0046), after the volumes
// are known. A folder's own size is only trusted where DSM reports it: a zero
// off btrfs means nothing was counted.
func parseShares(snap *collector.Snapshot, raw collector.Raw) error {
	sh, err := decode[Shares](raw, FileShares)
	if err != nil || sh == nil {
		return err
	}
	st, err := decode[Storage](raw, FileStorage)
	if err != nil {
		return err
	}
	btrfs := map[string]bool{}
	free := map[string]int64{}
	if st != nil {
		for _, v := range st.Volumes {
			btrfs[v.VolPath] = v.FSType == "btrfs"
			if v.Size.Total.ok && v.Size.Used.ok {
				free[v.VolPath] = max(int64(v.Size.Total.v-v.Size.Used.v), 0)
			}
		}
	}
	for _, s := range sh.Shares {
		if s.Name == "" {
			continue
		}
		a := model.StorageArea{DeviceKey: devKey, Source: snap.Collector, Kind: model.AreaShare, Name: s.Name, Unsized: true}
		if s.VolPath != "" {
			a.Path, a.In = path.Join(s.VolPath, s.Name), path.Base(s.VolPath)
		}
		if u := s.Used; u != nil && u.ok && (u.v > 0 || btrfs[s.VolPath]) {
			a.Unsized, a.Used, a.Available = false, int64(u.v*(1<<20)), free[s.VolPath]
		}
		snap.Storage = append(snap.Storage, a)
	}
	return nil
}

func parseStorage(snap *collector.Snapshot, raw collector.Raw) error {
	s, err := decode[Storage](raw, FileStorage)
	if err != nil || s == nil {
		return err
	}
	poolName := map[string]string{} // pool id → "1"
	for _, p := range s.StoragePools {
		n := "pool" + strconv.Itoa(p.NumID) // like DSM's volume1
		if p.NumID == 0 {
			n = p.ID
		}
		poolName[p.ID] = n
		h := model.Health{DeviceKey: devKey, Kind: model.HealthPool, Name: n, Source: Kind, Status: grade(p.Status),
			Detail: map[string]any{"raid": p.DeviceType, "disks": p.Disks, "state": p.Status}}
		if h.Status != model.HealthOK {
			h.Reasons = append(h.Reasons, "storage pool "+words(p.Status))
		}
		if p.DiskFailureNumber > 0 {
			h.Status = h.Status.Worse(model.HealthDegraded)
			h.Reasons = append(h.Reasons, fmt.Sprintf("%d failed drive(s)", p.DiskFailureNumber))
		}
		if p.Size.Total.ok {
			h.Detail["size"] = p.Size.Total.v
		}
		if p.ScrubbingStatus != "" && p.ScrubbingStatus != "no_action" && !strings.HasSuffix(p.ScrubbingStatus, "_paused") {
			h.Detail["scrubbing"] = p.ScrubbingStatus
		}
		if pr := p.Progress; pr != nil && pr.Step != "" && pr.Step != "none" {
			h.Detail["progress"] = map[string]string{"step": pr.Step, "percent": pr.Percent}
			if strings.Contains(pr.Step, "repair") || strings.Contains(pr.Step, "rebuild") {
				h.Status = h.Status.Worse(model.HealthWarning)
				h.Reasons = append(h.Reasons, words(pr.Step)+pctText(pr.Percent))
			}
		}
		snap.Health = append(snap.Health, h)
	}
	for _, v := range s.Volumes {
		n := path.Base(v.VolPath)
		if v.VolPath == "" {
			n = strings.ReplaceAll(v.ID, "_", "")
		}
		h := model.Health{DeviceKey: devKey, Kind: model.HealthStorage, Name: n, Source: Kind, Status: grade(v.Status),
			Detail: map[string]any{"fs": v.FSType, "pool": poolName[v.PoolPath], "state": v.Status}}
		if h.Status != model.HealthOK {
			h.Reasons = append(h.Reasons, "volume "+words(v.Status))
		}
		if v.Size.Total.ok && v.Size.Total.v > 0 && v.Size.Used.ok {
			u := v.Size.Used.v / v.Size.Total.v * 100
			h.UsedPct = &u
			h.Detail["size"], h.Detail["used"] = v.Size.Total.v, v.Size.Used.v
			// The volume's size (decision 0046).
			snap.Storage = append(snap.Storage, model.StorageArea{DeviceKey: devKey, Source: snap.Collector,
				Kind: model.AreaVolume, Name: n, Path: v.VolPath, Used: int64(v.Size.Used.v),
				Available: max(int64(v.Size.Total.v-v.Size.Used.v), 0), Own: int64(v.Size.Used.v)})
		}
		snap.Health = append(snap.Health, h)
	}
	for _, d := range s.Disks {
		id := d.ID
		if id == "" {
			id = strings.TrimPrefix(d.Device, "/dev/")
		}
		// Without its SMART result or its count of errors, a drive isn't better than it was.
		h := model.Health{DeviceKey: devKey, Kind: model.HealthDisk, Name: id, Source: Kind, Status: model.HealthOK, Partial: d.SmartStatus == "" || !d.Unc.ok,
			Detail: map[string]any{"model": strings.TrimSpace(strings.TrimSpace(d.Vendor) + " " + strings.TrimSpace(d.Model)),
				"serial": strings.TrimSpace(d.Serial), "slot": d.Name, "type": d.DiskType, "ssd": d.IsSSD, "smart": d.SmartStatus}}
		if d.SizeTotal.ok {
			h.Detail["size"] = d.SizeTotal.v
		}
		if p := poolName[d.UsedBy]; p != "" {
			h.Detail["pool"] = p
		}
		for _, w := range []struct{ what, s string }{{"", d.Status}, {"SMART ", d.SmartStatus}, {"", d.OverviewStatus}} {
			if g := grade(w.s); g != model.HealthOK {
				h.Status = h.Status.Worse(g)
				why := w.what + words(w.s)
				if !slices.ContainsFunc(h.Reasons, func(r string) bool { return strings.HasSuffix(r, words(w.s)) }) {
					h.Reasons = append(h.Reasons, why)
				}
			}
		}
		if d.ExceedBadSector {
			h.Status = h.Status.Worse(model.HealthWarning)
			h.Reasons = append(h.Reasons, "bad sectors over DSM's limit")
		}
		if d.BelowRemainLife {
			h.Status = h.Status.Worse(model.HealthWarning)
			h.Reasons = append(h.Reasons, "endurance below DSM's limit")
		}
		if d.Unc.ok && d.Unc.v > 0 {
			h.Status = h.Status.Worse(model.HealthWarning)
			h.Reasons = append(h.Reasons, fmt.Sprintf("%.0f uncorrectable errors", d.Unc.v))
		}
		if d.RemainLife.ok && d.RemainLife.v >= 0 && d.RemainLife.v <= 100 {
			l := d.RemainLife.v
			h.LifeLeftPct = &l
		}
		if d.Temp.ok && d.Temp.v > 0 {
			t := d.Temp.v
			h.TempC = &t
		}
		snap.Health = append(snap.Health, h)
	}
	return nil
}

func pctText(p string) string {
	if f, err := strconv.ParseFloat(p, 64); err == nil && f >= 0 {
		return fmt.Sprintf(" (%.0f%%)", f)
	}
	return ""
}

// parseBackups: one health item per Hyper Backup task.
func parseBackups(snap *collector.Snapshot, raw collector.Raw) error {
	list, err := decode[BackupTasks](raw, FileBackups)
	if err != nil || list == nil {
		return err
	}
	// The same tasks as backup jobs (M18): the Backups page and backup_failed.
	info := model.BackupInfo{DeviceKey: devKey, Kind: Kind, Source: snap.Collector, Jobs: []model.BackupJob{}, Copies: []model.BackupCopy{}}
	defer func() { snap.Backups = append(snap.Backups, info) }()
	for _, t := range append(list.TaskList, list.Tasks...) {
		h := model.Health{DeviceKey: devKey, Kind: model.HealthBackup, Name: t.Name, Source: Kind, Status: model.HealthUnknown,
			Detail: map[string]any{"tool": "Hyper Backup", "target": t.TargetType, "task_id": t.TaskID}}
		if h.Name == "" {
			h.Name = "task " + strconv.Itoa(t.TaskID)
		}
		st, err := decode[BackupStatus](raw, BackupStatusFile(t.TaskID))
		if err != nil {
			return err
		}
		job := model.BackupJob{ID: "hyperbackup:" + strconv.Itoa(t.TaskID), Name: h.Name, Type: model.JobBackup, Enabled: true,
			Dest: words(t.TargetType)}
		if st == nil {
			info.Jobs = append(info.Jobs, job)
			continue // its status wasn't read: what's stored stays
		}
		state := t.State
		if st.State != "" {
			state = st.State
		}
		h.Detail["state"], h.Detail["last_result"] = state, st.LastResult
		last := parseTime(st.LastEndTime)
		if last.IsZero() {
			last = parseTime(st.LastTime)
		}
		if !last.IsZero() {
			h.Detail["last_run"] = last
		}
		if n := parseTime(st.NextTime); !n.IsZero() {
			h.Detail["next_run"] = n
		}
		switch r := strings.ToLower(st.LastResult); r {
		case "done", "success", "succeeded":
			h.Status = model.HealthOK
			if s := parseTime(st.LastSuccessTime); !s.IsZero() {
				last = s
			}
			h.LastSuccess = &last
		case "", "none":
			if strings.EqualFold(st.Status, "none") || st.Status == "" {
				h.Status = model.HealthWarning
				z := time.Time{}
				h.LastSuccess = &z // never run: "no successful backup on record"
			}
		case "failed", "error", "fail":
			h.Status, h.Reasons = model.HealthDegraded, []string{"last backup failed"}
		default: // partial, cancel, suspended, version_deleting…
			h.Status, h.Reasons = model.HealthWarning, []string{"last backup " + words(r)}
		}
		if s := parseTime(st.LastSuccessTime); !s.IsZero() && h.LastSuccess == nil {
			h.LastSuccess = &s
		}
		switch strings.ToLower(state) {
		case "broken", "error_detect", "restore_only", "unavailable":
			h.Status = h.Status.Worse(model.HealthWarning)
			h.Reasons = append(h.Reasons, "task "+words(state))
		}
		if strings.EqualFold(st.Status, "backup") || strings.EqualFold(st.Status, "backing_up") {
			h.Detail["running"] = true
		}
		snap.Health = append(snap.Health, h)
		if !last.IsZero() {
			job.LastRun = &last
		}
		switch r := strings.ToLower(st.LastResult); r {
		case "done", "success", "succeeded":
			job.LastStatus = model.BackupOK
		case "failed", "error", "fail":
			job.LastStatus, job.LastError = model.BackupFailed, "last backup failed"
		case "", "none":
		default:
			job.LastStatus, job.LastError = model.BackupWarning, "last backup "+words(r)
		}
		if h.LastSuccess != nil && !h.LastSuccess.IsZero() {
			ls := *h.LastSuccess
			job.LastSuccess = &ls
		}
		if n := parseTime(st.NextTime); !n.IsZero() {
			job.NextRun = &n
		}
		info.Jobs = append(info.Jobs, job)
	}
	return nil
}

// parseTime reads Hyper Backup's times: "2026/11/23 03:00", ISO 8601, or Unix
// seconds. Times without a zone are the NAS's local time, taken as the
// Rackward host's.
func parseTime(s string) time.Time {
	s = strings.TrimSpace(s)
	if s == "" || s == "-" {
		return time.Time{}
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil && n > 0 {
		return time.Unix(n, 0).UTC()
	}
	for _, f := range []string{time.RFC3339, "2006/01/02 15:04:05", "2006/01/02 15:04", "2006-01-02 15:04:05", "2006-01-02 15:04"} {
		if t, err := time.ParseInLocation(f, s, time.Local); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}
