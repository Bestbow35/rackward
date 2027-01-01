package unifidrive

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// devKey: a collector reports one NAS.
const devKey = "nas"

// nfsRoot is where the NAS exports its shared drives.
const nfsRoot = "/var/nfs/shared/"

func decode[T any](raw collector.Raw, file string) (*T, error) {
	b, ok := raw[file]
	if !ok {
		return nil, nil
	}
	v := new(T)
	if err := json.Unmarshal(b, v); err != nil {
		return nil, fmt.Errorf("unifi drive %s: %w", file, err)
	}
	return v, nil
}

func parse(name string, raw collector.Raw, host string) (*collector.Snapshot, error) {
	snap := collector.NewSnapshot(name, Kind)
	info, err := decode[DeviceInfo](raw, FileInfo)
	if err != nil {
		return nil, err
	}
	if info == nil {
		return nil, errors.New("unifi drive: " + FileInfo + " missing")
	}
	sys, err := decode[System](raw, FileSystem)
	if err != nil {
		return nil, err
	}
	dev := model.Device{Key: devKey, Kind: model.KindNAS, Name: info.Name, Vendor: "Ubiquiti", ModelCode: info.Model,
		OS: "UniFi OS", OSVersion: plainVersion(info.FirmwareVersion), Status: model.StatusUp, Source: Kind}
	if a, err := netip.ParseAddr(host); err == nil {
		dev.MgmtIP = a.String()
	}
	if sys != nil {
		if m := model.MustMAC(sys.MAC); m != "" {
			dev.ChassisID, dev.MACs = m, []string{m}
		}
		parseUpdates(snap, sys)
	}
	if dev.Name == "" {
		dev.Name = info.Model
	}
	snap.Devices = append(snap.Devices, dev)
	parseNetwork(snap, info)

	st, err := decode[Storage](raw, FileStorage)
	if err != nil {
		return nil, err
	}
	drives, err := decode[Drives](raw, FileDrives)
	if err != nil {
		return nil, err
	}
	if st != nil {
		parseHealth(snap, st)
		snap.HealthRead = append(snap.HealthRead, devKey)
		// The shared drives failed for now: report no storage, so the last
		// reading stays whole.
		if _, failed := raw[FileDrivesFailed]; !failed {
			parseAreas(snap, st, drives)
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

// --- system ---

// plainVersion: "v5.1.19+3fbc1da" is 5.1.19.
func plainVersion(s string) string {
	s, _, _ = strings.Cut(strings.TrimPrefix(strings.TrimSpace(s), "v"), "+")
	return s
}

// newer reports whether version a comes after b, number by number.
func newer(a, b string) bool {
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	for i := range max(len(as), len(bs)) {
		var x, y int
		if i < len(as) {
			x, _ = strconv.Atoi(as[i])
		}
		if i < len(bs) {
			y, _ = strconv.Atoi(bs[i])
		}
		if x != y {
			return x > y
		}
	}
	return false
}

// parseUpdates reports what the console says about its own updates. The short
// answer has no versions: nothing is reported, and the last report stays.
func parseUpdates(snap *collector.Snapshot, sys *System) {
	add := func(product, current, latest string, app bool) {
		current, latest = plainVersion(current), plainVersion(latest)
		if current == "" {
			return
		}
		u := model.UpdateInfo{DeviceKey: devKey, Source: snap.Collector, Product: product, App: app, Current: current}
		// The channel's latest can be older than an early-access version.
		if newer(latest, current) {
			u.Latest = latest
		}
		snap.Updates = append(snap.Updates, u)
	}
	add("UniFi OS", sys.Hardware.FirmwareVersion, sys.Firmware.Latest.Version, false)
	for _, a := range sys.Apps.Controllers {
		if a.Name == "drive" {
			add("UniFi Drive", a.Version, string(a.UpdateAvailable), true)
		}
	}
}

var reSpeed = regexp.MustCompile(`(?i)^(?:([\d.]+)\s*)?(G|M)bE$`)

// speed reads "GbE", "2.5 GbE", "10 GbE".
func speed(s string) int {
	m := reSpeed.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return 0
	}
	f := 1.0
	if m[1] != "" {
		f, _ = strconv.ParseFloat(m[1], 64)
	}
	if strings.EqualFold(m[2], "G") {
		f *= 1000
	}
	return int(f)
}

func parseNetwork(snap *collector.Snapshot, info *DeviceInfo) {
	count := map[string]int{}
	for _, n := range info.NetworkInterfaces {
		if n.InterfaceName == "" {
			continue
		}
		x := model.Interface{DeviceKey: devKey, Name: n.InterfaceName, Kind: model.IfEthernet, MAC: model.MustMAC(n.MAC),
			OperUp: n.Connected, Source: Kind}
		if strings.HasPrefix(n.Interface, "aggregate") {
			if !n.Connected {
				continue // listed even when the ports aren't bonded
			}
			x.Kind = model.IfBond
		} else {
			// The kernel's names mean nothing on the box: count each kind of port.
			what := map[string]string{"ethernet": "LAN", "sfp+": "SFP+", "sfp28": "SFP28"}[n.Interface]
			if what != "" {
				count[what]++
				x.Label = fmt.Sprintf("%s %d", what, count[what])
			}
		}
		if n.Connected {
			x.SpeedMbps = speed(n.LinkSpeed)
		}
		snap.Interfaces = append(snap.Interfaces, x)
		if ip, err := netip.ParseAddr(n.Address); err == nil && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() {
			snap.Addresses = append(snap.Addresses, model.Address{DeviceKey: devKey, Interface: x.Name, IP: ip.String(), Source: Kind})
		}
	}
}

// --- health ---

// words: "raidBadBlocksDetected" is "raid bad blocks detected".
func words(s string) string {
	var b strings.Builder
	for i, r := range strings.ReplaceAll(s, "_", " ") {
		if unicode.IsUpper(r) && i > 0 {
			b.WriteByte(' ')
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

// poolGrade maps Drive's status word. Work that is routine is fine; a rebuild
// means a disk was lost. A word nobody has seen needs a look.
func poolGrade(s string) model.HealthStatus {
	switch s {
	case "", "fullyOperational", "healthy", "noDataProtectionYet", "syncing", "expanding", "scrubbing", "scrubbingPaused":
		return model.HealthOK
	case "degraded", "atRisk", "failed", "raidBadBlocksAtRisk", "fileSystemIssue":
		return model.HealthDegraded
	}
	return model.HealthWarning
}

func diskGrade(s string) model.HealthStatus {
	switch s {
	case "", "optimal", "healthy":
		return model.HealthOK
	case "failed", "faulty", "failing", "damaged", "critical":
		return model.HealthDegraded
	}
	return model.HealthWarning
}

func poolName(p Pool) string {
	if p.Number == 0 {
		return p.ID
	}
	return "pool" + strconv.Itoa(p.Number)
}

func raise(h *model.Health, s model.HealthStatus, why string) {
	h.Status = h.Status.Worse(s)
	h.Reasons = append(h.Reasons, why)
}

func parseHealth(snap *collector.Snapshot, st *Storage) {
	names := map[string]string{}
	for _, p := range st.Pools {
		names[p.ID] = poolName(p)
		snap.Health = append(snap.Health, poolHealth(p))
	}
	for _, d := range st.Disks {
		addDisk(snap, d, "bay", names)
	}
	for _, d := range st.CacheSlots {
		addDisk(snap, d, "cache", names)
	}
}

func poolHealth(p Pool) model.Health {
	h := model.Health{DeviceKey: devKey, Kind: model.HealthPool, Name: poolName(p), Source: Kind, Status: model.HealthOK,
		Detail: map[string]any{"state": p.Status}}
	if g := poolGrade(p.Status); g != model.HealthOK {
		raise(&h, g, words(p.Status))
	}
	if p.Capacity > 0 {
		u := float64(p.Usage) / float64(p.Capacity) * 100
		h.UsedPct = &u
		h.Detail["size"], h.Detail["used"] = p.Capacity, p.Usage
	}
	for _, g := range p.RAIDGroups {
		if p.ActiveRAID != "" && g.ID != p.ActiveRAID {
			continue
		}
		h.Detail["raid"] = g.CurrentLevel
		if g.Progress > 0 && g.Progress < 100 {
			h.Detail["progress"] = fmt.Sprintf("%.0f%%", g.Progress)
		}
		if c, e := g.CurrentProtection, g.ExpectedProtection; c != nil && e != nil && *c < *e {
			why := fmt.Sprintf("RAID survives %d failed disks, should be %d", *c, *e)
			switch p.Status {
			case "syncing", "expanding", "noDataProtectionYet": // being built, not broken
				raise(&h, model.HealthWarning, why)
			default:
				raise(&h, model.HealthDegraded, why)
			}
		}
	}
	if c := p.Cache; c != nil && c.Status != "" && c.Status != "none" && poolGrade(c.Status) != model.HealthOK {
		raise(&h, model.HealthWarning, "SSD cache: "+words(c.Status))
	}
	if s := p.Scrubbing; s != nil {
		if s.Status != "" && s.Status != "idle" {
			h.Detail["scrubbing"] = words(s.Status)
		}
		if r := s.LastTaskRun; r != nil {
			switch r.Status {
			case "critical":
				raise(&h, model.HealthDegraded, "the last scrub found errors it couldn't repair")
			case "optimal", "repaired":
				// Its age counts only with a schedule: Drive has none by default.
				if t := r.FinishedAt.Time; s.Schedule.Enabled && !t.IsZero() {
					h.LastScrub = &t
				}
			}
		}
	}
	return h
}

func addDisk(snap *collector.Snapshot, d Disk, where string, pools map[string]string) {
	if d.State == "empty" || (d.Model == "" && d.Size == 0) {
		return
	}
	h := model.Health{DeviceKey: devKey, Kind: model.HealthDisk, Name: where + d.SlotID, Source: Kind, Status: model.HealthOK,
		Detail: map[string]any{"model": strings.TrimSpace(d.Model), "serial": strings.TrimSpace(d.Serial), "slot": where + " " + d.SlotID,
			"type": d.Type, "ssd": d.Type == "SSD", "size": d.Size, "state": d.State, "power_on_hours": d.PowerOnHours,
			"bad_sectors": d.BadSectors}}
	if p := pools[d.PoolID]; p != "" {
		h.Detail["pool"] = p
	}
	if g := diskGrade(d.State); g != model.HealthOK {
		raise(&h, g, words(d.State))
	}
	for _, r := range d.RiskReasons {
		if s, ok := r.(string); ok && s != "" {
			if w := words(s); !slices.Contains(h.Reasons, w) {
				raise(&h, model.HealthWarning, w)
			}
		} else if !slices.Contains(h.Reasons, "at risk, says UniFi Drive") {
			raise(&h, model.HealthWarning, "at risk, says UniFi Drive")
		}
	}
	if d.Uncorrectable > 0 {
		raise(&h, model.HealthWarning, fmt.Sprintf("%d uncorrectable sectors", d.Uncorrectable))
	}
	if d.Temperature > 0 {
		t := d.Temperature
		h.TempC = &t
	}
	if l := d.LifeSpan; l != nil && *l >= 0 && *l <= 100 {
		h.LifeLeftPct = l
	}
	snap.Health = append(snap.Health, h)
}

// --- storage areas (decision 0046) ---

func parseAreas(snap *collector.Snapshot, st *Storage, drives *Drives) {
	type pool struct {
		name string
		free int64
	}
	pools := map[string]pool{}
	for _, p := range st.Pools {
		x := pool{poolName(p), max(p.Capacity-p.Usage, 0)}
		pools[p.ID] = x
		snap.Storage = append(snap.Storage, model.StorageArea{DeviceKey: devKey, Source: snap.Collector, Kind: model.AreaPool,
			Name: x.name, Used: p.Usage, Available: x.free, Own: p.Usage})
	}
	if drives == nil {
		return
	}
	for _, d := range drives.Drives {
		if d.Type != typeShared || d.Name == "" {
			continue
		}
		p := pools[d.PoolID]
		a := model.StorageArea{DeviceKey: devKey, Source: snap.Collector, Kind: model.AreaShare, Name: d.Name,
			Path: nfsRoot + d.Name, In: p.name, Unsized: d.Usage == nil}
		if d.Usage != nil {
			a.Used, a.Available = *d.Usage, p.free
			if d.Quota > 0 {
				a.Available = min(a.Available, max(d.Quota*1e9-a.Used, 0))
			}
		}
		snap.Storage = append(snap.Storage, a)
	}
}
