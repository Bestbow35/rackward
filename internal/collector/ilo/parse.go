package ilo

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// devKey: an iLO is in one server.
const devKey = "system"

// problems lists what the iLO said no to, each once.
func problems(root *tag) []string {
	var out []string
	for _, r := range root.all("RESPONSE") {
		n, err := strconv.ParseInt(strings.TrimPrefix(strings.ToLower(r.attr["STATUS"]), "0x"), 16, 64)
		if msg := r.attr["MESSAGE"]; err == nil && n != 0 && msg != "" && !slices.Contains(out, msg) {
			out = append(out, msg)
		}
	}
	return out
}

// refusal is the error of an answer that holds nothing: a wrong password, the
// XML interface turned off.
func refusal(root *tag) error {
	if root.first("GET_HOST_POWER").name != "" || root.first("GET_HOST_DATA").name != "" || root.first("SERVER_NAME").name != "" {
		return nil
	}
	p := problems(root)
	if len(p) == 0 {
		return errors.New("ilo: the answer isn't an iLO's: is this the iLO's own address?")
	}
	if l := strings.ToLower(strings.Join(p, " ")); strings.Contains(l, "login") || strings.Contains(l, "credential") {
		return fmt.Errorf("ilo: the account was refused (%s): check the login name (not the user name) and password", p[0])
	}
	return fmt.Errorf("ilo: %s", strings.Join(p, "; "))
}

type host struct {
	model, serial string
	macs          []string
}

// hostData reads the SMBIOS records: the server's model and serial, and its
// network cards without the iLO's own.
func hostData(root *tag) host {
	var h host
	for _, r := range root.first("GET_HOST_DATA").all("SMBIOS_RECORD") {
		port := ""
		for _, f := range r.kids {
			v := f.attr["VALUE"]
			switch strings.ToLower(f.attr["NAME"]) {
			case "product name":
				if h.model == "" && r.attr["TYPE"] == "1" {
					h.model = v
				}
			case "serial number":
				if h.serial == "" && r.attr["TYPE"] == "1" {
					h.serial = v
				}
			case "port":
				port = v
			case "mac":
				if mac, ok := model.NormalizeMAC(v); ok && model.UsableMAC(mac) && !strings.EqualFold(port, "ilo") && !slices.Contains(h.macs, mac) {
					h.macs = append(h.macs, mac)
				}
			}
		}
	}
	return h
}

// Parse turns the answers into one server. Pure.
func Parse(name string, raw collector.Raw) (*collector.Snapshot, error) {
	b, ok := raw[FileServer]
	if !ok {
		return nil, errors.New("ilo: " + FileServer + " missing")
	}
	root := parseTags(b)
	if err := refusal(root); err != nil {
		return nil, err
	}
	snap := collector.NewSnapshot(name, Kind)
	h := hostData(root)
	dev := model.Device{Key: devKey, Kind: model.KindServer, Name: root.first("SERVER_NAME").attr["VALUE"], Vendor: "HPE", Model: h.model,
		MACs: h.macs, Status: model.StatusUnknown, Source: Kind}
	switch strings.ToUpper(root.first("GET_HOST_POWER").attr["HOST_POWER"]) {
	case "ON":
		dev.Status = model.StatusUp
	case "OFF":
		dev.Status = model.StatusDown
	}
	if h.serial != "" {
		snap.SerialHints = map[string]string{devKey: h.serial}
	}
	power := model.PowerInfo{DeviceKey: devKey, Kind: model.PowerServer, Name: "server", Via: "iLO"}
	if w, ok := number(root.first("PRESENT_POWER_READING").attr["VALUE"]); ok {
		power.Watts = &w
	}
	for _, p := range problems(root) {
		snap.Warnf("not read: %s", p)
	}

	if hb, ok := raw[FileHealth]; ok {
		hr := parseTags(hb)
		for _, p := range problems(hr) {
			snap.Warnf("health not read: %s", p)
		}
		if data := hr.first("GET_EMBEDDED_HEALTH_DATA"); data.name == "" {
			if len(problems(hr)) == 0 {
				snap.Warnf("health not read: the iLO sent none")
			}
		} else {
			if len(dev.MACs) == 0 {
				dev.MACs = nics(data)
			}
			health(snap, data, &power)
			snap.HealthRead = append(snap.HealthRead, devKey)
			if len(problems(hr)) > 0 {
				snap.HealthPartly = append(snap.HealthPartly, devKey)
			}
		}
	}
	sort.Strings(dev.MACs)
	snap.Devices = append(snap.Devices, dev)
	if power.Watts != nil {
		snap.Power = append(snap.Power, power)
	}
	snap.Sort()
	return snap, nil
}

func nics(data *tag) []string {
	var out []string
	for _, n := range data.all("NIC") {
		if strings.Contains(strings.ToLower(n.val("NETWORK_PORT")), "ilo") {
			continue
		}
		if mac, ok := model.NormalizeMAC(n.val("MAC_ADDRESS")); ok && model.UsableMAC(mac) && !slices.Contains(out, mac) {
			out = append(out, mac)
		}
	}
	return out
}

// number reads "117 Watts" and "68".
func number(s string) (float64, bool) {
	f, _, _ := strings.Cut(strings.TrimSpace(s), " ")
	n, err := strconv.ParseFloat(f, 64)
	return n, err == nil
}

// size reads "68 GB" in bytes.
func size(s string) int64 {
	n, ok := number(s)
	if !ok || n <= 0 || n > 1e9 {
		return 0
	}
	_, unit, _ := strings.Cut(strings.TrimSpace(s), " ")
	return int64(n * map[string]float64{"MB": 1e6, "GB": 1e9, "TB": 1e12}[strings.ToUpper(strings.TrimSpace(unit))])
}

// grade reads the iLO's word for a part. present is false for an empty place.
func grade(word string) (s model.HealthStatus, present bool) {
	l := strings.ToLower(strings.TrimSpace(word))
	has := func(parts ...string) bool {
		return slices.ContainsFunc(parts, func(p string) bool { return strings.Contains(l, p) })
	}
	switch {
	case l == "" || l == "n/a" || has("not installed", "not present", "absent"):
		return model.HealthUnknown, false
	case l == "unknown" || l == "other":
		return model.HealthUnknown, true
	case l == "ok" || l == "optimal" || strings.HasPrefix(l, "good"):
		return model.HealthOK, true
	case has("fail", "critical", "fault", "error", "degraded", "recoverable", "interim recovery", "offline"):
		return model.HealthDegraded, true
	}
	return model.HealthWarning, true // input voltage lost, rebuilding, or a word nobody has seen
}

func health(snap *collector.Snapshot, data *tag, power *model.PowerInfo) {
	names := map[string]bool{}
	seen := map[string]bool{} // which of the summary's parts gave items of their own
	add := func(part string, k model.HealthKind, name, word string, detail map[string]any) *model.Health {
		st, present := grade(word)
		if !present {
			return nil
		}
		seen[part] = true
		for base, i := name, 2; names[string(k)+name]; i++ {
			name = fmt.Sprintf("%s %d", base, i)
		}
		names[string(k)+name] = true
		for key, v := range detail {
			if v == "" || v == int64(0) {
				delete(detail, key)
			}
		}
		h := model.Health{DeviceKey: devKey, Kind: k, Name: name, Status: st, Detail: detail, Source: Kind}
		if st == model.HealthWarning || st == model.HealthDegraded {
			h.Reasons = []string{"the iLO says " + strings.ToLower(word)}
		}
		snap.Health = append(snap.Health, h)
		return &snap.Health[len(snap.Health)-1]
	}

	for i, f := range data.first("FANS").all("FAN") {
		d := map[string]any{"type": "fan"}
		if sp := first(f, "SPEED"); sp != nil {
			if n, ok := number(sp.attr["VALUE"]); ok {
				d["reading"], d["unit"] = n, "%"
			}
		}
		add("FANS", model.HealthSensor, or(f.val("LABEL"), fmt.Sprintf("Fan %d", i+1)), f.val("STATUS"), d)
	}
	for i, t := range data.first("TEMPERATURE").all("TEMP") {
		r, ok := number(t.val("CURRENTREADING"))
		if !ok {
			continue
		}
		name := or(t.val("LABEL"), fmt.Sprintf("temperature %d", i+1))
		h := add("TEMPERATURE", model.HealthSensor, name, or(t.val("STATUS"), "unknown"), map[string]any{"type": "temperature"})
		if h == nil {
			continue
		}
		h.TempC = &r
		crit, isCrit := number(t.val("CRITICAL"))
		warn, isWarn := number(t.val("CAUTION"))
		if isCrit && crit > 0 {
			h.Detail["critical_c"] = crit
		}
		switch {
		case isCrit && crit > 0 && r >= crit:
			h.Status, h.Reasons = model.HealthDegraded, []string{fmt.Sprintf("%.0f °C, critical at %.0f °C", r, crit)}
		case isWarn && warn > 0 && r >= warn:
			h.Status, h.Reasons = h.Status.Worse(model.HealthWarning), []string{fmt.Sprintf("%.0f °C, warning at %.0f °C", r, warn)}
		}
		if l := strings.ToLower(name + t.val("LOCATION")); strings.Contains(l, "ambient") || strings.Contains(l, "inlet ambient") {
			h.Detail["inlet"] = true
			if power.TempC == nil {
				power.TempC = &r
			}
		}
	}

	psus := data.first("POWER_SUPPLIES")
	if w, ok := number(psus.first("POWER_SUPPLY_SUMMARY").val("PRESENT_POWER_READING")); ok && power.Watts == nil {
		power.Watts = &w
	}
	for i, p := range psus.all("SUPPLY") {
		if strings.EqualFold(p.val("PRESENT"), "no") {
			continue
		}
		d := map[string]any{"model": p.val("MODEL")}
		if w, ok := number(p.val("CAPACITY")); ok {
			d["capacity_w"] = w
		}
		word := p.val("STATUS", "SUPPLY_STATUS")
		h := add("POWER_SUPPLIES", model.HealthPSU, or(p.val("LABEL", "SUPPLY_LABEL"), fmt.Sprintf("Power Supply %d", i+1)), word, d)
		if h != nil && strings.Contains(strings.ToLower(word), "voltage lost") {
			h.Reasons = []string{"no input power"}
		}
	}

	part := func(more map[string]any) map[string]any {
		if more == nil {
			more = map[string]any{}
		}
		more["type"] = "part"
		return more
	}
	for _, m := range data.first("VRM").all("MODULE") {
		add("VRM", model.HealthSensor, or(m.val("LABEL"), "Voltage regulator"), m.val("STATUS"), part(nil))
	}
	for i, p := range data.first("PROCESSORS").all("PROCESSOR") {
		add("PROCESSOR", model.HealthSensor, or(p.val("LABEL"), fmt.Sprintf("Proc %d", i+1)), p.val("STATUS"),
			part(map[string]any{"model": strings.Join(strings.Fields(p.val("NAME")), " ")}))
	}
	for _, cpu := range data.first("MEMORY_DETAILS").kids {
		slot := strings.TrimSpace(strings.ReplaceAll(cpu.name, "_", " ") + " DIMM " + cpu.val("SOCKET"))
		add("MEMORY", model.HealthSensor, slot, cpu.val("STATUS"), part(map[string]any{"model": cpu.val("TYPE"), "size": cpu.val("SIZE")}))
	}

	for _, c := range data.first("STORAGE").all("CONTROLLER") {
		add("STORAGE", model.HealthSensor, or(c.val("LABEL"), "Storage controller"), c.val("CONTROLLER_STATUS", "STATUS"), part(map[string]any{"model": c.val("MODEL")}))
		for _, l := range c.all("LOGICAL_DRIVE") {
			array := "Array " + l.val("LABEL")
			add("STORAGE", model.HealthPool, array, l.val("STATUS"), map[string]any{"raid": l.val("FAULT_TOLERANCE"), "size": size(l.val("CAPACITY"))})
			for _, p := range l.all("PHYSICAL_DRIVE") {
				drive(add, p, array)
			}
		}
		for _, p := range c.kids {
			if p.name == "PHYSICAL_DRIVE" {
				drive(add, p, "")
			}
		}
	}
	// Older: a flat list, each drive's values after its bay.
	var bay *tag
	flush := func() {
		if bay != nil {
			add("STORAGE", model.HealthDisk, "Bay "+or(bay.attr["VALUE"], bay.attr["BAY"]), bay.val("STATUS", "DRIVE_STATUS"), map[string]any{"model": bay.val("PRODUCT_ID")})
		}
		bay = nil
	}
	var walk func(t *tag)
	walk = func(t *tag) {
		for _, k := range t.kids {
			switch {
			case k.name == "DRIVE_BAY" || k.name == "DRIVE":
				flush()
				bay = &tag{attr: k.attr}
			case k.name == "ENCLOSURE_ADDR" || k.name == "ENCLOSURE" || k.name == "BACKPLANE":
				flush()
				walk(k)
			case bay != nil && k.name == "PRODUCT":
				bay.kids = append(bay.kids, &tag{name: "PRODUCT_ID", attr: map[string]string{"VALUE": k.attr["ID"]}})
			case bay != nil:
				bay.kids = append(bay.kids, k)
			}
		}
	}
	walk(data.first("DRIVES"))
	flush()

	// The iLO's own summary: for what it gives no parts of.
	words := map[string]string{"BIOS_HARDWARE": "BIOS and board", "FANS": "Fans", "TEMPERATURE": "Temperatures", "POWER_SUPPLIES": "Power supplies",
		"PROCESSOR": "Processors", "MEMORY": "Memory", "STORAGE": "Storage", "DRIVE": "Drives", "VRM": "Voltage regulators"}
	for _, g := range data.first("HEALTH_AT_A_GLANCE").kids {
		if what := words[g.name]; what != "" && !seen[g.name] && g.attr["STATUS"] != "" && (g.name != "DRIVE" || !seen["STORAGE"]) {
			add(g.name, model.HealthSensor, what, g.attr["STATUS"], part(nil))
		}
	}
}

func drive(add func(string, model.HealthKind, string, string, map[string]any) *model.Health, p *tag, array string) {
	add("STORAGE", model.HealthDisk, or(p.val("LABEL", "LOCATION"), "Drive"), p.val("STATUS"),
		map[string]any{"model": p.val("MODEL"), "serial": p.val("SERIAL_NUMBER"), "size": size(p.val("CAPACITY")), "pool": array})
}

func first(t *tag, name string) *tag {
	for _, k := range t.kids {
		if k.name == name {
			return k
		}
	}
	return nil
}

func or(s ...string) string {
	for _, x := range s {
		if strings.TrimSpace(x) != "" {
			return strings.TrimSpace(x)
		}
	}
	return ""
}
