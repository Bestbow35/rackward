package unraid

import (
	"encoding/json"
	"fmt"
	"math"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// devKey: an Unraid collector reports one server.
const devKey = "server"

func decode[T any](raw collector.Raw, file string) (*T, []GQLError, error) {
	b, ok := raw[file]
	if !ok {
		return nil, nil, nil
	}
	var r Response[T]
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, nil, fmt.Errorf("unraid %s: %w", file, err)
	}
	return r.Data, r.Errors, nil
}

func parse(name string, raw collector.Raw, host string) (*collector.Snapshot, error) {
	snap := collector.NewSnapshot(name, Kind)
	info, errs, err := decode[Info](raw, FileInfo)
	if err != nil {
		return nil, err
	}
	if info == nil {
		return nil, fmt.Errorf("unraid: %s missing", FileInfo)
	}
	warnErrors(snap, FileInfo, errs)
	i := info.Info
	dev := model.Device{Key: devKey, Kind: model.KindNAS, Name: i.OS.Hostname, Hostname: i.OS.Hostname,
		Vendor: vendor(i.System.Manufacturer), Model: clean(i.System.Model), Serial: clean(i.System.Serial),
		OS: "Unraid", OSVersion: i.OS.Release, Status: model.StatusUp, Source: Kind}
	if v := i.Versions; v != nil && v.Core.Unraid != "" {
		dev.OSVersion = v.Core.Unraid
	}
	if a, err := netip.ParseAddr(host); err == nil {
		dev.MgmtIP = a.String()
	}
	snap.Devices = append(snap.Devices, dev)

	hostIfs, err := parseNetwork(snap, raw)
	if err != nil {
		return nil, err
	}
	if err := parseDocker(snap, raw, hostIfs); err != nil {
		return nil, err
	}
	if err := parseVMs(snap, raw); err != nil {
		return nil, err
	}
	if err := parseHealth(snap, raw); err != nil {
		return nil, err
	}
	// Without the shares, report no storage: the last reading stays whole.
	if _, ok := raw[FileShares]; !ok {
		snap.Storage = nil
	}
	if m, ok := raw[FileMissing]; ok {
		for _, l := range strings.Split(strings.TrimSpace(string(m)), "\n") {
			snap.Warnf("not read: %s", l)
		}
	}
	snap.Sort()
	return snap, nil
}

func warnErrors(snap *collector.Snapshot, file string, errs []GQLError) {
	for _, e := range errs {
		where := strings.Join(e.Path, ".")
		if where == "" {
			where = strings.TrimSuffix(file, ".json")
		}
		snap.Warnf("%s: %s", where, e.Message)
	}
}

// vendor shortens "Micro-Star International Co., Ltd." style names.
func vendor(s string) string {
	s = clean(s)
	for _, suf := range []string{" Co., Ltd.", " Co.,Ltd.", " Co., Ltd", " Inc.", " Inc", ", Inc.", " Corporation", " Corp.", " Ltd."} {
		s = strings.TrimSuffix(s, suf)
	}
	return s
}

// clean drops the DMI placeholders boards ship with.
func clean(s string) string {
	s = strings.TrimSpace(s)
	switch strings.ToLower(s) {
	case "", "default string", "to be filled by o.e.m.", "system product name", "system manufacturer", "not specified", "none", "0123456789":
		return ""
	}
	return s
}

// --- network ---

// skipIface: interfaces that exist on every Unraid box for Docker and VMs.
var skipIface = regexp.MustCompile(`^(lo|docker\d*|virbr\d*|veth.*|vhost.*|vnet\d*|shim-.*|tunl\d*|wg\d*|br-[0-9a-f]+)$`)

// parseNetwork reports the server's NICs and addresses and returns the names
// of its interfaces (a Docker network named after one is on the LAN).
func parseNetwork(snap *collector.Snapshot, raw collector.Raw) (map[string]bool, error) {
	net, errs, err := decode[Network](raw, FileNetwork)
	if err != nil || net == nil {
		return nil, err
	}
	warnErrors(snap, FileNetwork, errs)
	names := map[string]bool{}
	for _, w := range net.Info.NetworkInterfaces {
		if skipIface.MatchString(w.Name) {
			continue
		}
		names[w.Name] = true
		x := model.Interface{DeviceKey: devKey, Name: w.Name, OperUp: strings.EqualFold(w.Operstate, "up"), Source: Kind}
		switch {
		case strings.Contains(w.Name, "."):
			x.Kind = model.IfVLAN
			if _, tag, ok := strings.Cut(w.Name, "."); ok {
				x.NativeVLAN, _ = strconv.Atoi(tag)
			}
		case strings.HasPrefix(w.Name, "bond"):
			x.Kind = model.IfBond // shares its members' MAC: correlation finds it through them
		case strings.HasPrefix(w.Name, "br"):
			x.Kind = model.IfBridge
		case w.Virtual:
			x.Kind = model.IfVirtual
		default:
			x.Kind = model.IfEthernet
			x.MAC = model.MustMAC(w.MACAddress)
			if w.Speed.ok && w.Speed.v > 0 && x.OperUp {
				x.SpeedMbps = int(w.Speed.v)
			}
		}
		snap.Interfaces = append(snap.Interfaces, x)
		if ip, err := netip.ParseAddr(w.IPAddress); err == nil && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() {
			snap.Addresses = append(snap.Addresses, model.Address{DeviceKey: devKey, Interface: w.Name, IP: ip.String(),
				PrefixLen: model.MaskBits(w.Netmask), Source: Kind})
		}
	}
	return names, nil
}

// --- guests ---

func parseDocker(snap *collector.Snapshot, raw collector.Raw, hostIfs map[string]bool) error {
	d, errs, err := decode[Docker](raw, FileDocker)
	if err != nil || d == nil {
		return err
	}
	warnErrors(snap, FileDocker, errs)
	if d.Docker == nil {
		return nil
	}
	for _, c := range d.Docker.Containers {
		name := ""
		if len(c.Names) > 0 {
			name = strings.TrimPrefix(c.Names[0], "/")
		}
		if name == "" {
			continue
		}
		g := model.Device{Key: "ct:" + name, Kind: model.KindOther, Name: name, ParentKey: devKey,
			GuestKind: model.GuestContainer, GuestID: name, Status: containerStatus(c.State), Source: Kind}
		snap.Guests = append(snap.Guests, g)

		// Its own LAN address: a custom network Unraid names after a host
		// interface (br0, eth0, bond0, br0.10: macvlan / ipvlan).
		own := false
		if c.NetworkSettings != nil {
			nets := make([]string, 0, len(c.NetworkSettings.Networks))
			for n := range c.NetworkSettings.Networks {
				nets = append(nets, n)
			}
			slices.Sort(nets)
			for _, n := range nets {
				w := c.NetworkSettings.Networks[n]
				ip, err := netip.ParseAddr(w.IPAddress)
				if !hostIfs[n] || err != nil {
					continue
				}
				own = true
				snap.Interfaces = append(snap.Interfaces, model.Interface{DeviceKey: g.Key, Name: n, Kind: model.IfVirtual,
					MAC: model.MustMAC(w.MacAddress), OperUp: g.Status == model.StatusUp, Bridge: n, Source: Kind})
				snap.Addresses = append(snap.Addresses, model.Address{DeviceKey: g.Key, Interface: n, IP: ip.String(), Source: Kind})
			}
		}
		// Port hints: what it publishes on the host (or listens on with its own address), and its WebUI.
		seen := map[int]bool{}
		inner := map[int]int{} // published port → the container's own, when they differ
		for _, p := range c.Ports {
			if strings.EqualFold(p.Type, "tcp") && p.PublicPort > 0 && p.PublicPort != p.PrivatePort {
				inner[p.PublicPort] = p.PrivatePort
			}
		}
		hint := func(port int, scheme string) {
			if port <= 0 || port > 65535 || seen[port] {
				return
			}
			seen[port] = true
			snap.Services = append(snap.Services, model.Service{DeviceKey: g.Key, Port: port, Inner: inner[port], Protocol: scheme, Source: Kind})
		}
		if u, err := url.Parse(c.WebUIURL); err == nil && (u.Scheme == "http" || u.Scheme == "https") {
			if p, err := strconv.Atoi(u.Port()); err == nil {
				hint(p, u.Scheme)
			} else if u.Port() == "" && u.Host != "" {
				hint(map[string]int{"http": 80, "https": 443}[u.Scheme], u.Scheme)
			}
		}
		for _, p := range c.Ports {
			if !strings.EqualFold(p.Type, "tcp") {
				continue
			}
			if p.PublicPort > 0 {
				hint(p.PublicPort, "")
			} else if own {
				hint(p.PrivatePort, "")
			}
		}
	}
	return nil
}

func containerStatus(s string) model.Status {
	switch strings.ToUpper(s) {
	case "RUNNING":
		return model.StatusUp
	case "PAUSED", "EXITED":
		return model.StatusDown
	}
	return model.StatusUnknown
}

func parseVMs(snap *collector.Snapshot, raw collector.Raw) error {
	v, errs, err := decode[VMs](raw, FileVMs)
	if err != nil || v == nil {
		return err
	}
	warnErrors(snap, FileVMs, errs)
	if v.VMs == nil {
		return nil
	}
	for _, d := range v.VMs.Domains {
		id := d.ID
		if i := strings.LastIndex(id, ":"); i >= 0 {
			id = id[i+1:] // PrefixedID "<server>:<uuid>"
		}
		if id == "" {
			continue
		}
		st := model.StatusDown
		switch strings.ToUpper(d.State) {
		case "RUNNING", "IDLE":
			st = model.StatusUp
		case "NOSTATE", "":
			st = model.StatusUnknown
		}
		snap.Guests = append(snap.Guests, model.Device{Key: "vm:" + id, Kind: model.KindOther, Name: d.Name, ParentKey: devKey,
			GuestKind: model.GuestVM, GuestID: id, Status: st, Source: Kind})
	}
	return nil
}

// --- health ---

// diskStates: an array slot's state → status and reason ("" = fine).
var diskStates = map[string]struct {
	st  model.HealthStatus
	why string
}{
	"DISK_OK":         {model.HealthOK, ""},
	"DISK_NEW":        {model.HealthOK, ""},
	"DISK_DSBL_NEW":   {model.HealthWarning, "new disk in a disabled slot: rebuild it"},
	"DISK_INVALID":    {model.HealthDegraded, "contents invalid (being rebuilt, or parity is invalid)"},
	"DISK_WRONG":      {model.HealthDegraded, "wrong disk in this slot"},
	"DISK_DSBL":       {model.HealthDegraded, "disabled: its contents are emulated from parity"},
	"DISK_NP_DSBL":    {model.HealthDegraded, "missing and disabled: its contents are emulated from parity"},
	"DISK_NP_MISSING": {model.HealthDegraded, "missing"},
}

func kb(n num) float64 { return n.v * 1024 }

const arrayName = "array"

// shareIn is the pool or array whose usage a share reports ("" = neither fits).
func shareIn(used num, caches []wireArrayDisk, arrayUsed num) string {
	fits := func(x num) bool { return used.ok && x.ok && x.v > 0 && math.Abs(used.v-x.v) <= x.v/100 }
	for _, d := range caches {
		if fits(d.FSUsed) {
			return d.Name
		}
	}
	if fits(arrayUsed) {
		return arrayName
	}
	return ""
}

func parseHealth(snap *collector.Snapshot, raw collector.Raw) error {
	arr, errs, err := decode[Array](raw, FileArray)
	if err != nil || arr == nil {
		return err
	}
	warnErrors(snap, FileArray, errs)
	a := arr.Array
	disks, errs, err := decode[Disks](raw, FileDisks)
	if err != nil {
		return err
	}
	warnErrors(snap, FileDisks, errs)
	phys := map[string]int{} // device → index in disks
	if disks != nil {
		for i, d := range disks.Disks {
			phys[strings.TrimPrefix(d.Device, "/dev/")] = i
		}
	}

	// The array as a whole: started or not, how full, its parity history.
	pool := model.Health{DeviceKey: devKey, Kind: model.HealthPool, Name: "array", Source: Kind, Status: model.HealthOK,
		Detail: map[string]any{"state": a.State}}
	if !strings.EqualFold(a.State, "STARTED") {
		pool.Status = model.HealthDegraded
		pool.Reasons = append(pool.Reasons, "array "+arrayState(a.State))
	}
	k := a.Capacity.Kilobytes
	// The array and each cache pool have sizes of their own.
	if k.Used.ok && k.Free.ok && k.Total.v > 0 {
		snap.Storage = append(snap.Storage, model.StorageArea{DeviceKey: devKey, Source: snap.Collector,
			Kind: model.AreaArray, Name: arrayName, Used: int64(kb(k.Used)), Available: int64(kb(k.Free)),
			Own: int64(kb(k.Used))})
	}
	for _, d := range a.Caches {
		if d.Name != "" && d.FSSize.ok && d.FSSize.v > 0 && d.FSUsed.ok {
			snap.Storage = append(snap.Storage, model.StorageArea{DeviceKey: devKey, Source: snap.Collector,
				Kind: model.AreaPool, Name: d.Name, Path: "/mnt/" + d.Name, Used: int64(kb(d.FSUsed)),
				Available: max(int64(kb(d.FSSize)-kb(d.FSUsed)), 0), Own: int64(kb(d.FSUsed))})
		}
	}
	if k.Total.ok && k.Total.v > 0 && k.Used.ok {
		u := k.Used.v / k.Total.v * 100
		pool.UsedPct = &u
		pool.Detail["size"], pool.Detail["allocated"], pool.Detail["free"] = kb(k.Total), kb(k.Used), kb(k.Free)
	}
	if len(a.Parities) == 0 {
		pool.Detail["parity"] = "none"
	}
	if err := parityHealth(snap, raw, &pool); err != nil {
		return err
	}
	if sh, errs, err := decode[Shares](raw, FileShares); err != nil {
		return err
	} else if sh != nil {
		warnErrors(snap, FileShares, errs)
		var list []map[string]any
		for _, s := range sh.Shares {
			m := map[string]any{"name": s.Name, "used": kb(s.Used), "free": kb(s.Free)}
			if s.Cache != nil {
				m["cache"] = *s.Cache
			}
			list = append(list, m)
			// A share has no size of its own: its "used" is that of the array or
			// pool it is on, which also tells where it is (decision 0046).
			snap.Storage = append(snap.Storage, model.StorageArea{DeviceKey: devKey, Source: snap.Collector,
				Kind: model.AreaShare, Name: s.Name, Path: "/mnt/user/" + s.Name, Unsized: true,
				In: shareIn(s.Used, a.Caches, k.Used)})
		}
		pool.Detail["shares"] = list
	}

	used := map[string]bool{}
	if a.Boot != nil && a.Boot.Device != "" {
		used[a.Boot.Device] = true // the USB flash Unraid boots from: not a data disk
	}
	var bad []string
	for _, group := range [][]wireArrayDisk{a.Parities, a.Disks, a.Caches} {
		for _, d := range group {
			if d.Status == "DISK_NP" || d.Name == "" {
				continue // an empty slot
			}
			if d.Device != "" {
				used[d.Device] = true
			}
			h := arrayDisk(d)
			if i, ok := phys[d.Device]; ok && disks != nil {
				addPhys(&h, disks.Disks[i].Vendor, disks.Disks[i].Name, disks.Disks[i].Serial, disks.Disks[i].Interface, disks.Disks[i].Temperature)
			}
			if h.Status == model.HealthDegraded && strings.ToUpper(d.Type) != "CACHE" {
				bad = append(bad, d.Name+" "+h.Reasons[0])
			}
			snap.Health = append(snap.Health, h)
			// A cache pool's first member carries the pool's file system.
			if strings.EqualFold(d.Type, "CACHE") && d.FSSize.ok && d.FSSize.v > 0 {
				snap.Health = append(snap.Health, cachePool(d))
			}
		}
	}
	if len(bad) > 0 {
		pool.Status = pool.Status.Worse(model.HealthDegraded)
		pool.Reasons = append(pool.Reasons, bad...)
	}
	snap.Health = append(snap.Health, pool)

	// Disks outside the array and its pools (unassigned devices).
	if disks != nil {
		for _, d := range disks.Disks {
			dev := strings.TrimPrefix(d.Device, "/dev/")
			if used[dev] || dev == "" || strings.EqualFold(d.Interface, "USB") {
				continue
			}
			h := model.Health{DeviceKey: devKey, Kind: model.HealthDisk, Name: dev, Source: Kind, Status: model.HealthUnknown,
				Detail: map[string]any{"device": dev, "slot": "unassigned"}}
			if strings.EqualFold(d.SmartStatus, "OK") {
				h.Status = model.HealthOK
			}
			if d.Size.ok {
				h.Detail["size"] = d.Size.v
			}
			addPhys(&h, d.Vendor, d.Name, d.Serial, d.Interface, d.Temperature)
			snap.Health = append(snap.Health, h)
		}
	}
	snap.HealthRead = append(snap.HealthRead, devKey)
	return nil
}

func arrayDisk(d wireArrayDisk) model.Health {
	h := model.Health{DeviceKey: devKey, Kind: model.HealthDisk, Name: d.Name, Source: Kind, Status: model.HealthUnknown,
		Detail: map[string]any{"device": d.Device, "slot": strings.ToLower(d.Type), "state": d.Status}}
	if s, ok := diskStates[d.Status]; ok {
		h.Status = s.st
		if s.why != "" {
			h.Reasons = append(h.Reasons, s.why)
		}
	} else if d.Status != "" {
		h.Status, h.Reasons = model.HealthWarning, []string{"state " + d.Status}
	}
	if d.NumErrors.ok && d.NumErrors.v > 0 {
		h.Status = h.Status.Worse(model.HealthWarning)
		h.Reasons = append(h.Reasons, fmt.Sprintf("%.0f read/write errors since the array started", d.NumErrors.v))
		h.Detail["errors"] = d.NumErrors.v
	}
	if d.Temp.ok {
		t := d.Temp.v
		h.TempC = &t
	} else if d.Spinning != nil && !*d.Spinning {
		h.Detail["spun_down"] = true
	}
	if d.Size.ok {
		h.Detail["size"] = kb(d.Size)
	}
	if d.FSType != "" {
		h.Detail["fs"] = d.FSType
	}
	if d.FSSize.ok && d.FSSize.v > 0 && d.FSUsed.ok && !strings.EqualFold(d.Type, "CACHE") {
		h.Detail["used_pct"] = d.FSUsed.v / d.FSSize.v * 100 // shown; the array's total is what's graded
	}
	return h
}

func cachePool(d wireArrayDisk) model.Health {
	h := model.Health{DeviceKey: devKey, Kind: model.HealthPool, Name: d.Name, Source: Kind, Status: model.HealthOK,
		Detail: map[string]any{"size": kb(d.FSSize), "allocated": kb(d.FSUsed), "fs": d.FSType}}
	if d.FSUsed.ok {
		u := d.FSUsed.v / d.FSSize.v * 100
		h.UsedPct = &u
		h.Detail["free"] = kb(d.FSSize) - kb(d.FSUsed)
	}
	if s, ok := diskStates[d.Status]; ok && s.st != model.HealthOK {
		h.Status, h.Reasons = s.st, []string{d.Name + " " + s.why}
	}
	return h
}

func addPhys(h *model.Health, vendor, model_, serial, iface string, temp num) {
	vendor, model_ = strings.TrimSpace(vendor), strings.TrimSpace(model_)
	if vendor != "" && strings.HasPrefix(strings.ToLower(model_), strings.ToLower(vendor)) {
		vendor = "" // "Samsung" + "Samsung SSD 980"
	}
	if m := strings.TrimSpace(vendor + " " + model_); m != "" {
		h.Detail["model"] = m
	}
	if serial != "" {
		h.Detail["serial"] = serial
	}
	if iface != "" {
		h.Detail["type"] = iface
	}
	if h.TempC == nil && temp.ok {
		t := temp.v
		h.TempC = &t
	}
}

func parityHealth(snap *collector.Snapshot, raw collector.Raw, pool *model.Health) error {
	p, errs, err := decode[Parity](raw, FileParity)
	if err != nil || p == nil || len(p.ParityHistory) == 0 {
		return err
	}
	warnErrors(snap, FileParity, errs)
	// Newest first; take the newest by date in case the order differs.
	last := p.ParityHistory[0]
	lastT := parseTime(last.Date)
	for _, x := range p.ParityHistory[1:] {
		if t := parseTime(x.Date); t.After(lastT) {
			last, lastT = x, t
		}
	}
	d := map[string]any{"status": last.Status}
	if !lastT.IsZero() {
		d["date"] = lastT
	}
	if last.Duration.ok {
		d["duration_s"] = last.Duration.v
	}
	if last.Errors.ok {
		d["errors"] = last.Errors.v
	}
	pool.Detail["parity_check"] = d
	switch strings.ToUpper(last.Status) {
	case "RUNNING":
		pool.Detail["checking"] = true
	case "FAILED":
		pool.Status = pool.Status.Worse(model.HealthWarning)
		pool.Reasons = append(pool.Reasons, "last parity check failed")
	}
	if last.Errors.ok && last.Errors.v > 0 && strings.ToUpper(last.Status) != "RUNNING" {
		pool.Status = pool.Status.Worse(model.HealthWarning)
		pool.Reasons = append(pool.Reasons, fmt.Sprintf("last parity check found %.0f errors", last.Errors.v))
	}
	return nil
}

func parseTime(s string) time.Time {
	for _, f := range []string{time.RFC3339Nano, "2006-01-02 15:04:05", "2006 Jan 2 15:04:05"} {
		if t, err := time.Parse(f, s); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

// arrayState words Unraid's array states for people.
func arrayState(s string) string {
	switch strings.ToUpper(s) {
	case "STOPPED":
		return "stopped"
	case "NEW_ARRAY":
		return "not started: new array"
	case "RECON_DISK":
		return "not started: a disk is waiting to be rebuilt"
	case "DISABLE_DISK":
		return "not started: a disk will be disabled"
	case "SWAP_DSBL":
		return "not started: swapping a disabled disk"
	case "INVALID_EXPANSION":
		return "not started: invalid expansion"
	case "PARITY_NOT_BIGGEST":
		return "not started: the parity disk isn't the biggest"
	case "TOO_MANY_MISSING_DISKS":
		return "not started: too many missing disks"
	case "NEW_DISK_TOO_SMALL":
		return "not started: the new disk is too small"
	case "NO_DATA_DISKS":
		return "not started: no data disks"
	case "":
		return "state unknown"
	}
	return "not started (" + strings.ToLower(s) + ")"
}
