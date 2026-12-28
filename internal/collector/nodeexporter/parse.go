package nodeexporter

import (
	"cmp"
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// devKey: one node_exporter reports one machine.
const devKey = "host"

// Parse turns node_exporter's page into a snapshot. Pure.
func Parse(name string, raw collector.Raw) (*collector.Snapshot, error) {
	snap := collector.NewSnapshot(name, Kind)
	p := readPage(raw[FileMetrics])
	uname := p.info("node_uname_info")
	if uname == nil && p["node_memory_MemTotal_bytes"] == nil {
		return nil, errors.New("node_exporter: the page says nothing about the system (its uname and meminfo parts are switched off)")
	}
	h := host{snap: snap, p: p, sealed: inContainer(p)}
	h.device(name, uname, strings.TrimSpace(string(raw[FileHost])))
	h.usage(readPage(raw[FileCPU]))
	h.filesystems()
	if !h.sealed { // what follows belongs to the machine a container runs on
		h.arrays()
		h.disks()
		h.temperatures()
	}
	h.upkeep()
	snap.HealthRead = []string{devKey}
	return snap, nil
}

type host struct {
	snap *collector.Snapshot
	p    page
	// sealed: it runs in a container (LXC), which shows its host's hardware as
	// if it were its own.
	sealed bool
}

func (h *host) add(x model.Health) {
	x.DeviceKey, x.Source, x.Yields = devKey, Kind, true
	x.Status = cmp.Or(x.Status, model.HealthOK)
	h.snap.Health = append(h.snap.Health, x)
}

// guestVolume is how Proxmox names a container's disk.
var guestVolume = regexp.MustCompile(`(^|[/-])(vm|subvol|basevol|base)-+\d+-+disk-+\d+`)

func inContainer(p page) bool {
	for _, s := range p["node_filesystem_size_bytes"] {
		if s.labels["mountpoint"] == "/" && guestVolume.MatchString(s.labels["device"]) {
			return true
		}
	}
	return false
}

// dockerName is the host name Docker makes up: node_exporter then runs in a
// container that has a network of its own.
var dockerName = regexp.MustCompile(`^[0-9a-f]{12}$`)

func (h *host) device(source string, uname map[string]string, addr string) {
	full := uname["nodename"]
	short, _, _ := strings.Cut(full, ".")
	if _, err := netip.ParseAddr(full); err == nil {
		short = full
	}
	boxed := dockerName.MatchString(full)
	if boxed {
		full, short = "", source
		h.snap.Warnf("node_exporter runs in a container with its own network, so this machine's name and network cards aren't known: start it with the host's network (the guide shows how)")
	}
	d := model.Device{Key: devKey, Kind: model.KindServer, Name: cmp.Or(short, source), Hostname: full, OS: "Linux",
		Status: model.StatusUp, MayBeGuest: true, Yields: true, Source: Kind}
	if o := h.p.info("node_os_info"); o != nil {
		d.OS, d.OSVersion = cmp.Or(o["name"], o["id"], "Linux"), cmp.Or(o["version_id"], o["version_codename"], o["build_id"])
	}
	if !h.sealed {
		d.Vendor, d.Model = product(h.p.info("node_dmi_info"))
	}
	ip, err := netip.ParseAddr(addr)
	if known := err == nil && !ip.IsLoopback(); known {
		d.MgmtIP = ip.String()
	}
	if !boxed {
		h.network(&d)
	}
	if d.MgmtIP != "" && !slices.ContainsFunc(h.snap.Addresses, func(a model.Address) bool { return a.IP == d.MgmtIP }) {
		h.snap.Addresses = append(h.snap.Addresses, model.Address{DeviceKey: devKey, IP: d.MgmtIP, Source: Kind})
	}
	h.snap.Devices = append(h.snap.Devices, d)
}

// filler is what board makers leave in the fields for a name, and what virtual
// machines say they are.
var filler = regexp.MustCompile(`(?i)o\.?e\.?m|^(system |base ?board )?(manufacturer|product name|version)$|default string|not (specified|applicable|available)|^(none|unknown|invalid|n/?a|x+|0+|123456789)$` +
	`|qemu|kvm|vmware|virtualbox|innotek|bochs|^xen|virtual machine|openstack|^standard pc|google compute|amazon ec2`)

func product(dmi map[string]string) (vendor, mdl string) {
	ok := func(s string) bool { return s != "" && !filler.MatchString(s) }
	if virtual := dmi["system_vendor"] + " " + dmi["product_name"]; strings.Contains(strings.ToLower(virtual), "qemu") {
		return "", ""
	}
	vendor, mdl = dmi["system_vendor"], dmi["product_name"]
	if !ok(mdl) || !ok(vendor) {
		vendor, mdl = dmi["board_vendor"], dmi["board_name"]
	}
	if !ok(mdl) || !ok(vendor) {
		return "", ""
	}
	return vendor, mdl
}

// tunnels and other interfaces no cable or network of the house ends in.
var tunnels = []string{"tun", "tap", "wg", "tailscale", "zt", "nebula", "dummy", "ifb", "sit", "ip6tnl", "gre", "gretap", "erspan", "vxlan", "wt"}

func ifaceKind(n string) model.InterfaceKind {
	has := func(ps ...string) bool {
		return slices.ContainsFunc(ps, func(p string) bool { return strings.HasPrefix(n, p) })
	}
	switch {
	case strings.Contains(n, ".") || has("vlan"):
		return model.IfVLAN
	case has("br", "vmbr"):
		return model.IfBridge
	case has("bond", "team"):
		return model.IfBond
	case has("wl"):
		return model.IfWireless
	case has("eth", "en", "em", "ib", "usb", "lan", "wan"):
		return model.IfEthernet
	}
	return model.IfVirtual
}

func (h *host) network(d *model.Device) {
	proto, speed := h.p.by("node_network_protocol_type", "device"), h.p.by("node_network_speed_bytes", "device")
	var ifs []model.Interface
	for _, s := range h.p["node_network_info"] {
		n := s.labels["device"]
		if n == "" || model.InternalInterface(n) || slices.ContainsFunc(tunnels, func(t string) bool { return strings.HasPrefix(n, t) }) {
			continue
		}
		if t, ok := proto[n]; ok && t != 1 { // 1 = Ethernet
			continue
		}
		i := model.Interface{DeviceKey: devKey, Name: n, Label: s.labels["ifalias"], MAC: model.MustMAC(s.labels["address"]),
			Kind: ifaceKind(n), OperUp: s.labels["operstate"] == "up", Source: Kind}
		if h.sealed {
			i.Kind = model.IfVirtual
		}
		if v := speed[n]; i.OperUp && v > 0 {
			i.SpeedMbps = int(v * 8 / 1e6)
		}
		ifs = append(ifs, i)
	}
	// A bridge, a VLAN and a bond have the MAC of the card below them: only the
	// card keeps it, or one machine's MAC would be in several places.
	slices.SortStableFunc(ifs, func(a, b model.Interface) int {
		if pa, pb := a.Kind.IsPhysical(), b.Kind.IsPhysical(); pa != pb {
			if pa {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Name, b.Name)
	})
	// The cards of a bond all show the bond's MAC, not their own: then it is
	// the bond's alone.
	cards, bond := map[string]int{}, map[string]bool{}
	for _, i := range ifs {
		if i.Kind.IsPhysical() {
			cards[i.MAC]++
		}
		bond[i.MAC] = bond[i.MAC] || i.Kind == model.IfBond
	}
	for i := range ifs {
		if m := ifs[i].MAC; m != "" {
			if slices.Contains(d.MACs, m) || cards[m] > 1 && bond[m] && ifs[i].Kind != model.IfBond {
				ifs[i].MAC = ""
			} else {
				d.MACs = append(d.MACs, m)
			}
		}
		h.snap.Interfaces = append(h.snap.Interfaces, ifs[i])
	}
	for _, s := range h.p["node_network_address_info"] { // off unless asked for (--collector.netdev.address-info)
		a, err := netip.ParseAddr(s.labels["address"])
		n := s.labels["device"]
		if err != nil || !model.CountableIP(a, n) || !slices.ContainsFunc(ifs, func(i model.Interface) bool { return i.Name == n }) {
			continue
		}
		h.snap.Addresses = append(h.snap.Addresses, model.Address{DeviceKey: devKey, Interface: n, IP: a.Unmap().String(),
			PrefixLen: model.MaskBits(s.labels["netmask"]), Source: Kind})
	}
}

// cpu adds up the processor's time, idle and in all, and counts its cores.
// Time a VM's host kept for others ("steal") isn't this machine's to use.
func cpu(p page) (idle, all float64, cores int) {
	seen := map[string]bool{}
	for _, s := range p["node_cpu_seconds_total"] {
		seen[s.labels["cpu"]] = true
		switch s.labels["mode"] {
		case "idle", "iowait":
			idle += s.v
			all += s.v
		case "steal", "guest", "guest_nice":
		default:
			all += s.v
		}
	}
	return idle, all, len(seen)
}

func (h *host) usage(before page) {
	u := model.Usage{DeviceKey: devKey, Source: Kind}
	i1, a1, c1 := cpu(before)
	i2, a2, c2 := cpu(h.p)
	u.CPUs = c2
	if c1 == c2 && a2 > a1 && i2 >= i1 {
		u.CPUPct = model.F(max(0, min(100, 100*(1-(i2-i1)/(a2-a1)))))
	}
	if v, ok := h.p.one("node_load1"); ok && !h.sealed { // a container is told its host's
		u.Load1 = &v
	}
	total, _ := h.p.one("node_memory_MemTotal_bytes")
	avail, ok := h.p.one("node_memory_MemAvailable_bytes")
	if !ok { // before Linux 3.14
		free, f := h.p.one("node_memory_MemFree_bytes")
		buf, _ := h.p.one("node_memory_Buffers_bytes")
		cached, _ := h.p.one("node_memory_Cached_bytes")
		avail, ok = free+buf+cached, f
	}
	if total > 0 {
		u.MemTotal = int64(total)
		if ok && avail <= total {
			used := int64(total - avail)
			u.MemUsed = &used
		}
	}
	boot, okB := h.p.one("node_boot_time_seconds")
	now, okN := h.p.one("node_time_seconds")
	if okB && okN && boot > 0 && now > boot && !h.sealed {
		u.UptimeS = now - boot
	}
	if !u.Empty() {
		h.snap.Usage = append(h.snap.Usage, u)
	}
}

// notDisks are filesystems that are no disk of this machine: made up by the
// system, read-only images that are always full, and other machines' shares
// (they are on the machine that shares them).
var notDisks = regexp.MustCompile(`^(tmpfs|devtmpfs|ramfs|overlay|overlayfs|aufs|squashfs|iso9660|udf|erofs|cramfs|rootfs|autofs|efivarfs|configfs|nsfs|nfs\d?|cifs|smb\w*|ceph|glusterfs|9p|virtiofs|lxcfs|fuse(\..*|ctl)?|fuseblk\..*)$`)

func (h *host) filesystems() {
	type disk struct {
		mount, dev, fs    string
		size, free, avail float64
	}
	key := func(s sample) string { return s.labels["device"] + "\x00" + s.labels["mountpoint"] }
	vals := func(name string) map[string]float64 {
		m := map[string]float64{}
		for _, s := range h.p[name] {
			m[key(s)] = s.v
		}
		return m
	}
	free, avail, ro, bad := vals("node_filesystem_free_bytes"), vals("node_filesystem_avail_bytes"), vals("node_filesystem_readonly"), vals("node_filesystem_device_error")
	best := map[string]disk{} // one filesystem mounted at several places, or a pool's datasets, count once
	for _, s := range h.p["node_filesystem_size_bytes"] {
		k := key(s)
		d := disk{mount: s.labels["mountpoint"], dev: s.labels["device"], fs: s.labels["fstype"], size: s.v, avail: avail[k]}
		f, ok := free[k]
		if d.free = f; !ok {
			d.free = d.avail
		}
		if s.v <= 0 || d.mount == "" || bad[k] == 1 || notDisks.MatchString(d.fs) || strings.HasPrefix(d.mount, "/snap/") ||
			strings.HasPrefix(d.mount, "/var/lib/docker/") || strings.HasPrefix(d.mount, "/var/lib/containers/") {
			continue
		}
		id := d.dev
		if d.fs == "zfs" {
			id, _, _ = strings.Cut(d.dev, "/")
		}
		if b, have := best[id]; !have || len(d.mount) < len(b.mount) || len(d.mount) == len(b.mount) && d.mount < b.mount {
			best[id] = d
		}
	}
	list := make([]disk, 0, len(best))
	for _, d := range best {
		list = append(list, d)
	}
	slices.SortFunc(list, func(a, b disk) int { return strings.Compare(a.mount, b.mount) })
	for _, d := range list {
		used := d.size - d.free
		if used+d.avail <= 0 {
			continue
		}
		x := model.Health{Kind: model.HealthFilesystem, Name: d.mount, UsedPct: model.F(100 * used / (used + d.avail)),
			Detail: map[string]any{"total": int64(d.size), "used": int64(used), "avail": int64(d.avail), "fs": d.fs, "dev": d.dev}}
		// The share kept for root counts as neither used nor free, as in df: without it the sizes fit the percentage.
		if usable := used + d.avail; usable < d.size {
			x.Detail["usable"] = int64(usable)
		}
		// ext filesystems go read-only by themselves when the disk fails under them.
		if ro[d.dev+"\x00"+d.mount] == 1 && d.mount == "/" && strings.HasPrefix(d.fs, "ext") {
			x.Status, x.Reasons = model.HealthDegraded, []string{"mounted read-only: usually after a disk error"}
		}
		h.add(x)
	}
}

func (h *host) arrays() {
	required := h.p.by("node_md_disks_required", "device")
	disks, states := map[string]map[string]float64{}, map[string][]string{}
	var order []string
	for _, s := range h.p["node_md_disks"] {
		dev := s.labels["device"]
		if disks[dev] == nil {
			disks[dev] = map[string]float64{}
			order = append(order, dev)
		}
		disks[dev][s.labels["state"]] = s.v
	}
	for _, s := range h.p["node_md_state"] {
		if s.v == 1 {
			states[s.labels["device"]] = append(states[s.labels["device"]], s.labels["state"])
		}
	}
	slices.Sort(order)
	for _, dev := range order {
		d, need := disks[dev], required[dev]
		x := model.Health{Kind: model.HealthPool, Name: dev, Detail: map[string]any{"type": "mdraid", "disks": int(need)}}
		has := func(s string) bool { return slices.Contains(states[dev], s) }
		if missing := need - d["active"]; missing > 0 && need > 0 {
			x.Status = model.HealthDegraded
			x.Reasons = append(x.Reasons, fmt.Sprintf("%.0f of %.0f disks missing or failed", missing, need))
		} else if n := d["failed"]; n > 0 {
			x.Status = model.HealthWarning
			x.Reasons = append(x.Reasons, fmt.Sprintf("%.0f failed %s still in it", n, plural(n, "disk")))
		}
		switch {
		case has("inactive"):
			// An array of external metadata's container is "inactive" by nature and needs no disks.
			if need > 0 {
				x.Status = model.HealthDegraded
				x.Reasons = append(x.Reasons, "not running")
			}
		case has("recovering"):
			x.Status = x.Status.Worse(model.HealthWarning)
			x.Reasons = append(x.Reasons, "rebuilding")
		case has("resync"), has("check"):
			x.Detail["scrubbing"] = true
		}
		if need > 0 {
			h.add(x)
		}
	}
	for _, s := range h.p["node_zfs_zpool_state"] {
		if s.v != 1 {
			continue
		}
		x := model.Health{Kind: model.HealthPool, Name: s.labels["zpool"], Detail: map[string]any{"type": "zfs"}}
		if st := s.labels["state"]; !strings.EqualFold(st, "online") {
			x.Status, x.Reasons = model.HealthDegraded, []string{"pool " + strings.ToUpper(st)}
		}
		h.add(x)
	}
}

func plural(n float64, one string) string {
	if n == 1 {
		return one
	}
	return one + "s"
}

// disks are what the smartmon and nvme scripts say about each disk.
func (h *host) disks() {
	val := func(metric, disk, typ string) (float64, bool) {
		for _, s := range h.p[metric] {
			if s.labels["disk"] == disk && s.labels["type"] == typ {
				return s.v, true
			}
		}
		return 0, false
	}
	seen := map[string]bool{}
	for _, s := range h.p["smartmon_device_info"] {
		disk, typ := s.labels["disk"], s.labels["type"]
		n := strings.TrimPrefix(disk, "/dev/")
		if _, slot, ok := strings.Cut(typ, ","); ok { // behind a RAID card: one device name, many disks
			n += " disk " + slot
		}
		healthy, ok := val("smartmon_device_smart_healthy", disk, typ)
		if n == "" || seen[n] || !ok {
			continue // no verdict: a virtual disk, or a USB box that doesn't pass it on
		}
		// The script writes "not healthy" for a disk without SMART too (every VM's QEMU disk).
		if v, ok := val("smartmon_device_smart_available", disk, typ); ok && v == 0 && healthy != 1 {
			continue
		}
		if v, ok := val("smartmon_device_smart_enabled", disk, typ); ok && v == 0 && healthy != 1 {
			continue
		}
		seen[n] = true
		x := model.Health{Kind: model.HealthDisk, Name: n, Detail: map[string]any{
			"model": cmp.Or(s.labels["device_model"], strings.TrimSpace(s.labels["vendor"]+" "+s.labels["product"])), "serial": s.labels["serial_number"]}}
		if healthy != 1 {
			x.Status, x.Reasons = model.HealthDegraded, []string{"SMART FAILED"}
		}
		attrs := map[string]any{}
		for _, a := range []struct{ metric, key, word string }{
			{"reallocated_sector_ct", "reallocated", "reallocated"},
			{"current_pending_sector", "pending", "pending"},
			{"offline_uncorrectable", "offline_uncorrectable", ""},
			{"power_on_hours", "power_on_hours", ""},
		} {
			v, ok := val("smartmon_"+a.metric+"_raw_value", disk, typ)
			if !ok {
				continue
			}
			attrs[a.key] = int64(v)
			if a.word != "" && v > 0 {
				x.Status = x.Status.Worse(model.HealthWarning)
				x.Reasons = append(x.Reasons, fmt.Sprintf("%.0f %s sectors", v, a.word))
			}
		}
		x.Detail["attributes"] = attrs
		for _, m := range []string{"temperature_celsius", "airflow_temperature_cel", "temperature_internal"} {
			if v, ok := val("smartmon_"+m+"_raw_value", disk, typ); ok && v > 0 && v < 120 {
				x.TempC = &v
				break
			}
		}
		for _, m := range []string{"percent_lifetime_remain", "media_wearout_indicator", "wear_leveling_count"} {
			if v, ok := val("smartmon_"+m+"_value", disk, typ); ok && v > 0 && v <= 100 {
				x.LifeLeftPct = &v
				break
			}
		}
		h.add(x)
	}
	first := func(dev string, metrics ...string) (float64, bool) {
		for _, m := range metrics {
			for _, s := range h.p[m] {
				if strings.TrimPrefix(s.labels["device"], "/dev/") == dev {
					return s.v, true
				}
			}
		}
		return 0, false
	}
	about := map[string]map[string]string{}
	for _, s := range h.p["nvme_device_info"] {
		about[strings.TrimPrefix(s.labels["device"], "/dev/")] = s.labels
	}
	for _, m := range []string{"nvme_critical_warning", "nvme_critical_warning_total"} {
		for _, s := range h.p[m] {
			dev := strings.TrimPrefix(s.labels["device"], "/dev/")
			if dev == "" || seen[dev] {
				continue
			}
			seen[dev] = true
			x := model.Health{Kind: model.HealthDisk, Name: dev, Detail: map[string]any{}}
			if l := about[dev]; l != nil {
				x.Detail["model"], x.Detail["serial"] = l["model"], l["serial"]
			}
			if s.v != 0 {
				x.Status, x.Reasons = model.HealthDegraded, []string{criticalWarning(int(s.v))}
			}
			attrs := map[string]any{}
			if v, ok := first(dev, "nvme_media_errors_total"); ok {
				attrs["media_errors"] = int64(v)
				if v > 0 {
					x.Status = x.Status.Worse(model.HealthWarning)
					x.Reasons = append(x.Reasons, fmt.Sprintf("%.0f media %s", v, plural(v, "error")))
				}
			}
			if v, ok := first(dev, "nvme_power_on_hours_total"); ok {
				attrs["power_on_hours"] = int64(v)
			}
			x.Detail["attributes"] = attrs
			if v, ok := first(dev, "nvme_temperature_celsius"); ok && v > 0 && v < 150 {
				x.TempC = &v
			}
			if v, ok := first(dev, "nvme_percentage_used_ratio"); ok {
				x.LifeLeftPct = model.F(max(0, float64(int(100-v*100+0.5))))
			}
			h.add(x)
		}
	}
}

// criticalWarning says what an NVMe drive's warning bits mean.
func criticalWarning(bits int) string {
	var out []string
	for i, w := range []string{"spare space used up", "too hot or too cold", "no longer reliable", "read-only now", "its backup power failed"} {
		if bits&(1<<i) != 0 {
			out = append(out, w)
		}
	}
	if len(out) == 0 {
		return "the drive reports a critical warning"
	}
	return "the drive warns: " + strings.Join(out, ", ")
}

var cpuChips = map[string]bool{"coretemp": true, "k10temp": true, "zenpower": true, "cpu_thermal": true, "soc_thermal": true, "cpu": true}

// temperatures: one for each processor and NVMe drive. The dozens of other
// sensors a board has are often not connected, and nobody can tell which.
func (h *host) temperatures() {
	names, labels := map[string]string{}, map[string]string{}
	for _, s := range h.p["node_hwmon_chip_names"] {
		names[s.labels["chip"]] = s.labels["chip_name"]
	}
	at := func(s sample) string { return s.labels["chip"] + "\x00" + s.labels["sensor"] }
	for _, s := range h.p["node_hwmon_sensor_label"] {
		labels[at(s)] = s.labels["label"]
	}
	crit, alarm := map[string]float64{}, map[string]float64{}
	for _, s := range h.p["node_hwmon_temp_crit_celsius"] {
		crit[at(s)] = s.v
	}
	for _, s := range h.p["node_hwmon_temp_crit_alarm_celsius"] {
		alarm[at(s)] = s.v
	}
	rank := func(l string) int { // Tdie is the true one where Tctl is raised on purpose
		switch {
		case l == "Tdie":
			return 4
		case strings.HasPrefix(l, "Package"), l == "Composite":
			return 3
		case l == "Tctl":
			return 2
		}
		return 1
	}
	best := map[string]sample{}
	var order []string
	for _, s := range h.p["node_hwmon_temp_celsius"] {
		c := s.labels["chip"]
		if chip := names[c]; !cpuChips[chip] && chip != "nvme" || s.v <= 0 || s.v > 150 {
			continue
		}
		b, have := best[c]
		if !have {
			order = append(order, c)
		}
		if r, rb := rank(labels[at(s)]), rank(labels[at(b)]); !have || r > rb || r == rb && s.v > b.v {
			best[c] = s
		}
	}
	slices.Sort(order)
	cpus := 0
	for _, c := range order {
		if cpuChips[names[c]] {
			cpus++
		}
	}
	n := 0
	for _, c := range order {
		s := best[c]
		label := "NVMe drive " + strings.TrimPrefix(c, "nvme_")
		if cpuChips[names[c]] {
			if n++; cpus > 1 {
				label = fmt.Sprintf("Processor %d", n)
			} else {
				label = "Processor"
			}
		}
		x := model.Health{Kind: model.HealthSensor, Name: label, TempC: &s.v, Detail: map[string]any{"type": "temperature"}}
		if limit := crit[at(s)]; limit > 40 && limit < 150 {
			x.Detail["critical_c"] = limit
			if s.v >= limit {
				x.Status, x.Reasons = model.HealthDegraded, []string{fmt.Sprintf("%.0f °C, critical at %.0f °C", s.v, limit)}
			}
		}
		if alarm[at(s)] == 1 && len(x.Reasons) == 0 {
			x.Status, x.Reasons = model.HealthDegraded, []string{fmt.Sprintf("%.0f °C, too hot for it", s.v)}
		}
		h.add(x)
	}
	if cpus > 0 {
		return
	}
	for _, s := range h.p["node_thermal_zone_temp"] { // small boards, without a sensor chip
		if t := s.labels["type"]; (strings.HasPrefix(t, "cpu") || strings.HasPrefix(t, "soc") || t == "x86_pkg_temp") && s.v > 0 && s.v < 150 {
			h.add(model.Health{Kind: model.HealthSensor, Name: "Processor", TempC: &s.v, Detail: map[string]any{"type": "temperature"}})
			return
		}
	}
}

// staleAfter: the scripts run every few minutes to every day; older than this,
// their timer has stopped.
const staleAfter = 3 * 24 * time.Hour

// upkeep: updates that wait, and whether a restart is needed.
func (h *host) upkeep() {
	now, _ := h.p.one("node_time_seconds")
	for _, s := range h.p["node_textfile_mtime_seconds"] {
		if age := time.Duration((now - s.v) * float64(time.Second)); now > 0 && age > staleAfter {
			f := s.labels["file"]
			h.snap.Warnf("%s was last written %d days ago: the script behind it has stopped", f[strings.LastIndex(f, "/")+1:], int(age.Hours()/24))
		}
	}
	if v, ok := h.p.one("node_textfile_scrape_error"); ok && v > 0 {
		h.snap.Warnf("node_exporter can't read one of its script files: its own log says which")
	}
	if v, ok := h.p.one("node_reboot_required"); ok {
		x := model.Health{Kind: model.HealthRestart, Name: "system"}
		if v > 0 {
			x.Status, x.Reasons = model.HealthWarning, []string{"a restart is needed to finish its updates"}
		}
		h.add(x)
	}
	pending, security, counted := 0.0, 0.0, false
	for _, m := range []string{"apt_upgrades_pending", "yum_upgrades_pending", "pacman_updates_pending"} {
		for _, s := range h.p[m] {
			counted = true
			pending += s.v
			if strings.Contains(strings.ToLower(s.labels["origin"]), "security") {
				security += s.v
			}
		}
	}
	if !counted {
		return
	}
	d := h.snap.Devices[0]
	// Without a current version: a host whose own source reports its updates (Proxmox) keeps that report.
	u := model.UpdateInfo{DeviceKey: devKey, Source: h.snap.Collector, Product: d.OS, Packages: int(pending)}
	if security > 0 {
		u.Notes = fmt.Sprintf("%.0f of them %s", security, map[bool]string{true: "closes a security hole", false: "close security holes"}[security == 1])
	}
	if at, ok := h.p.one("apt_package_cache_timestamp_seconds"); ok && at > 0 {
		t := time.Unix(int64(at), 0).UTC()
		u.Checked = &t
	}
	h.snap.Updates = append(h.snap.Updates, u)
}
