package diff

import (
	"github.com/Bestbow35/rackward/internal/model"
)

// CanBeOff: a device that may be off on purpose (decisions 0141, 0190): a guest, or a machine at the end of a cable.
// Not what the network hangs on: with that off, everything behind it is.
func CanBeOff(d *model.Device) bool {
	if d.IsGuest() {
		return true
	}
	switch d.Kind {
	case model.KindRouter, model.KindSwitch, model.KindAP, model.KindUnmanaged:
		return false
	}
	return true
}

// OffOnPurpose are the devices that are off and may be (decision 0141): what its source reports off and the user said so
// about, and everything that runs in it. Their checks rest.
func (s *State) OffOnPurpose() map[string]bool {
	out := map[string]bool{}
	for i := range s.Devices {
		if d := &s.Devices[i]; s.FineOff[d.ID] && d.Present && d.Status == model.StatusDown {
			out[d.ID] = true
		}
	}
	s.inside(out)
	return out
}

// inside adds everything that runs in the devices of set.
func (s *State) inside(set map[string]bool) {
	for grown := len(set) > 0; grown; {
		grown = false
		for i := range s.Devices {
			if d := &s.Devices[i]; !set[d.ID] && d.ParentID != "" && set[d.ParentID] {
				set[d.ID], grown = true, true
			}
		}
	}
}

// SwitchedOff are the machines that may be off and are, as far as can be told, and everything on them (decision 0190). A
// machine seldom says that it is off: it is gone, or nothing on it answers. answers says for a device whether checks on it
// fail and whether one answers. Its checks go on: they notice that it is back.
func (s *State) SwitchedOff(answers func(device string) (failing, answering bool)) map[string]bool {
	out := map[string]bool{}
	for i := range s.Devices {
		d := &s.Devices[i]
		if !s.FineOff[d.ID] || d.IsGuest() {
			continue
		}
		on := map[string]bool{d.ID: true}
		s.inside(on)
		failing, answering := false, false
		for id := range on {
			f, a := answers(id)
			failing, answering = failing || f, answering || a
		}
		if !answering && (failing || !d.Present || d.Status == model.StatusDown) {
			for id := range on {
				out[id] = true
			}
		}
	}
	return out
}

// QuietSources are the sources that read one machine only, which may be off (decision 0190): that such a source can't be
// read is no problem. A source that reads other machines too isn't one of them. What tells of a USB device reads the
// machine it is plugged into.
func (s *State) QuietSources() map[string]bool {
	out := map[string]bool{}
	if len(s.FineOff) == 0 {
		return out
	}
	known := map[string]bool{}
	for i := range s.Devices {
		known[s.Devices[i].ID] = true
	}
	machine := func(d *Device) string {
		if known[d.AttachedID] {
			return d.AttachedID
		}
		return d.ID
	}
	reads := map[string]map[string]bool{} // source → the machines it says something about
	for i := range s.Devices {
		if d := &s.Devices[i]; !d.IsGuest() && d.Source != "manual" {
			for _, src := range d.Sources {
				if reads[src] == nil {
					reads[src] = map[string]bool{}
				}
				reads[src][machine(d)] = true
			}
		}
	}
	for i := range s.Devices {
		if d := &s.Devices[i]; s.FineOff[machine(d)] && !d.IsGuest() && !d.Observed {
			for _, src := range d.Sources {
				if len(reads[src]) == 1 {
					out[src] = true
				}
			}
		}
	}
	return out
}
