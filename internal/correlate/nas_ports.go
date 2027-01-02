package correlate

import (
	"fmt"
	"slices"

	"github.com/Bestbow35/rackward/internal/model"
)

// NASPorts is a user's confirmation of a NAS's NICs. A replacement NAS can
// have the same source name and device key, so its serial must also match.
type NASPorts struct {
	Serial string
	Ports  []model.NASPort
}

// confirmNASPorts supplies missing identity before the usual merge. It only
// changes the cycle's own records. No cable or switch port is remembered.
func (s *state) confirmNASPorts() {
	if s.man == nil || len(s.man.NASPorts) == 0 {
		return
	}
	// A client observation is expected; a second device claiming the MAC
	// itself (including a guest) is a reason to leave the choice unused.
	owned := map[string]bool{}
	learned := map[string]bool{}
	for _, r := range s.recs {
		if !r.dev.Observed || r.dev.IsGuest() {
			for _, mac := range r.macs() {
				owned[mac] = true
			}
		}
		for _, i := range r.ifs {
			if i.Kind == model.IfWireless {
				owned[i.MAC] = true
			}
		}
	}
	for _, sn := range s.snaps {
		for _, f := range sn.FDB {
			if !f.NoSuchPort {
				learned[f.MAC] = true
			}
		}
	}
	for _, r := range s.recs {
		if r.dev.Kind != model.KindNAS || r.dev.Source != "synology" || serial(&r.dev) == "" {
			continue
		}
		id := s.snaps[r.snap].Collector + "/" + r.dev.Key
		saved, ok := s.man.NASPorts[id]
		if !ok || serial(&r.dev) != SerialKey(saved.Serial) {
			continue
		}
		for _, p := range saved.Ports {
			if !model.UsableMAC(p.MAC) || p.Port < 0 || p.Port > 256 {
				continue
			}
			if owned[p.MAC] && !slices.Contains(r.macs(), p.MAC) || !r.confirmNASPort(p, learned[p.MAC]) {
				s.notes = append(s.notes, fmt.Sprintf("%s: saved NAS port conflicts with discovery, check the NIC assignment", id))
			}
		}
	}
}

// Keep a matching DSM report intact, including a real bond or bridge.
// Conflicting identities are never applied, even when only one side is known.
func (r *record) confirmNASPort(p model.NASPort, learned bool) bool {
	if p.Port == 0 {
		if !slices.Contains(r.macs(), p.MAC) {
			r.dev.MACs = append(slices.Clone(r.dev.MACs), p.MAC)
		}
		return true
	}
	if !p.Fits(r.ifs) {
		return false
	}
	name := fmt.Sprintf("eth%d", p.Port-1)
	slot := slices.IndexFunc(r.ifs, func(i model.Interface) bool { return i.Name == name })
	if slot >= 0 {
		if r.ifs[slot].MAC == "" {
			r.ifs[slot].MAC = p.MAC
			r.ifs[slot].Source = model.SourceNASPort
		}
		return true
	}
	r.ifs = append(r.ifs, model.Interface{DeviceKey: r.dev.Key, Name: name, Label: fmt.Sprintf("LAN %d", p.Port),
		MAC: p.MAC, Kind: model.IfEthernet, PortIndex: p.Port, OperUp: learned, Source: model.SourceNASPort})
	return true
}
