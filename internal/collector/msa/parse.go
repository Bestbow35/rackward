package msa

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"regexp"
	"strconv"
	"strings"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

const devKey = "array"

// object is one thing in an answer: what it is and its properties.
type object struct {
	base string
	p    map[string]string
}

// objects reads <OBJECT basetype="…"><PROPERTY name="…">value</PROPERTY>…, also
// when one object is inside another.
func objects(b []byte) ([]object, error) {
	d := xml.NewDecoder(bytes.NewReader(b))
	var out []object
	var open []int
	prop, text := "", strings.Builder{}
	for {
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		attr := func(e xml.StartElement, name string) string {
			for _, a := range e.Attr {
				if a.Name.Local == name {
					return a.Value
				}
			}
			return ""
		}
		switch e := tok.(type) {
		case xml.StartElement:
			switch e.Name.Local {
			case "OBJECT":
				out = append(out, object{attr(e, "basetype"), map[string]string{}})
				open = append(open, len(out)-1)
			case "PROPERTY":
				prop = attr(e, "name")
				text.Reset()
			}
		case xml.CharData:
			if prop != "" {
				text.Write(e)
			}
		case xml.EndElement:
			switch e.Name.Local {
			case "OBJECT":
				open = open[:len(open)-1]
			case "PROPERTY":
				if len(open) > 0 && prop != "" {
					out[open[len(open)-1]].p[prop] = strings.TrimSpace(text.String())
				}
				prop = ""
			}
		}
	}
	if len(out) == 0 {
		return nil, errors.New("no objects in the answer")
	}
	return out, nil
}

// failed is the error an answer reports in its status object.
func failed(b []byte) error {
	objs, err := objects(b)
	if err != nil {
		return err
	}
	for _, o := range objs {
		if rc := o.p["return-code"]; o.base == "status" && rc != "" && rc != "0" {
			return errors.New(or(o.p["response"], "error "+rc))
		}
	}
	return nil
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
	read := func(cmd, base string) ([]object, bool) {
		b, ok := raw[File(cmd)]
		if !ok {
			return nil, false
		}
		objs, err := objects(b)
		if err != nil {
			return nil, false
		}
		var out []object
		seen := map[string]bool{}
		for _, o := range objs {
			id := o.p["durable-id"]
			if o.base != base || (id != "" && seen[id]) {
				continue
			}
			seen[id] = true
			out = append(out, o)
		}
		return out, true
	}
	sys, ok := read("show/system", "system")
	if !ok || len(sys) == 0 {
		return nil, errors.New("msa: the array's description is missing")
	}
	snap := collector.NewSnapshot(name, Kind)
	s := sys[0].p
	dev := model.Device{Key: devKey, Kind: model.KindNAS, Name: s["system-name"], Vendor: "HPE", Model: or(s["product-id"], s["product-brand"]),
		Status: model.StatusUp, Source: Kind}
	if strings.HasPrefix(strings.ToLower(dev.Name), "uninitialized") || dev.Name == "" {
		dev.Name = or(dev.Model, "MSA")
	}
	if a, err := netip.ParseAddr(host); err == nil {
		dev.MgmtIP = a.String()
	}
	vers, _ := read("show/versions", "versions")
	for _, v := range vers {
		if b := v.p["bundle-version"]; b != "" {
			dev.OS, dev.OSVersion = "MSA firmware", b
			break
		}
	}
	nets, _ := read("show/network-parameters", "network-parameters")
	for _, n := range nets {
		id := n.p["durable-id"] // mgmtport_a
		if id == "" {
			continue
		}
		x := model.Interface{DeviceKey: devKey, Name: id, Kind: model.IfEthernet, MAC: model.MustMAC(n.p["mac-address"]), Source: Kind}
		if _, c, ok := strings.Cut(id, "_"); ok {
			x.Label = "Controller " + strings.ToUpper(c)
		}
		if m := reNumber.FindString(n.p["link-speed"]); m != "" {
			x.SpeedMbps, _ = strconv.Atoi(m)
			x.OperUp = x.SpeedMbps > 0
		}
		snap.Interfaces = append(snap.Interfaces, x)
		if x.MAC != "" {
			dev.MACs = append(dev.MACs, x.MAC)
		}
		if ip, err := netip.ParseAddr(n.p["ip-address"]); err == nil && !ip.IsUnspecified() {
			snap.Addresses = append(snap.Addresses, model.Address{DeviceKey: devKey, Interface: id, IP: ip.String(), Source: Kind})
		}
	}
	snap.Devices = append(snap.Devices, dev)

	parts := 0
	for _, cmd := range withHealth {
		if _, ok := raw[File(cmd)]; ok {
			parts++
		}
	}
	if parts > 0 {
		health(snap, read)
		snap.HealthRead = append(snap.HealthRead, devKey)
		if parts < len(withHealth) {
			snap.HealthPartly = append(snap.HealthPartly, devKey)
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

var reNumber = regexp.MustCompile(`^\d+`)

// blocks: a count of 512-byte blocks in bytes.
func blocks(s string) int64 {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n < 0 || n > 1<<52 {
		return 0
	}
	return n * 512
}

// graded reads health-numeric: 0 OK, 1 degraded, 2 fault, else not known.
func graded(p map[string]string) model.HealthStatus {
	switch p["health-numeric"] {
	case "0":
		return model.HealthOK
	case "1":
		return model.HealthWarning
	case "2":
		return model.HealthDegraded
	}
	switch strings.ToLower(p["health"]) {
	case "ok":
		return model.HealthOK
	case "degraded":
		return model.HealthWarning
	case "fault":
		return model.HealthDegraded
	}
	return model.HealthUnknown
}

func worse(h *model.Health, s model.HealthStatus, why string) {
	h.Status = h.Status.Worse(s)
	h.Reasons = append(h.Reasons, why)
}

// is raises an item for what its state word says, unless the array gave the
// reason already.
func is(h *model.Health, s model.HealthStatus, why string) {
	h.Status = h.Status.Worse(s)
	if len(h.Reasons) == 0 {
		h.Reasons = []string{why}
	}
}

func bad(s model.HealthStatus) bool { return s == model.HealthWarning || s == model.HealthDegraded }

// jobs are the array's words for work on a vdisk or disk.
var jobs = map[string]string{"DRSC": "scrubbing", "EXPD": "expanding", "INIT": "initializing", "RCON": "rebuilding", "VRFY": "verifying", "VRSC": "scrubbing"}

func health(snap *collector.Snapshot, read func(cmd, base string) ([]object, bool)) {
	used := map[string]bool{}
	item := func(k model.HealthKind, name, id string, p map[string]string, detail map[string]any) model.Health {
		if used[string(k)+name] {
			name += " (" + id + ")"
		}
		used[string(k)+name] = true
		for key, v := range detail {
			if v == "" || v == int64(0) {
				delete(detail, key)
			}
		}
		h := model.Health{DeviceKey: devKey, Kind: k, Name: name, Status: graded(p), Detail: detail, Source: Kind}
		if bad(h.Status) {
			h.Reasons = []string{or(p["health-reason"], "the array says "+strings.ToLower(or(p["health"], "degraded")))}
		}
		return h
	}
	add := func(h model.Health) { snap.Health = append(snap.Health, h) }
	part := func(p map[string]string) map[string]any {
		return map[string]any{"type": "part", "model": p["model"]}
	}
	in := func(name string, p map[string]string) string {
		if e := p["enclosure-id"]; e != "" && !strings.Contains(strings.ToLower(name), "enclosure") {
			return name + ", enclosure " + e
		}
		return name
	}

	ctrls, _ := read("show/controllers", "controllers")
	for _, c := range ctrls {
		if c.p["status"] == "Not Installed" || c.p["status-numeric"] == "2" {
			continue
		}
		h := item(model.HealthSensor, "Controller "+or(c.p["controller-id"], c.p["durable-id"]), c.p["durable-id"], c.p, part(c.p))
		switch strings.ToLower(c.p["status"]) {
		case "operational":
			if h.Status == model.HealthUnknown {
				h.Status = model.HealthOK
			}
		case "down":
			is(&h, model.HealthDegraded, "down")
		}
		if strings.EqualFold(c.p["failed-over"], "yes") {
			worse(&h, model.HealthWarning, "the other controller has taken over its work")
		}
		add(h)
	}
	encs, _ := read("show/enclosures", "enclosures")
	for _, e := range encs {
		h := item(model.HealthSensor, "Enclosure "+or(e.p["enclosure-id"], e.p["durable-id"]), e.p["durable-id"], e.p, part(e.p))
		if h.Status == model.HealthUnknown {
			switch e.p["status-numeric"] {
			case "1":
				h.Status = model.HealthOK
			case "2", "4":
				worse(&h, model.HealthDegraded, strings.ToLower(e.p["status"]))
			case "3":
				worse(&h, model.HealthWarning, "the array gives a warning for it")
			}
		}
		add(h)
	}
	vdisks, _ := read("show/vdisks", "virtual-disks")
	for _, v := range vdisks {
		name := v.p["name"]
		if name == "" {
			continue
		}
		size, free := blocks(or(v.p["size-numeric"], v.p["blocks"])), blocks(v.p["freespace-numeric"])
		// How much of a vdisk is given to volumes isn't how full it is: all of
		// it is normal, so there's no fill level to warn about.
		h := item(model.HealthPool, name, v.p["serial-number"], v.p, map[string]any{"raid": v.p["raidtype"], "layout": v.p["raidtype"], "state": v.p["status"], "size": size})
		switch strings.ToUpper(v.p["status"]) {
		case "FTOL", "UP":
			if h.Status == model.HealthUnknown {
				h.Status = model.HealthOK
			}
		case "FTDN":
			worse(&h, model.HealthWarning, "a disk is down; another failed disk wouldn't lose data yet")
		case "CRIT":
			worse(&h, model.HealthDegraded, "a disk is down; another failed disk loses the data")
		case "OFFL":
			worse(&h, model.HealthDegraded, "offline")
		case "QTCR", "QTDN", "QTOF":
			worse(&h, model.HealthDegraded, "quarantined: disks are missing")
		case "STOP":
			worse(&h, model.HealthDegraded, "stopped")
		}
		if j := strings.ToUpper(or(v.p["current-job"], v.p["job-running"])); jobs[j] != "" {
			h.Detail["progress"] = strings.TrimSpace(jobs[j] + " " + v.p["current-job-completion"])
			if j == "RCON" {
				worse(&h, model.HealthWarning, strings.TrimSpace("rebuilding "+v.p["current-job-completion"]))
			}
		}
		add(h)
		snap.Storage = append(snap.Storage, model.StorageArea{DeviceKey: devKey, Source: snap.Collector, Kind: model.AreaPool, Name: name,
			Used: max(size-free, 0), Available: free})
	}
	vols, _ := read("show/volumes", "volumes")
	for _, v := range vols {
		if n := v.p["volume-name"]; n != "" { // the array doesn't know how full a volume is: the server using it does
			snap.Storage = append(snap.Storage, model.StorageArea{DeviceKey: devKey, Source: snap.Collector, Kind: model.AreaVolume, Name: n, In: v.p["virtual-disk-name"], Unsized: true})
		}
	}
	disks, _ := read("show/disks", "drives")
	for _, d := range disks {
		name := or(d.p["location"], strings.TrimPrefix(d.p["durable-id"], "disk_"))
		if name == "" {
			continue
		}
		h := item(model.HealthDisk, name, d.p["durable-id"], d.p, map[string]any{"model": strings.TrimSpace(d.p["vendor"] + " " + d.p["model"]),
			"serial": d.p["serial-number"], "slot": name, "type": d.p["type"], "size": blocks(or(d.p["blocks"], d.p["size-numeric"])),
			"pool": d.p["virtual-disk-name"], "state": d.p["state"]})
		switch strings.ToUpper(d.p["state"]) {
		case "FAILED":
			is(&h, model.HealthDegraded, "failed")
		case "LEFTOVR":
			is(&h, model.HealthWarning, "left over from a vdisk it is no longer in: not used until its old data is cleared")
		case "AVAIL", "GLOBAL SP", "VDISK", "VDISK SP":
			if h.Status == model.HealthUnknown {
				h.Status = model.HealthOK
			}
		}
		if t, ok := celsius(or(d.p["temperature"], d.p["temperature-numeric"])); ok {
			h.TempC = &t
		}
		add(h)
	}
	psus, _ := read("show/power-supplies", "power-supplies")
	for _, u := range psus {
		if u.p["status"] == "Not Present" {
			continue
		}
		add(item(model.HealthPSU, in(or(u.p["name"], u.p["durable-id"]), u.p), u.p["durable-id"], u.p, map[string]any{"model": or(u.p["model"], u.p["part-number"])}))
	}
	fans, _ := read("show/fans", "fan")
	for _, f := range fans {
		if f.p["status"] == "Not Present" {
			continue
		}
		d := map[string]any{"type": "fan"}
		if n, err := strconv.Atoi(f.p["speed"]); err == nil {
			d["reading"], d["unit"] = n, "RPM"
		}
		add(item(model.HealthSensor, strings.TrimSpace(or(f.p["name"], f.p["durable-id"])+" "+f.p["location"]), f.p["durable-id"], f.p, d))
	}
	sensors, _ := read("show/sensor-status", "sensors")
	for _, x := range sensors {
		st := map[string]model.HealthStatus{"ok": model.HealthOK, "warning": model.HealthWarning, "error": model.HealthDegraded,
			"unrecoverable": model.HealthDegraded}[strings.ToLower(x.p["status"])]
		t, isTemp := celsius(x.p["value"])
		// The voltages are only worth a line when one is wrong.
		if x.p["sensor-name"] == "" || (!isTemp && !bad(st)) {
			continue
		}
		h := model.Health{DeviceKey: devKey, Kind: model.HealthSensor, Name: in(x.p["sensor-name"], x.p), Status: st, Source: Kind, Detail: map[string]any{"type": "part"}}
		if st == "" {
			h.Status = model.HealthUnknown
		}
		if used["sensor"+h.Name] {
			h.Name += " (" + x.p["durable-id"] + ")"
		}
		used["sensor"+h.Name] = true
		if isTemp {
			h.TempC, h.Detail["type"] = &t, "temperature"
		}
		if bad(h.Status) {
			why := "the array says " + strings.ToLower(x.p["status"])
			if reNumber.MatchString(x.p["value"]) {
				why += " at " + x.p["value"]
			}
			h.Reasons = []string{why}
		}
		add(h)
	}
	ports, _ := read("show/ports", "port")
	for _, p := range ports {
		if g := graded(p.p); g == model.HealthUnknown || p.p["actual-speed"] == "" && g == model.HealthOK {
			continue // nothing plugged in
		}
		name := or(p.p["port"], strings.TrimPrefix(p.p["durable-id"], "hostport_"))
		add(item(model.HealthSensor, "Host port "+name, p.p["durable-id"], p.p, map[string]any{"type": "part", "model": strings.TrimSpace(p.p["port-type"] + " " + p.p["actual-speed"])}))
	}
}

var reCelsius = regexp.MustCompile(`^(-?\d+(?:\.\d+)?)\s*°?\s*C$`)

// celsius reads "31 C".
func celsius(s string) (float64, bool) {
	m := reCelsius.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return 0, false
	}
	n, err := strconv.ParseFloat(m[1], 64)
	return n, err == nil && fmt.Sprint(n) != "NaN"
}
