package widgets

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"testing"
)

// TestReadSys reads a synthetic /proc and /sys tree (the resources info widget, M36).
func TestReadSys(t *testing.T) {
	dir := t.TempDir()
	write := func(p, s string) {
		t.Helper()
		full := filepath.Join(dir, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("proc/stat", "cpu  100 0 100 700 100 0 0 0 0 0\ncpu0 1 2 3 4\n")
	write("proc/meminfo", "MemTotal:       8000000 kB\nMemFree:         1000000 kB\nMemAvailable:    6000000 kB\n")
	write("proc/uptime", "273600.55 1000.00\n")
	write("proc/loadavg", "0.42 0.30 0.20 1/100 1234\n")
	write("proc/net/route", "Iface\tDestination\tGateway\nlo\t0000007F\t00000000\neth0\t00000000\t0100000A\n")
	write("proc/net/dev", "Inter-|   Receive\n face |bytes packets\n  eth0: 1000 10 0 0 0 0 0 0 2000 20 0 0 0 0 0 0\n")
	write("sys/class/hwmon/hwmon0/temp1_input", "61000\n")
	write("sys/class/hwmon/hwmon0/temp1_label", "Package id 0\n")
	write("sys/class/hwmon/hwmon1/temp1_input", "90000\n")
	write("sys/class/hwmon/hwmon1/temp1_label", "nvme\n")
	r := sysRoot{dir: dir, statfs: func(p string) (uint64, uint64, uint64, error) {
		if p != "/" {
			return 0, 0, 0, errors.New("no such file")
		}
		return 1000, 600, 500, nil
	}}
	m, err := readSys(context.Background(), r, []string{"/", "/nope"}, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if m["mem_used"] != float64(2000000*1024) || m["uptime"] != 273600.55 || m["load1"] != 0.42 {
		t.Errorf("memory, uptime, load = %v %v %v", m["mem_used"], m["uptime"], m["load1"])
	}
	if m["temp"] != 61.0 {
		t.Errorf("temp = %v (the package sensor, not the disk)", m["temp"])
	}
	if net, _ := m["net"].(map[string]any); net == nil || net["iface"] != "eth0" {
		t.Errorf("net = %v", m["net"])
	}
	ds, _ := m["disks"].([]any)
	if len(ds) != 2 || ds[0].(map[string]any)["used"] != 400.0 || ds[1].(map[string]any)["error"] == nil {
		t.Errorf("disks = %v", ds)
	}
	if _, ok := m["cpu"]; ok {
		t.Errorf("cpu = %v from two equal samples", m["cpu"])
	}

	// A zone of a CPU type when no hwmon sensor is labelled like a CPU.
	_ = os.RemoveAll(filepath.Join(dir, "sys/class/hwmon"))
	write("sys/class/thermal/thermal_zone0/type", "acpitz\n")
	write("sys/class/thermal/thermal_zone0/temp", "70000\n")
	write("sys/class/thermal/thermal_zone1/type", "x86_pkg_temp\n")
	write("sys/class/thermal/thermal_zone1/temp", "55000\n")
	if v, ok := r.temp(); !ok || math.Abs(v-55) > 0.001 {
		t.Errorf("temp = %v %v", v, ok)
	}

	// Nothing readable is an error, not a widget of empty values.
	if _, err := readSys(context.Background(), sysRoot{dir: t.TempDir()}, nil, "", 0); err == nil {
		t.Error("an empty /proc read without an error")
	}
	// The read stops with its context.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := readSys(ctx, r, nil, "", 1e9); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v", err)
	}
}
