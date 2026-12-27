package truenas

import (
	"encoding/json"
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/health"
	"github.com/Bestbow35/rackward/internal/model"
)

// devKey: a TrueNAS collector reports one system.
const devKey = "system"

func decode(raw collector.Raw, file string, v any) (bool, error) {
	b, ok := raw[file]
	if !ok {
		return false, nil
	}
	if err := json.Unmarshal(b, v); err != nil {
		return false, fmt.Errorf("truenas %s: %w", file, err)
	}
	return true, nil
}

func parse(name string, raw collector.Raw, host string) (*collector.Snapshot, error) {
	snap := collector.NewSnapshot(name, Kind)
	var sys SystemInfo
	if ok, err := decode(raw, FileSystemInfo, &sys); err != nil {
		return nil, err
	} else if !ok {
		return nil, fmt.Errorf("truenas: %s missing", FileSystemInfo)
	}
	dev := model.Device{Key: devKey, Kind: model.KindNAS, Name: sys.Hostname, Hostname: sys.Hostname,
		Vendor: vendor(sys.Manufacturer), Model: sys.Product, Serial: sys.Serial, OS: "TrueNAS",
		OSVersion: sys.Version, Status: model.StatusUp, Source: Kind}
	if a, err := netip.ParseAddr(host); err == nil {
		dev.MgmtIP = a.String()
	}

	var ifs Interfaces
	if _, err := decode(raw, FileInterfaces, &ifs); err != nil {
		return nil, err
	}
	parseInterfaces(snap, ifs)
	snap.Devices = append(snap.Devices, dev)
	if u := (model.Usage{DeviceKey: devKey, Source: Kind, CPUs: sys.Cores, MemTotal: sys.PhysMem, UptimeS: sys.Uptime}); !u.Empty() {
		if len(sys.Load) > 0 {
			u.Load1 = &sys.Load[0]
		}
		snap.Usage = append(snap.Usage, u)
	}

	if err := parseHealth(snap, raw); err != nil {
		return nil, err
	}
	if m, ok := raw["_health_missing.txt"]; ok {
		snap.Warnf("health not read: %s", strings.TrimSpace(string(m)))
	}
	var boot BootPool
	if _, err := decode(raw, FileBootPool, &boot); err != nil {
		return nil, err
	}
	if err := parseBackups(snap, raw, sys.Hostname, boot.Name); err != nil {
		return nil, err
	}
	if m, ok := raw["_backup_missing.txt"]; ok {
		snap.Warnf("backups not read: %s", strings.TrimSpace(string(m)))
	}
	if err := parseStorage(snap, raw, boot.Name); err != nil {
		return nil, err
	}
	if err := usablePools(snap, raw); err != nil {
		return nil, err
	}
	if m, ok := raw["_storage_missing.txt"]; ok {
		snap.Warnf("dataset sizes not read: %s", strings.TrimSpace(string(m)))
	}
	if err := parseUpdate(snap, raw, sys.Version); err != nil {
		return nil, err
	}
	// The apps' versions go with the NAS's own update report: reports are
	// kept per source, so one without the other would drop it.
	checked := slices.ContainsFunc(snap.Updates, func(u model.UpdateInfo) bool { return u.DeviceKey == devKey })
	parseApps(snap, raw, host, checked)
	if m, ok := raw["_apps_missing.txt"]; ok {
		snap.Warnf("apps not read: %s", strings.TrimSpace(string(m)))
	}
	snap.Sort()
	return snap, nil
}

// vendor shortens "Dell Inc." style manufacturer names.
func vendor(s string) string {
	s = strings.TrimSpace(s)
	for _, suf := range []string{" Inc.", " Inc", ", Inc.", " Corporation", " Corp."} {
		s = strings.TrimSuffix(s, suf)
	}
	return s
}

var reSpeed = regexp.MustCompile(`^(\d+)\s*([MG])b/s`)

func parseInterfaces(snap *collector.Snapshot, ifs Interfaces) {
	bondOf, bridgeOf := map[string]string{}, map[string]string{}
	for _, i := range ifs {
		for _, p := range i.LagPorts {
			bondOf[p] = i.Name
		}
		for _, p := range i.Bridge {
			bridgeOf[p] = i.Name
		}
	}
	for _, i := range ifs {
		x := model.Interface{DeviceKey: devKey, Name: i.Name, OperUp: i.State.LinkState == "LINK_STATE_UP",
			BondParent: bondOf[i.Name], Bridge: bridgeOf[i.Name], Source: Kind}
		switch i.Type {
		case "PHYSICAL":
			x.Kind = model.IfEthernet
			// A bond member's current address is the bond's: the permanent one is the NIC's own.
			mac := i.State.PermAddr
			if mac == "" {
				mac = i.State.LinkAddr
			}
			x.MAC = model.MustMAC(mac)
		case "LINK_AGGREGATION":
			x.Kind = model.IfBond // no MAC: correlation finds a bond through its members (like Proxmox)
		case "BRIDGE":
			x.Kind = model.IfBridge
		case "VLAN":
			x.Kind, x.NativeVLAN = model.IfVLAN, i.VLANTag
		default:
			x.Kind = model.IfVirtual
		}
		if m := reSpeed.FindStringSubmatch(i.State.MediaSub); m != nil && x.OperUp {
			n, _ := strconv.Atoi(m[1])
			if m[2] == "G" {
				n *= 1000
			}
			x.SpeedMbps = n
		}
		snap.Interfaces = append(snap.Interfaces, x)
		for _, a := range i.State.Aliases {
			ip, err := netip.ParseAddr(a.Address)
			if err != nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
				continue
			}
			snap.Addresses = append(snap.Addresses, model.Address{DeviceKey: devKey, Interface: i.Name,
				IP: ip.String(), PrefixLen: a.Netmask, Source: Kind})
		}
	}
}

// --- health ---

type leaf struct {
	pool, status   string
	read, wr, cksm int
}

func parseHealth(snap *collector.Snapshot, raw collector.Raw) error {
	var pools Pools
	ok, err := decode(raw, FilePools, &pools)
	if err != nil || !ok {
		return err
	}
	var boot BootPool
	if ok, err := decode(raw, FileBootPool, &boot); err != nil {
		return err
	} else if ok && boot.Name != "" {
		pools = append(pools, boot)
	}
	leaves := map[string]leaf{} // disk name → its vdev in a pool
	for i := range pools {
		snap.Health = append(snap.Health, poolHealth(&pools[i], leaves))
	}

	var disks Disks
	if _, err := decode(raw, FileDisks, &disks); err != nil {
		return err
	}
	var temps Temperatures
	if _, err := decode(raw, FileTemps, &temps); err != nil {
		return err
	}
	var alerts Alerts
	if _, err := decode(raw, FileAlerts, &alerts); err != nil {
		return err
	}
	for _, d := range disks {
		h := model.Health{DeviceKey: devKey, Kind: model.HealthDisk, Name: d.Name, Source: Kind, Status: model.HealthOK,
			TempC: temps[d.Name], Detail: map[string]any{"model": d.Model, "serial": d.Serial, "size": d.Size, "type": d.Type}}
		if l, ok := leaves[d.Name]; ok {
			h.Detail["pool"] = l.pool
			h.Detail["state"] = l.status
			if health.FromZFS(l.status) != model.HealthOK {
				h.Status, h.Reasons = model.HealthDegraded, []string{l.status + " in pool " + l.pool}
			}
			if n := l.read + l.wr + l.cksm; n > 0 {
				h.Detail["errors"] = map[string]int{"read": l.read, "write": l.wr, "checksum": l.cksm}
				h.Status = h.Status.Worse(model.HealthWarning)
				h.Reasons = append(h.Reasons, fmt.Sprintf("%d read / %d write / %d checksum errors", l.read, l.wr, l.cksm))
			}
		} else if d.Pool != "" {
			h.Detail["pool"] = d.Pool
		}
		for _, a := range alerts {
			if a.Dismissed || !mentions(a.Formatted, d.Name) {
				continue
			}
			st := model.HealthWarning
			if lv := strings.ToUpper(a.Level); lv == "CRITICAL" || lv == "ALERT" || lv == "EMERGENCY" || lv == "ERROR" {
				st = model.HealthDegraded
			}
			h.Status = h.Status.Worse(st)
			h.Reasons = append(h.Reasons, alertText(a))
		}
		snap.Health = append(snap.Health, h)
	}
	snap.HealthRead = append(snap.HealthRead, devKey)
	return nil
}

// usablePools gives each pool the sizes TrueNAS's own Storage page shows (decision 0123): what its root dataset uses and
// can still take. The pool's own numbers count parity as space and leave out what is reserved for volumes, so a pool
// that is half given away can look empty. They stay the ones used for the boot pool, which has no datasets in the
// list, and when the datasets couldn't be read.
func usablePools(snap *collector.Snapshot, raw collector.Raw) error {
	var ds Datasets
	if ok, err := decode(raw, FileDatasets, &ds); err != nil || !ok {
		return err
	}
	for _, d := range ds {
		if d.Name != d.Pool || d.Used == nil || d.Available == nil {
			continue
		}
		used, total := d.Used.Parsed, d.Used.Parsed+d.Available.Parsed
		if total <= 0 {
			continue
		}
		for i := range snap.Health {
			h := &snap.Health[i]
			if h.Kind != model.HealthPool || h.Name != d.Pool {
				continue
			}
			pct := float64(used) / float64(total) * 100
			h.UsedPct = &pct
			h.Detail["usable"], h.Detail["used"], h.Detail["available"] = total, used, d.Available.Parsed
		}
	}
	return nil
}

func poolHealth(p *wirePool, leaves map[string]leaf) model.Health {
	h := model.Health{DeviceKey: devKey, Kind: model.HealthPool, Name: p.Name, Source: Kind, Status: health.FromZFS(p.Status),
		Detail: map[string]any{"size": p.Size, "allocated": p.Allocated, "free": p.Free}}
	if h.Status != model.HealthOK {
		h.Reasons = append(h.Reasons, "pool "+p.Status)
	} else if !p.Healthy || p.Warning {
		h.Status = model.HealthWarning
	}
	if p.StatusDetail != nil && *p.StatusDetail != "" {
		h.Reasons = append(h.Reasons, *p.StatusDetail)
	} else if h.Status == model.HealthWarning {
		h.Reasons = append(h.Reasons, "TrueNAS reports the pool unhealthy")
	}
	if p.Size > 0 {
		v := float64(p.Allocated) / float64(p.Size) * 100
		h.UsedPct = &v
	}
	if s := p.Scan; s != nil {
		h.Detail["scan"] = map[string]any{"function": s.Function, "state": s.State, "errors": s.Errors}
		switch {
		case s.State == "SCANNING" && s.Function == "RESILVER":
			h.Status = h.Status.Worse(model.HealthWarning)
			h.Reasons = append(h.Reasons, "resilvering"+pctText(s.Percent))
			h.Detail["resilvering"] = true
		case s.State == "SCANNING" && s.Function == "SCRUB":
			h.Detail["scrubbing"] = true
		case s.State == "FINISHED" && s.Function == "SCRUB" && s.End != nil:
			t := time.UnixMilli(s.End.Ms).UTC()
			h.LastScrub = &t
		}
		if s.State == "FINISHED" && s.Errors > 0 {
			h.Status = h.Status.Worse(model.HealthWarning)
			h.Reasons = append(h.Reasons, fmt.Sprintf("last %s found %d errors", strings.ToLower(s.Function), s.Errors))
		}
	}
	if l := layout(p.Topology.Data); l != "" {
		h.Detail["layout"] = l
	}
	var bad []string
	var walk func(v *wireVdev)
	walk = func(v *wireVdev) {
		if v.Type == "DISK" {
			l := leaf{pool: p.Name, status: v.Status}
			if v.Stats != nil {
				l.read, l.wr, l.cksm = v.Stats.Read, v.Stats.Write, v.Stats.Checksum
			}
			name := v.Disk
			if name == "" {
				name = "a disk"
			} else {
				leaves[name] = l
			}
			if health.FromZFS(v.Status) != model.HealthOK {
				bad = append(bad, name+" "+v.Status)
			}
		}
		for i := range v.Children {
			walk(&v.Children[i])
		}
	}
	for _, group := range [][]wireVdev{p.Topology.Data, p.Topology.Log, p.Topology.Cache, p.Topology.Special, p.Topology.Dedup, p.Topology.Spare} {
		for i := range group {
			walk(&group[i])
		}
	}
	sort.Strings(bad)
	h.Reasons = append(h.Reasons, bad...)
	return h
}

// layout names a pool's data vdevs: "raidz2", "6 × mirror", "stripe".
func layout(data []wireVdev) string {
	var order []string
	n := map[string]int{}
	for i := range data {
		t := strings.ToLower(data[i].Type)
		if t == "disk" {
			t = "stripe"
		}
		if t == "" {
			continue
		}
		if n[t] == 0 {
			order = append(order, t)
		}
		n[t]++
	}
	for i, t := range order {
		if n[t] > 1 && t != "stripe" {
			order[i] = fmt.Sprintf("%d × %s", n[t], t)
		}
	}
	return strings.Join(order, " + ")
}

func pctText(p *float64) string {
	if p == nil {
		return ""
	}
	return fmt.Sprintf(" (%.0f%%)", *p)
}

// mentions: the alert text names this disk ("/dev/sda", "sda").
func mentions(text, disk string) bool {
	re := regexp.MustCompile(`(^|[^A-Za-z0-9])(/dev/)?` + regexp.QuoteMeta(disk) + `([^A-Za-z0-9]|$)`)
	return re.MatchString(text)
}

var reTags = regexp.MustCompile(`<[^>]+>`)

func alertText(a wireAlert) string {
	t := strings.TrimSpace(reTags.ReplaceAllString(a.Formatted, " "))
	t = strings.Join(strings.Fields(t), " ")
	if len(t) > 140 {
		t = t[:140] + "…"
	}
	return t
}
