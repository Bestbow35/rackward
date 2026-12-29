package qnap

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"strconv"
	"strings"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// devKey: a QNAP collector reports one NAS.
const devKey = "nas"

func decode[T any](raw collector.Raw, file string) (*T, error) {
	b, ok := raw[file]
	if !ok {
		return nil, nil
	}
	v := new(T)
	if err := json.Unmarshal(b, v); err != nil {
		return nil, fmt.Errorf("qnap %s: %w", file, err)
	}
	return v, nil
}

func atoi(s string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(s))
	return n
}

// num reads "12.8 %", "128728.0" or "2800318676992".
func num(s string) (float64, bool) {
	f, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), "%")), 64)
	return f, err == nil && f >= 0 && f < 1e19
}

// version is "h5.2.10.3577 build 20260731", the way the update answer writes it.
func version(s *System) string {
	v := strings.TrimSpace(s.Version)
	if n := strings.TrimSpace(s.Number); n != "" && v != "" {
		v += "." + n
	}
	if b := strings.TrimSpace(s.Build); b != "" && v != "" {
		v += " build " + b
	}
	return v
}

func parse(name string, raw collector.Raw, host string) (*collector.Snapshot, error) {
	snap := collector.NewSnapshot(name, Kind)
	sys, err := decode[System](raw, FileSystem)
	if err != nil {
		return nil, err
	}
	if sys == nil {
		return nil, errors.New("qnap: " + FileSystem + " missing")
	}
	os := strings.TrimSpace(sys.OS)
	if os == "" {
		os = "QTS"
	}
	dev := model.Device{Key: devKey, Kind: model.KindNAS, Vendor: "QNAP", Model: strings.TrimSpace(sys.Model),
		Name: sys.Hostname, Hostname: sys.Hostname, Serial: strings.TrimSpace(sys.Serial), OS: os,
		OSVersion: version(sys), Status: model.StatusUp, Source: Kind}
	if dev.Name == "" {
		dev.Name = dev.Model
	}
	if a, err := netip.ParseAddr(host); err == nil {
		dev.MgmtIP = a.String()
	}
	snap.Devices = append(snap.Devices, dev)
	parseNICs(snap, sys)
	parseUsage(snap, sys)

	pools, err := decode[Pools](raw, FilePools)
	if err != nil {
		return nil, err
	}
	poolFree := parsePools(snap, pools)
	if err := parseVolumes(snap, raw, pools, poolFree); err != nil {
		return nil, err
	}
	disks, err := decode[Disks](raw, FileDisks)
	if err != nil {
		return nil, err
	}
	found := parseDisks(snap, disks)
	if raw[FileVolumes] != nil || raw[FileDisks] != nil {
		snap.HealthRead = append(snap.HealthRead, devKey)
		// A part that wasn't read: what is missing from it isn't gone.
		if found == 0 || raw[FileVolumes] == nil || raw[FilePools] == nil {
			snap.HealthPartly = append(snap.HealthPartly, devKey)
		}
	}

	up, err := decode[Update](raw, FileUpdate)
	if err != nil {
		return nil, err
	}
	if up != nil {
		u := model.UpdateInfo{DeviceKey: devKey, Source: snap.Collector, Product: "QNAP " + os, Current: version(sys)}
		if n := strings.TrimSpace(up.NewVersion); n != "" && !strings.EqualFold(n, "none") {
			u.Latest = n
		}
		snap.Updates = append(snap.Updates, u)
	}

	if m, ok := raw[FileMissing]; ok {
		for _, l := range strings.Split(strings.TrimSpace(string(m)), "\n") {
			snap.Warnf("not read: %s", l)
		}
	}
	snap.Sort()
	return snap, nil
}

func parseNICs(snap *collector.Snapshot, sys *System) {
	trunkOf := map[string]string{}
	for _, t := range sys.Trunks {
		for _, m := range t.Members {
			trunkOf[m] = t.Name
		}
		snap.Interfaces = append(snap.Interfaces, model.Interface{DeviceKey: devKey, Name: t.Name, Label: t.Label,
			Kind: model.IfBond, OperUp: t.Status == "1", Source: Kind})
		addAddress(snap, t.Name, t.IP, t.Mask)
	}
	for _, n := range sys.NICs {
		name := n.Name
		if name == "" {
			name = "eth" + strconv.Itoa(n.Index-1)
		}
		snap.Interfaces = append(snap.Interfaces, model.Interface{DeviceKey: devKey, Name: name, Label: n.Label,
			Kind: model.IfEthernet, MAC: model.MustMAC(n.MAC), PortIndex: n.Index, OperUp: n.Status == "1",
			BondParent: trunkOf[name], Source: Kind})
		if trunkOf[name] == "" { // a member's address is the trunk's
			addAddress(snap, name, n.IP, n.Mask)
		}
	}
}

func addAddress(snap *collector.Snapshot, port, address, mask string) {
	ip, err := netip.ParseAddr(address)
	if err != nil || ip.IsUnspecified() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
		return
	}
	snap.Addresses = append(snap.Addresses, model.Address{DeviceKey: devKey, Interface: port, IP: ip.String(),
		PrefixLen: model.MaskBits(mask), Source: Kind})
}

func parseUsage(snap *collector.Snapshot, sys *System) {
	u := model.Usage{DeviceKey: devKey, Source: snap.Collector}
	if p, ok := num(sys.CPUUsage); ok && p <= 100 {
		u.CPUPct = &p
	}
	total, ok := num(sys.MemTotal)
	if free, okFree := num(sys.MemFree); ok && total > 0 {
		u.MemTotal = int64(total * (1 << 20))
		if okFree && free <= total {
			used := int64((total - free) * (1 << 20))
			u.MemUsed = &used
		}
	}
	t := sys.Uptime
	u.UptimeS = float64(atoi(t.Days)*86400 + atoi(t.Hours)*3600 + atoi(t.Minutes)*60 + atoi(t.Seconds))
	snap.Usage = append(snap.Usage, u)
}

// state grades a QNAP status code: 0 is ready, a negative number is an error,
// anything else (the NAS doesn't say what) needs a look.
func state(h *model.Health, what, code string) {
	switch n, err := strconv.Atoi(strings.TrimSpace(code)); {
	case err != nil || n == 0:
		return
	case n < 0:
		h.Status = h.Status.Worse(model.HealthDegraded)
	default:
		h.Status = h.Status.Worse(model.HealthWarning)
	}
	h.Reasons = append(h.Reasons, what+" status "+strings.TrimSpace(code))
}

// thickOnly: the pools whose volumes are all thick. How much of such a pool is
// handed out to them says nothing about how full it is.
func thickOnly(p *Pools) map[string]bool {
	out := map[string]bool{}
	for _, v := range p.Volumes {
		if seen, ok := out[v.Pool]; !ok || seen {
			out[v.Pool] = v.thick()
		}
	}
	return out
}

// parsePools adds one health item per pool and returns each pool's free bytes.
func parsePools(snap *collector.Snapshot, p *Pools) map[string]float64 {
	free := map[string]float64{}
	if p == nil {
		return free
	}
	thick := thickOnly(p)
	for _, x := range p.Pools {
		h := model.Health{DeviceKey: devKey, Kind: model.HealthPool, Name: "pool" + x.ID, Source: Kind, Status: model.HealthOK,
			Partial: x.Status == "", Detail: map[string]any{"state": x.Status}}
		state(&h, "storage pool", x.Status)
		size, okSize := num(x.Capacity)
		used, okUsed := num(x.Used)
		if okSize && size > 0 {
			h.Detail["size"] = size
			switch {
			case okUsed && thick[x.ID]:
				h.Detail["allocated"] = used
			case okUsed:
				pct := used / size * 100
				h.UsedPct = &pct
				h.Detail["used"] = used
			}
		}
		if f, ok := num(x.Free); ok {
			free[x.ID] = f
		}
		snap.Health = append(snap.Health, h)
	}
	return free
}

// parseVolumes: each volume's health and size, and its shared folders
// (decision 0046). On QuTS hero every shared folder is a volume of its own
// with the same name: that is listed once, as the folder.
func parseVolumes(snap *collector.Snapshot, raw collector.Raw, pools *Pools, poolFree map[string]float64) error {
	u, err := decode[Usage](raw, FileVolumes)
	if err != nil || u == nil {
		return err
	}
	poolOf, thin := map[string]string{}, map[string]bool{}
	if pools != nil {
		for _, v := range pools.Volumes {
			poolOf[v.Volume] = v.Pool
			thin[v.Volume] = v.thin()
		}
	}
	sizes := map[string]VolumeUse{}
	for _, s := range u.Sizes {
		sizes[s.ID] = s
	}
	for _, v := range u.Volumes {
		name := v.Label
		if name == "" {
			name = "Volume " + v.ID
		}
		h := model.Health{DeviceKey: devKey, Kind: model.HealthStorage, Name: name, Source: Kind, Status: model.HealthOK,
			Partial: v.Status == "", Detail: map[string]any{"state": v.Status}}
		state(&h, "volume", v.Status)
		pool := poolOf[v.ID]
		if _, ok := poolFree[pool]; ok {
			h.Detail["pool"] = "pool" + pool
		}
		s := sizes[v.ID]
		total, okTotal := num(s.Total)
		free, okFree := num(s.Free)
		if !okTotal || !okFree || total <= 0 || free > total {
			snap.Health = append(snap.Health, h) // locked or not mounted: no size
			continue
		}
		used := total - free
		// A thin volume reports room its pool no longer has. A thick one has its
		// room already, so a pool that is all handed out says nothing about it.
		if f, ok := poolFree[pool]; ok && thin[v.ID] {
			free = min(free, f)
		}
		// size is what the volume can hold now, so the fill level and the forecast agree.
		if used+free > 0 {
			pct := used / (used + free) * 100
			h.UsedPct = &pct
			h.Detail["size"], h.Detail["used"] = used+free, used
		}
		snap.Health = append(snap.Health, h)

		var folders []Folder
		for _, f := range s.Folders {
			if f.Name != "" && f.Type != "system" {
				folders = append(folders, f)
			}
		}
		alone := len(folders) == 1 && folders[0].Name == name
		if !alone {
			snap.Storage = append(snap.Storage, model.StorageArea{DeviceKey: devKey, Source: snap.Collector,
				Kind: model.AreaVolume, Name: name, Used: int64(used), Available: int64(free), Own: int64(used)})
		}
		for _, f := range folders {
			n, ok := num(f.Used)
			if !ok || (!alone && f.Name == name) {
				continue // an area's name is its key
			}
			a := model.StorageArea{DeviceKey: devKey, Source: snap.Collector, Kind: model.AreaShare, Name: f.Name,
				Used: int64(n), Available: int64(free), In: name}
			if alone {
				a.Own = int64(used)
				a.In = ""
				if h.Detail["pool"] != nil {
					a.In = "pool" + pool
				}
			}
			snap.Storage = append(snap.Storage, a)
		}
	}
	return nil
}

// capacity reads "931.51 GB" (QNAP counts in 1024s) as bytes.
func capacity(s string) (float64, bool) {
	n, unit, _ := strings.Cut(strings.TrimSpace(s), " ")
	f, ok := num(n)
	shift := map[string]int{"MB": 20, "GB": 30, "TB": 40, "PB": 50}[strings.ToUpper(unit)]
	if !ok || shift == 0 {
		return 0, false
	}
	return float64(int64(f * float64(int64(1)<<shift))), true
}

// parseDisks adds one health item per drive and returns how many there are.
func parseDisks(snap *collector.Snapshot, d *Disks) int {
	if d == nil {
		return 0
	}
	n := 0
	for _, x := range d.Disks {
		if strings.TrimSpace(x.Model) == "" {
			continue // an empty bay
		}
		name := strings.TrimSpace(x.Alias)
		if name == "" {
			name = x.Number
		}
		word := strings.ToLower(strings.TrimSpace(x.Health))
		ssd := x.SSD == "1"
		kind := "hdd"
		if ssd {
			kind = "ssd"
		}
		h := model.Health{DeviceKey: devKey, Kind: model.HealthDisk, Name: name, Source: Kind, Status: model.HealthOK,
			Detail: map[string]any{"model": strings.TrimSpace(x.Model), "serial": strings.TrimSpace(x.Serial), "slot": x.Number,
				"ssd": ssd, "type": kind, "smart": x.Health}}
		switch word {
		case "ok", "good", "normal":
		case "", "--":
			h.Partial = true // no SMART verdict: not better than it was
		case "error", "abnormal", "failed", "bad":
			h.Status, h.Reasons = model.HealthDegraded, []string{"SMART " + word}
		default:
			h.Status, h.Reasons = model.HealthWarning, []string{"SMART " + word}
		}
		state(&h, "drive", x.Status)
		if size, ok := capacity(x.Capacity); ok {
			h.Detail["size"] = size
		}
		if t, ok := num(x.TempC); ok && t > 0 && t < 200 {
			h.TempC = &t
		}
		snap.Health = append(snap.Health, h)
		n++
	}
	return n
}
