package diff

import (
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/model"
)

// An address marked virtual is meant to be on more than one device (decision 0206).
func TestVirtualIPIsNoConflict(t *testing.T) {
	w := newWorld(t)
	want(t, w.cycle(conflictWorld("10.0.0.6", "eth0", false)), model.EventBaseline)
	w.state.VirtualIPs = map[string]bool{"10.0.0.5": true}
	want(t, w.cycle(conflictWorld("10.0.0.5", "eth0", false)))
	if len(w.state.Conflicts) != 0 {
		t.Fatalf("conflicts %+v", w.state.Conflicts)
	}
}

// Marking the address of an open conflict closes it, so its alert ends.
func TestVirtualIPClosesAConflict(t *testing.T) {
	w := newWorld(t)
	w.cycle(conflictWorld("10.0.0.6", "eth0", false))
	want(t, w.cycle(conflictWorld("10.0.0.5", "eth0", false)), model.EventIPConflict)
	w.state.VirtualIPs = map[string]bool{"10.0.0.5": true}
	evs := w.cycle(conflictWorld("10.0.0.5", "eth0", false))
	want(t, evs, model.EventIPConflictCleared)
	if !strings.HasSuffix(evs[0].Summary, "(it is a virtual IP)") || len(w.state.Conflicts) != 0 {
		t.Errorf("%+v, conflicts %+v", evs[0], w.state.Conflicts)
	}
}
