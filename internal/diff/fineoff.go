package diff

import "github.com/Bestbow35/rackward/internal/model"

// OffOnPurpose are the devices that are off and may be (decision 0141): the stopped guests the user said so about, and
// everything that runs in them.
func (s *State) OffOnPurpose() map[string]bool {
	out := map[string]bool{}
	if len(s.FineOff) == 0 {
		return out
	}
	for i := range s.Devices {
		if d := &s.Devices[i]; s.FineOff[d.ID] && d.Present && d.IsGuest() && d.Status == model.StatusDown {
			out[d.ID] = true
		}
	}
	for grown := len(out) > 0; grown; {
		grown = false
		for i := range s.Devices {
			if d := &s.Devices[i]; !out[d.ID] && d.ParentID != "" && out[d.ParentID] {
				out[d.ID], grown = true, true
			}
		}
	}
	return out
}
