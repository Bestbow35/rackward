package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
)

// Wi-Fi by hand (decision 0136): saved, moved, kept over a cycle, gone with
// its device; no circles.
func TestManualWiFi(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	add := func(name string, kind model.DeviceKind) string {
		id, err := s.AddManualDevice(ctx, ManualDevice{Name: name, Kind: kind})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	hall, attic, plug := add("ap-hall", model.KindAP), add("ap-attic", model.KindAP), add("plug", model.KindClient)
	on := func() map[string]diff.Association {
		st, err := s.LoadState(ctx)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]diff.Association{}
		for _, a := range st.Associations() {
			out[a.Client.DeviceID] = a
		}
		return out
	}
	set := func(dev, ap string, want error) {
		t.Helper()
		if err := s.SetManualWiFi(ctx, dev, ap); !errors.Is(err, want) {
			t.Errorf("%s on %s: %v, want %v", dev, ap, err, want)
		}
	}
	set(plug, hall, nil)
	set(attic, hall, nil) // a mesh
	set(plug, attic, nil) // moved
	set(hall, plug, ErrConflict)
	set(hall, hall, ErrInvalid)
	set(plug, "", ErrInvalid)
	set(plug, "dev_none", ErrNotFound)
	if got := on(); len(got) != 2 || got[plug].APID != attic || got[attic].APID != hall || !got[plug].ByHand ||
		got[plug].Client.SignalDBm != 0 || got[plug].Source != model.SourceManual {
		t.Errorf("connections = %+v", got)
	}

	cycle(t, s, dumbLab(), time.Now())
	if got := on(); len(got) != 2 {
		t.Errorf("after a scan: %+v", got)
	}
	if err := s.DeleteManualDevice(ctx, attic); err != nil {
		t.Fatal(err)
	}
	if got := on(); len(got) != 0 {
		t.Errorf("without its access point: %+v", got)
	}
	set(plug, hall, nil)
	if err := s.DeleteManualWiFi(ctx, plug); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteManualWiFi(ctx, plug); !errors.Is(err, ErrNotFound) {
		t.Errorf("twice: %v", err)
	}
}
