package storwize

import (
	"errors"
	"fmt"
	"math"
	"net/netip"
	"regexp"
	"strconv"
	"strings"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

const devKey = "system"

// table reads a list: a line of names, then a line for each thing. A line with
// another number of values isn't guessed at.
func table(b []byte) []map[string]string {
	lines := strings.Split(strings.ReplaceAll(string(b), "\r", ""), "\n")
	head := strings.Split(lines[0], ",")
	var out []map[string]string
	for _, l := range lines[1:] {
		f := strings.Split(l, ",")
		if len(f) != len(head) || len(f) < 2 {
			continue
		}
		m := map[string]string{}
		for i, h := range head {
			m[h] = strings.TrimSpace(f[i])
		}
		out = append(out, m)
	}
	return out
}

// detail reads one thing: a name and its value on each line.
func detail(b []byte) map[string]string {
	m := map[string]string{}
	for l := range strings.Lines(string(b)) {
		if k, v, ok := strings.Cut(strings.TrimSpace(l), ","); ok && m[k] == "" {
			m[k] = strings.TrimSpace(v)
		}
	}
	return m
}

var reSize = regexp.MustCompile(`^(\d+(?:\.\d+)?)\s*([KMGTP]?)B?$`)

// size reads bytes, or "68.4GB" from firmware that rounds anyway.
func size(s string) int64 {
	m := reSize.FindStringSubmatch(s)
	if m == nil {
		return 0
	}
	n, err := strconv.ParseFloat(m[1], 64)
	n *= math.Pow(1024, float64(strings.Index("KMGTP", m[2])+1)*float64(min(len(m[2]), 1)))
	if err != nil || n > 1<<60 {
		return 0
	}
	return int64(n)
}

func or(s ...string) string {
	for _, x := range s {
		if x != "" {
			return x
		}
	}
	return ""
}

func parse(name string, raw collector.Raw, host string) (*collector.Snapshot, error) {
	sys := detail(raw[File("lssystem")])
	if sys["id"] == "" && sys["name"] == "" {
		return nil, errors.New("storwize: the answer to lssystem isn't a Storwize's")
	}
	snap := collector.NewSnapshot(name, Kind)
	dev := model.Device{Key: devKey, Kind: model.KindNAS, Name: sys["name"], Vendor: "IBM", Model: strings.TrimPrefix(sys["product_name"], "IBM "),
		OS: "Spectrum Virtualize", Status: model.StatusUp, Source: Kind}
	dev.OSVersion, _, _ = strings.Cut(sys["code_level"], " ")
	if dev.OSVersion == "" {
		dev.OS = ""
	}
	if dev.Name == "" {
		dev.Name = or(dev.Model, "Storwize")
	}
	if a, err := netip.ParseAddr(host); err == nil {
		dev.MgmtIP = a.String()
	}
	seen := map[string]bool{}
	for _, p := range table(raw[File("lsportip")]) {
		id := strings.TrimSpace(p["node_name"] + " port " + p["id"])
		if !strings.EqualFold(or(p["failover"], "no"), "no") || seen[id] {
			continue // each port is listed once more for the time its partner takes over
		}
		seen[id] = true
		x := model.Interface{DeviceKey: devKey, Name: id, Kind: model.IfEthernet, MAC: model.MustMAC(p["MAC"]), Source: Kind,
			OperUp: strings.EqualFold(p["link_state"], "active") || strings.EqualFold(p["state"], "online")}
		if m := reSpeed.FindStringSubmatch(p["speed"]); m != nil {
			n, _ := strconv.Atoi(m[1])
			if m[2] == "G" {
				n *= 1000
			}
			x.SpeedMbps = n
			x.OperUp = x.OperUp || n > 0
		}
		snap.Interfaces = append(snap.Interfaces, x)
		if x.MAC != "" {
			dev.MACs = append(dev.MACs, x.MAC)
		}
		if ip, err := netip.ParseAddr(p["IP_address"]); err == nil && !ip.IsUnspecified() {
			snap.Addresses = append(snap.Addresses, model.Address{DeviceKey: devKey, Interface: id, IP: ip.String(), Source: Kind})
		}
	}

	parts := 0
	for _, c := range withHealth {
		if _, ok := raw[File(c.name)]; ok {
			parts++
		}
	}
	if parts > 0 {
		health(snap, raw, &dev)
		snap.HealthRead = append(snap.HealthRead, devKey)
		if parts < len(withHealth) {
			snap.HealthPartly = append(snap.HealthPartly, devKey)
		}
	}
	snap.Devices = append(snap.Devices, dev)
	if m, ok := raw[FileMissing]; ok {
		for _, l := range strings.Split(strings.TrimSpace(string(m)), "\n") {
			snap.Warnf("not read: %s", l)
		}
	}
	snap.Sort()
	return snap, nil
}

var reSpeed = regexp.MustCompile(`^(\d{1,6})\s*([GM])b`)

// state grades online / degraded / offline.
func state(s string) (model.HealthStatus, string) {
	switch strings.ToLower(s) {
	case "online":
		return model.HealthOK, ""
	case "":
		return model.HealthUnknown, ""
	case "degraded":
		return model.HealthWarning, "degraded"
	}
	return model.HealthDegraded, strings.ToLower(s)
}

func health(snap *collector.Snapshot, raw collector.Raw, dev *model.Device) {
	item := func(k model.HealthKind, name, status string, d map[string]any) model.Health {
		st, why := state(status)
		for key, v := range d {
			if v == "" || v == int64(0) {
				delete(d, key)
			}
		}
		h := model.Health{DeviceKey: devKey, Kind: k, Name: name, Status: st, Detail: d, Source: Kind}
		if why != "" {
			h.Reasons = []string{why}
		}
		return h
	}
	worse := func(h *model.Health, s model.HealthStatus, why string) {
		h.Status = h.Status.Worse(s)
		h.Reasons = append(h.Reasons, why)
	}
	add := func(h model.Health) { snap.Health = append(snap.Health, h) }
	rows := func(cmd string) []map[string]string { return table(raw[File(cmd)]) }

	for _, e := range rows("lsenclosure") {
		if dev.Model == "" && e["type"] == "control" {
			dev.Model = "Storwize " + e["product_MTM"]
		}
		add(item(model.HealthSensor, "Enclosure "+e["id"], e["status"], map[string]any{"type": "part", "model": e["product_MTM"]}))
	}
	for _, c := range rows("lsenclosurecanister") {
		add(item(model.HealthSensor, "Canister "+c["canister_id"]+", enclosure "+c["enclosure_id"], c["status"], map[string]any{"type": "part", "model": c["node_name"]}))
	}
	for _, p := range rows("lsenclosurepsu") {
		add(item(model.HealthPSU, "Power supply "+p["PSU_id"]+", enclosure "+p["enclosure_id"], p["status"], map[string]any{}))
	}
	for _, b := range rows("lsenclosurebattery") {
		h := item(model.HealthSensor, "Battery "+b["battery_id"]+", enclosure "+b["enclosure_id"], b["status"], map[string]any{"type": "part"})
		if b["end_of_life_warning"] == "yes" {
			worse(&h, model.HealthWarning, "near the end of its life")
		}
		if b["recondition_needed"] == "yes" {
			worse(&h, model.HealthWarning, "needs reconditioning")
		}
		if n := b["percent_charged"]; n != "" {
			h.Detail["charge"] = n + "%"
		}
		add(h)
	}
	watts := 0.0
	power := model.PowerInfo{DeviceKey: devKey, Kind: model.PowerServer, Name: "enclosures", Via: "Storwize"}
	for _, s := range rows("lsenclosurestats") {
		n, err := strconv.ParseFloat(s["stat_current"], 64)
		if err != nil || n < 0 || n > 1e5 {
			continue
		}
		switch s["stat_name"] {
		case "power_w":
			watts += n
			power.Watts = &watts
		case "temp_c":
			h := model.Health{DeviceKey: devKey, Kind: model.HealthSensor, Name: "Air, enclosure " + s["enclosure_id"], Status: model.HealthOK, TempC: &n, Source: Kind,
				Detail: map[string]any{"type": "temperature", "inlet": true}}
			add(h)
			if power.TempC == nil {
				power.TempC = &n
			}
		}
	}
	if power.Watts != nil {
		snap.Power = append(snap.Power, power)
	}
	for _, d := range rows("lsdrive") {
		name := "drive" + d["id"]
		if d["enclosure_id"] != "" && d["slot_id"] != "" {
			name = d["enclosure_id"] + "." + d["slot_id"]
		}
		h := item(model.HealthDisk, name, d["status"], map[string]any{"size": size(d["capacity"]), "type": strings.ReplaceAll(d["tech_type"], "_", " "),
			"ssd": strings.Contains(d["tech_type"], "ssd"), "pool": d["mdisk_name"], "slot": name, "state": d["use"]})
		if d["use"] == "failed" {
			worse(&h, model.HealthDegraded, "failed: no longer used")
		}
		add(h)
	}
	for _, a := range rows("lsarray") {
		h := item(model.HealthPool, a["mdisk_name"], a["status"], map[string]any{"raid": a["raid_level"], "layout": a["raid_level"], "state": a["raid_status"], "size": size(a["capacity"])})
		switch a["raid_status"] {
		case "degraded", "offline":
			worse(&h, model.HealthDegraded, "RAID "+a["raid_status"]+": drives are missing")
		case "syncing":
			worse(&h, model.HealthWarning, "RAID is rebuilding its redundancy")
		}
		add(h)
	}
	for _, p := range rows("lsmdiskgrp") {
		total, free := size(p["capacity"]), size(p["free_capacity"])
		used := max(total-free, 0)
		h := item(model.HealthStorage, p["name"], p["status"], map[string]any{"size": total, "type": "storage pool"})
		h.Detail["used"] = used
		// A pool given out completely is normal. Only when its volumes were
		// promised more than there is can it run full on them.
		if total > 0 && size(p["virtual_capacity"]) > total {
			pct := float64(used) / float64(total) * 100
			h.UsedPct = &pct
			h.Detail["promised"] = fmt.Sprintf("%.0f%%", float64(size(p["virtual_capacity"]))/float64(total)*100)
		}
		add(h)
		snap.Storage = append(snap.Storage, model.StorageArea{DeviceKey: devKey, Source: snap.Collector, Kind: model.AreaPool, Name: p["name"], Used: used, Available: free})
	}
	for _, v := range rows("lsvdisk") {
		snap.Storage = append(snap.Storage, model.StorageArea{DeviceKey: devKey, Source: snap.Collector, Kind: model.AreaVolume, Name: v["name"], In: v["mdisk_grp_name"], Unsized: true})
		if st, _ := state(v["status"]); st == model.HealthWarning || st == model.HealthDegraded {
			add(item(model.HealthSensor, "Volume "+v["name"], v["status"], map[string]any{"type": "part"}))
		}
	}
}
