package store

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
)

// An access point's Wi-Fi group: saved, read back, changed, and removed with the
// devices taken out of it. Unknown devices and bad settings are refused.
// Saving it, or adding a device back to it, forgets those devices' own places.
func TestWiFiGroupRoundTrip(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	next, evs := diff.Diff(nil, labResult(t), diff.Options{Now: now, GoneAfter: 2})
	if _, err := s.SaveCycle(ctx, next, evs, nil); err != nil {
		t.Fatal(err)
	}
	ap, phone := next.Devices[0].ID, next.Devices[1].ID

	if got, err := s.WiFiGroups(ctx); err != nil || len(got) != 0 {
		t.Fatalf("Wi-Fi groups = %v, %v", got, err)
	}
	// Both devices pinned (placed by hand); saving the group with the phone in it lets only the phone go.
	if _, err := s.SaveLayout(ctx, []Position{{DeviceID: phone, X: 1, Y: 2}, {DeviceID: ap, X: 3, Y: 4}}); err != nil {
		t.Fatal(err)
	}
	c := WiFiGroup{APID: ap, By: "columns", Count: 3, GapX: 24, GapY: 16, DX: -40, DY: 120}
	if err := s.SaveWiFiGroup(ctx, c, []string{phone, "dev_gone"}); err != nil {
		t.Fatal(err)
	}
	if l, _ := s.Layout(ctx); len(l) != 1 || l[ap].X != 3 {
		t.Errorf("layout after saving the group = %+v, want only the access point's place", l)
	}
	got, err := s.WiFiGroups(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].APID != ap || got[0].By != "columns" || got[0].Count != 3 || got[0].GapX != 24 ||
		got[0].GapY != 16 || got[0].DX != -40 || got[0].DY != 120 || len(got[0].Out) != 0 {
		t.Errorf("Wi-Fi group = %+v", got)
	}

	// Taking a device out, twice, is one entry; putting it back removes it.
	for range 2 {
		if err := s.SetWiFiGroupOut(ctx, ap, phone, true); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := s.WiFiGroups(ctx); len(got) != 1 || len(got[0].Out) != 1 || got[0].Out[0] != phone {
		t.Errorf("out = %+v", got)
	}

	// Changing the settings keeps who is out.
	c.By, c.Count, c.DX = "rows", 2, 8
	if err := s.SaveWiFiGroup(ctx, c, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.WiFiGroups(ctx); got[0].By != "rows" || got[0].Count != 2 || got[0].DX != 8 || len(got[0].Out) != 1 {
		t.Errorf("after change = %+v", got)
	}
	// Out, the phone was put somewhere by hand; adding it back forgets that place.
	if _, err := s.SaveLayout(ctx, []Position{{DeviceID: phone, X: 5, Y: 6}}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetWiFiGroupOut(ctx, ap, phone, false); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.WiFiGroups(ctx); len(got[0].Out) != 0 {
		t.Errorf("back in = %+v", got)
	}
	if l, _ := s.Layout(ctx); len(l) != 1 {
		t.Errorf("layout after adding the phone back = %+v, want only the access point's place", l)
	}
	// Adding back a device that isn't out (again, or never was) leaves its place alone.
	if _, err := s.SaveLayout(ctx, []Position{{DeviceID: phone, X: 9, Y: 9}}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetWiFiGroupOut(ctx, ap, phone, false); err != nil {
		t.Fatal(err)
	}
	if err := s.SetWiFiGroupOut(ctx, "dev_nope", phone, false); err != nil {
		t.Fatal(err)
	}
	if l, _ := s.Layout(ctx); l[phone].X != 9 {
		t.Errorf("adding back a device that wasn't out unpinned it: %+v", l)
	}
	if err := s.ClearLayout(ctx, []string{phone}); err != nil {
		t.Fatal(err)
	}
	// A bad setting saves nothing, not even the unpinning.
	if _, err := s.SaveLayout(ctx, []Position{{DeviceID: phone, X: 7, Y: 8}}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveWiFiGroup(ctx, WiFiGroup{APID: "dev_nope", By: "rows", Count: 1}, []string{phone}); err == nil {
		t.Error("saved for an unknown access point")
	}
	if l, _ := s.Layout(ctx); len(l) != 2 {
		t.Errorf("a refused save unpinned: %+v", l)
	}

	// Refused: an unknown access point or device, a device out of a Wi-Fi group that doesn't exist, bad settings.
	for name, bad := range map[string]WiFiGroup{
		"unknown AP":  {APID: "dev_nope", By: "rows", Count: 1},
		"bad by":      {APID: ap, By: "diagonal", Count: 1},
		"count 0":     {APID: ap, By: "rows", Count: 0},
		"count 100":   {APID: ap, By: "rows", Count: 100},
		"gap too big": {APID: ap, By: "rows", Count: 1, GapX: 201},
		"gap < 0":     {APID: ap, By: "rows", Count: 1, GapY: -1},
		"NaN offset":  {APID: ap, By: "rows", Count: 1, DX: math.NaN()},
		"Inf offset":  {APID: ap, By: "rows", Count: 1, DY: math.Inf(1)},
	} {
		if err := s.SaveWiFiGroup(ctx, bad, nil); err == nil {
			t.Errorf("%s: saved", name)
		}
	}
	if err := s.SetWiFiGroupOut(ctx, ap, "dev_nope", true); err == nil {
		t.Error("an unknown device was taken out")
	}
	if err := s.SetWiFiGroupOut(ctx, phone, ap, true); err == nil {
		t.Error("taken out of a Wi-Fi group that doesn't exist")
	}

	// Removing the Wi-Fi group forgets who was out, so a new one starts clean.
	if err := s.SetWiFiGroupOut(ctx, ap, phone, true); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteWiFiGroup(ctx, ap); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteWiFiGroup(ctx, ap); err != nil {
		t.Errorf("removing it again: %v", err)
	}
	if err := s.SaveWiFiGroup(ctx, c, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.WiFiGroups(ctx); len(got) != 1 || len(got[0].Out) != 0 {
		t.Errorf("new Wi-Fi group = %+v", got)
	}
}
