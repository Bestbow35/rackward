package cups

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/netip"
	"slices"
	"strings"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// leftOut: printer-type bits of queues that aren't a printer of this server:
// a class, a remote one, an implicit class, a discovered one.
func leftOut(printerType int) bool {
	return printerType&(0x1|0x2|0x10000|0x1000000) != 0
}

// Parse turns the file into a snapshot: each USB printer is a device, a
// network printer only gives a name to whatever has its address.
func Parse(name string, raw collector.Raw) (*collector.Snapshot, error) {
	var f printersFile
	if err := json.Unmarshal(raw[filePrinters], &f); err != nil {
		return nil, fmt.Errorf("%s: %w", filePrinters, err)
	}
	snap := collector.NewSnapshot(name, Kind)
	// By name, so that the same queue always speaks for a printer.
	slices.SortStableFunc(f.Printers, func(a, b printerWire) int { return strings.Compare(a.Queue, b.Queue) })

	usb := map[string][]printerWire{} // by key: the queues of one printer
	var keys []string
	named := map[string]bool{}
	for _, p := range f.Printers {
		switch {
		case leftOut(p.Type):
		case p.USB:
			if usb[p.Key] == nil {
				keys = append(keys, p.Key)
			}
			usb[p.Key] = append(usb[p.Key], p)
		case p.IP != "" && p.IP != f.ServerIP && !named[p.IP]:
			if a, err := netip.ParseAddr(p.IP); err == nil && !a.IsLoopback() {
				named[p.IP] = true
				snap.Names = append(snap.Names, model.NameHint{IP: p.IP, Name: cmp.Or(p.Info, p.Queue), Rank: model.NameLease, Source: name})
			}
		}
	}

	for _, key := range keys {
		queues := usb[key]
		p := queues[0]
		d := model.Device{Key: key, Kind: model.KindOther, Name: cmp.Or(p.Info, p.Queue), Vendor: p.Vendor,
			Model: cmp.Or(p.Model, p.MakeModel), Serial: p.Serial, AttachedIP: f.ServerIP, Status: model.StatusUnknown, Source: Kind}
		if f.Loopback {
			d.AttachedIP = ""
		}
		if slices.ContainsFunc(queues, offline) {
			d.Status = model.StatusDown
		}
		snap.Devices = append(snap.Devices, d)
		snap.Health = append(snap.Health, health(d, f.ServerIP, queues))
		snap.HealthRead = append(snap.HealthRead, key)
	}

	if f.Hidden > 0 {
		snap.Warnf("%d queue(s) aren't shown: CUPS doesn't say how its printers are connected. It may only tell an administrator: check the username and password of this source", f.Hidden)
	}
	if f.ServerIP == "" {
		snap.Warnf("the machine in this source's address couldn't be found by that name, so its printers aren't linked to it: use its IP address")
	}
	if f.Loopback {
		snap.Warnf("this source's address is the machine itself, so it can't tell which machine the printers are plugged into: use the server's LAN address")
	}
	snap.Sort()
	return snap, nil
}

// offline: the printer itself says it can't be reached. An idle queue says
// nothing about that.
func offline(p printerWire) bool {
	return slices.ContainsFunc(p.Reasons, func(r string) bool { return r == "offline" || strings.HasPrefix(r, "offline-") })
}

// fine are state reasons that aren't a problem.
var fine = []string{"none", "paused", "connecting-to-device", "cups-waiting-for-job-completed"}

var states = map[int]string{3: "idle", 4: "printing", 5: "stopped"}

// health is the one item of a printer, over all its queues. Its name is fixed: a
// queue can be renamed.
func health(d model.Device, server string, queues []printerWire) model.Health {
	h := model.Health{DeviceKey: d.Key, Kind: model.HealthPrinter, Name: "printer", Status: model.HealthOK, Source: Kind}
	add := func(reason string) {
		if !slices.Contains(h.Reasons, reason) {
			h.Reasons, h.Status = append(h.Reasons, reason), model.HealthWarning
		}
	}
	var names []string
	var supplies []supply
	location := ""
	state := 0 // the busiest or worst of the queues
	for _, p := range queues {
		names = append(names, p.Queue)
		state = max(state, p.State)
		location = cmp.Or(location, p.Location)
		if p.State == 5 {
			add("queue is stopped")
		}
		if offline(p) {
			add("offline")
		}
		for _, r := range p.Reasons {
			if strings.HasSuffix(r, "-report") {
				continue
			}
			r = strings.TrimSuffix(strings.TrimSuffix(r, "-warning"), "-error")
			if !slices.Contains(fine, r) {
				add(strings.ReplaceAll(r, "-", " "))
			}
		}
		if supplies == nil { // the same printer, so the same supplies
			supplies = p.Supplies
		}
	}
	for _, s := range supplies {
		// A waste box is never "low": it fills up.
		if !strings.Contains(s.Type, "waste") && s.Level >= 0 && s.Level <= s.Low {
			add(s.Name + " is low")
		}
	}
	h.Detail = map[string]any{"state": states[state], "server": server, "queues": names, "supplies": supplies}
	if location != "" {
		h.Detail["location"] = location
	}
	return h
}
