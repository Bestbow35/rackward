package widgets

import (
	"bufio"
	"context"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// sysStats reads Rackward's own host for the resources info widget (M36):
// a var the tests answer.
var sysStats = func(ctx context.Context, disks []string, iface string) (map[string]any, error) {
	return readSys(ctx, sysRoot{dir: "/", statfs: statfsPath}, disks, iface, 500*time.Millisecond)
}

// sysRoot is where /proc and /sys are read from (a temporary tree in tests).
type sysRoot struct {
	dir    string
	statfs func(path string) (total, free, avail uint64, err error)
}

func (r sysRoot) read(p string) (string, error) {
	b, err := os.ReadFile(filepath.Join(r.dir, p)) //nolint:gosec // fixed /proc and /sys paths
	return string(b), err
}

// cpuTimes is /proc/stat's first line: busy and total jiffies.
func (r sysRoot) cpuTimes() (busy, total float64, err error) {
	s, err := r.read("proc/stat")
	if err != nil {
		return 0, 0, err
	}
	line, _, _ := strings.Cut(s, "\n")
	f := strings.Fields(line)
	if len(f) < 5 || f[0] != "cpu" {
		return 0, 0, errors.New("/proc/stat: no cpu line")
	}
	var idle float64
	for i, v := range f[1:] {
		n, _ := strconv.ParseFloat(v, 64)
		if i >= 8 { // guest time is already counted in user
			break
		}
		total += n
		if i == 3 || i == 4 { // idle, iowait
			idle += n
		}
	}
	return total - idle, total, nil
}

// netBytes is an interface's received and sent bytes (/proc/net/dev).
func (r sysRoot) netBytes(iface string) (rx, tx float64, ok bool) {
	s, err := r.read("proc/net/dev")
	if err != nil {
		return 0, 0, false
	}
	for _, line := range strings.Split(s, "\n") {
		name, rest, found := strings.Cut(line, ":")
		if !found || strings.TrimSpace(name) != iface {
			continue
		}
		f := strings.Fields(rest)
		if len(f) < 9 {
			return 0, 0, false
		}
		rx, _ = strconv.ParseFloat(f[0], 64)
		tx, _ = strconv.ParseFloat(f[8], 64)
		return rx, tx, true
	}
	return 0, 0, false
}

// defaultIface is the interface of the default IPv4 route (/proc/net/route).
func (r sysRoot) defaultIface() string {
	s, err := r.read("proc/net/route")
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(s, "\n")[1:] {
		f := strings.Fields(line)
		if len(f) > 2 && f[1] == "00000000" {
			return f[0]
		}
	}
	return ""
}

// temp is the CPU's temperature in °C: a hwmon sensor labelled like a CPU
// package or core, else a thermal zone of a CPU type, else the hottest zone.
func (r sysRoot) temp() (float64, bool) {
	milli := func(p string) (float64, bool) {
		s, err := r.read(p)
		if err != nil {
			return 0, false
		}
		v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
		if err != nil || v <= 0 {
			return 0, false
		}
		return v / 1000, true
	}
	var best float64
	found := false
	inputs, _ := filepath.Glob(filepath.Join(r.dir, "sys/class/hwmon/hwmon*/temp*_input"))
	sort.Strings(inputs)
	for _, in := range inputs {
		rel, _ := filepath.Rel(r.dir, in)
		label, _ := r.read(strings.TrimSuffix(rel, "_input") + "_label")
		label = strings.ToLower(strings.TrimSpace(label))
		for _, p := range []string{"package id", "tctl", "tdie", "cpu", "core", "soc"} {
			if strings.HasPrefix(label, p) {
				if v, ok := milli(rel); ok && v > best {
					best, found = v, true
				}
				break
			}
		}
	}
	if found {
		return best, true
	}
	zones, _ := filepath.Glob(filepath.Join(r.dir, "sys/class/thermal/thermal_zone*"))
	sort.Strings(zones)
	var hottest float64
	anyZone := false
	for _, z := range zones {
		rel, _ := filepath.Rel(r.dir, z)
		v, ok := milli(filepath.Join(rel, "temp"))
		if !ok {
			continue
		}
		typ, _ := r.read(filepath.Join(rel, "type"))
		typ = strings.ToLower(typ)
		if strings.Contains(typ, "cpu") || strings.Contains(typ, "x86_pkg") || strings.Contains(typ, "soc") {
			if v > best {
				best, found = v, true
			}
		}
		if v > hottest {
			hottest, anyZone = v, true
		}
	}
	if found {
		return best, true
	}
	return hottest, anyZone
}

// readSys reads the host once: two samples sample apart for the CPU and
// network rates. Parts that can't be read are left out.
func readSys(ctx context.Context, r sysRoot, disks []string, iface string, sample time.Duration) (map[string]any, error) {
	out := map[string]any{}
	if iface == "" {
		iface = r.defaultIface()
	}
	b1, t1, cpuErr := r.cpuTimes()
	rx1, tx1, netOK := r.netBytes(iface)
	start := time.Now()
	t := time.NewTimer(sample)
	select {
	case <-ctx.Done():
		t.Stop()
		return nil, ctx.Err()
	case <-t.C:
	}
	elapsed := time.Since(start).Seconds()
	if cpuErr == nil {
		if b2, t2, err := r.cpuTimes(); err == nil && t2 > t1 {
			out["cpu"] = (b2 - b1) / (t2 - t1) * 100
		}
	}
	if netOK && elapsed > 0 {
		if rx2, tx2, ok := r.netBytes(iface); ok {
			out["net"] = map[string]any{"iface": iface, "rx": max(rx2-rx1, 0) / elapsed, "tx": max(tx2-tx1, 0) / elapsed}
		}
	}
	if s, err := r.read("proc/meminfo"); err == nil {
		kb := map[string]float64{}
		sc := bufio.NewScanner(strings.NewReader(s))
		for sc.Scan() {
			k, v, ok := strings.Cut(sc.Text(), ":")
			if !ok {
				continue
			}
			f := strings.Fields(v)
			if len(f) > 0 {
				kb[k], _ = strconv.ParseFloat(f[0], 64)
			}
		}
		if total := kb["MemTotal"]; total > 0 {
			avail, ok := kb["MemAvailable"]
			if !ok {
				avail = kb["MemFree"] + kb["Buffers"] + kb["Cached"]
			}
			out["mem_total"], out["mem_avail"], out["mem_used"] = total*1024, avail*1024, (total-avail)*1024
		}
	}
	if s, err := r.read("proc/uptime"); err == nil {
		if f := strings.Fields(s); len(f) > 0 {
			if v, err := strconv.ParseFloat(f[0], 64); err == nil {
				out["uptime"] = v
			}
		}
	}
	if s, err := r.read("proc/loadavg"); err == nil {
		if f := strings.Fields(s); len(f) > 0 {
			if v, err := strconv.ParseFloat(f[0], 64); err == nil {
				out["load1"] = v
			}
		}
	}
	if v, ok := r.temp(); ok {
		out["temp"] = v
	}
	var ds []any
	for _, p := range disks {
		m := map[string]any{"path": p}
		if r.statfs == nil {
			m["error"] = "disks can't be read on this system"
		} else if total, free, avail, err := r.statfs(p); err != nil {
			m["error"] = p + ": not found"
		} else {
			m["total"], m["used"], m["free"] = float64(total), float64(total-free), float64(avail)
		}
		ds = append(ds, m)
	}
	out["disks"] = ds
	if len(out) == 1 && cpuErr != nil {
		return nil, errors.New("this host's /proc can't be read: " + cpuErr.Error())
	}
	return out, nil
}
