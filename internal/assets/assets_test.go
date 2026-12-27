package assets

import (
	"cmp"
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

func cents(v int64) *int64 { return &v }

func TestBuild(t *testing.T) {
	today := time.Date(2026, 11, 26, 15, 0, 0, 0, time.Local)
	in := Input{Today: today, WarrantyDays: 30,
		Devices: []Device{
			{ID: "dev_sw", Name: "sw-core-01", Kind: model.KindSwitch, Model: "CRS-24", Serial: "S1", Present: true, Location: "Rack A"},
			{ID: "dev_nas", Name: "nas-01", Kind: model.KindNAS, Present: true},
			{ID: "dev_vm", Name: "vm-1", Kind: model.KindServer, Present: true, Guest: true},
			{ID: "dev_phone", Name: "phone", Kind: model.KindClient, Present: true},
			{ID: "dev_old", Name: "old-ap", Kind: model.KindAP, Present: false},
		},
		Assets: []store.Asset{
			{ID: 1, DeviceID: "dev_sw", Name: "sw-core-01", Status: store.AssetInUse, Quantity: 1, PriceCents: cents(45900),
				Purchased: "2024-03-01", WarrantyUntil: "2026-12-10", EOL: "2027-03-01"},
			{ID: 2, Name: "SFP+ SR", Status: store.AssetSpare, Quantity: 4, PriceCents: cents(1800), Bin: "B2", Location: "Closet"},
			{ID: 3, Name: "Old NAS", Status: store.AssetRetired, Quantity: 1, PriceCents: cents(30000), WarrantyUntil: "2020-01-01"},
			{ID: 4, DeviceID: "dev_old", Name: "old-ap", Status: store.AssetInUse, Quantity: 1, WarrantyUntil: "2026-01-01", EOL: "2025-06-01"},
			{ID: 5, Name: "UPS", Status: store.AssetInUse, Quantity: 1, PriceCents: cents(120000), WarrantyUntil: "2029-01-01", Location: "Rack A"},
		}}
	v := Build(in)
	if len(v.Items) != 5 {
		t.Fatalf("items %d", len(v.Items))
	}
	sw := v.Items[0]
	if sw.Warranty != StateEnding || *sw.WarrantyDays != 14 || sw.EOLState != StateEnding || sw.DeviceName != "sw-core-01" ||
		sw.Discovered == nil || sw.Discovered.Serial != "S1" || *sw.AgeMonths != 32 {
		t.Errorf("switch %+v", sw)
	}
	if v.Items[3].Warranty != StateEnded || !v.Items[3].DeviceGone || v.Items[3].EOLState != StateEnded {
		t.Errorf("old ap %+v", v.Items[3])
	}
	tot := v.Totals
	if tot.InUse.Cents != 165900 || tot.InUse.Unpriced != 1 || tot.Spare.Cents != 7200 || tot.Spare.Units != 4 ||
		tot.Owned.Cents != 173100 || tot.Retired.Cents != 30000 || tot.All.Cents != 203100 || tot.All.Count != 5 {
		t.Errorf("totals %+v", tot)
	}
	// Soonest first; retired left out.
	if got := v.Warranties; len(got) != 3 || got[0] != 4 || got[1] != 1 || got[2] != 5 {
		t.Errorf("warranties %v", got)
	}
	if c := v.Counts; c.WarrantyEnding != 1 || c.WarrantyEnded != 1 || c.WarrantyActive != 1 || c.WarrantyNone != 1 || c.EOLSoon != 1 || c.EOLPast != 1 {
		t.Errorf("counts %+v", c)
	}
	// The switch's location comes from its rack; the unnamed group is last.
	if len(v.Locations) != 3 || v.Locations[0].Name != "Closet" || v.Locations[1].Name != "Rack A" || len(v.Locations[1].Items) != 2 ||
		v.Locations[2].Name != "" {
		t.Errorf("locations %+v", v.Locations)
	}
	if len(v.Bins) != 1 || v.Bins[0].Name != "B2" || v.Bins[0].Cost.Units != 4 {
		t.Errorf("bins %+v", v.Bins)
	}
	// nas-01 has no record; guests, clients and absent devices aren't suggested.
	if len(v.Untracked) != 1 || v.Untracked[0].ID != "dev_nas" {
		t.Errorf("untracked %+v", v.Untracked)
	}
	if len(v.Devices) != 4 {
		t.Errorf("devices %+v", v.Devices)
	}
}

// Decision 0163: an accepted end of life isn't counted, until its date is changed or the day to look at it again comes.
func TestAcceptedEndOfLife(t *testing.T) {
	today := time.Date(2026, 12, 27, 9, 0, 0, 0, time.UTC)
	for name, c := range map[string]struct {
		eol    string
		acc    *store.EOLAccepted
		status string
		want   Counts // its end-of-life figures
		lapsed string
	}{
		"not accepted":      {eol: "2026-12-01", want: Counts{EOLPast: 1}},
		"past":              {eol: "2026-12-01", acc: &store.EOLAccepted{For: "2026-12-01"}, want: Counts{EOLAccepted: 1}},
		"soon":              {eol: "2027-01-10", acc: &store.EOLAccepted{For: "2027-01-10"}, want: Counts{EOLAccepted: 1}},
		"far away":          {eol: "2030-01-10", acc: &store.EOLAccepted{For: "2030-01-10"}},
		"date changed":      {eol: "2026-12-02", acc: &store.EOLAccepted{For: "2026-12-01"}, want: Counts{EOLPast: 1}, lapsed: LapsedDate},
		"date removed":      {acc: &store.EOLAccepted{For: "2026-12-01"}},
		"review tomorrow":   {eol: "2026-12-01", acc: &store.EOLAccepted{For: "2026-12-01", Review: "2026-12-28"}, want: Counts{EOLAccepted: 1}},
		"review today":      {eol: "2026-12-01", acc: &store.EOLAccepted{For: "2026-12-01", Review: "2026-12-27"}, want: Counts{EOLPast: 1}, lapsed: LapsedReview},
		"accepted, retired": {eol: "2026-12-01", acc: &store.EOLAccepted{For: "2026-12-01"}, status: store.AssetRetired},
	} {
		v := Build(Input{Today: today, Assets: []store.Asset{{ID: 1, Name: "x", Status: cmp.Or(c.status, store.AssetInUse), Quantity: 1, EOL: c.eol, EOLAccepted: c.acc}}})
		got := Counts{EOLSoon: v.Counts.EOLSoon, EOLPast: v.Counts.EOLPast, EOLAccepted: v.Counts.EOLAccepted}
		if got != c.want || v.Items[0].EOLLapsed != c.lapsed {
			t.Errorf("%s: %+v, lapsed %q", name, got, v.Items[0].EOLLapsed)
		}
	}
}

func TestWindow(t *testing.T) {
	for in, want := range map[string]int{"": 30, "x": 30, "0": 30, "400": 30, "60": 60, " 7 ": 7} {
		if got := Window(in); got != want {
			t.Errorf("Window(%q) = %d", in, got)
		}
	}
}

func TestDue(t *testing.T) {
	now := time.Date(2026, 11, 26, 12, 0, 0, 0, time.Local)
	created := now.AddDate(-1, 0, 0)
	list := []store.Asset{
		{ID: 1, Name: "sw", DeviceID: "dev_sw", Status: store.AssetInUse, WarrantyUntil: "2026-12-26", CreatedAt: created}, // 30 days: due
		{ID: 2, Name: "far", Status: store.AssetInUse, WarrantyUntil: "2026-12-27", CreatedAt: created},                    // 31 days
		{ID: 3, Name: "done", Status: store.AssetInUse, WarrantyUntil: "2026-12-01", WarnedFor: "2026-12-01", CreatedAt: created},
		{ID: 4, Name: "retired", Status: store.AssetRetired, WarrantyUntil: "2026-12-01", CreatedAt: created},
		{ID: 5, Name: "missed", Status: store.AssetSpare, WarrantyUntil: "2026-11-20", CreatedAt: created}, // ended, never told
		{ID: 6, Name: "typed late", Status: store.AssetInUse, WarrantyUntil: "2026-11-20", CreatedAt: now}, // entered after it ended
		{ID: 7, Name: "long gone", Status: store.AssetInUse, WarrantyUntil: "2025-01-01", CreatedAt: created},
		{ID: 8, Name: "today", Status: store.AssetInUse, WarrantyUntil: "2026-11-26", CreatedAt: created},
	}
	got := Due(list, now, 30)
	var ids []int64
	for _, m := range got {
		ids = append(ids, m.AssetID)
	}
	if len(ids) != 3 || ids[0] != 1 || ids[1] != 5 || ids[2] != 8 {
		t.Fatalf("due %v", ids)
	}
	e := got[0].Event
	if e.Kind != model.EventWarrantyEnding || e.DeviceID != "dev_sw" || e.Subject != "asset:1" || e.Summary != "sw: warranty ends in 30 days (2026-12-26)" {
		t.Errorf("event %+v", e)
	}
	if got[1].Event.Summary != "missed: warranty ended on 2026-11-20" || got[2].Event.Summary != "today: warranty ends today (2026-11-26)" {
		t.Errorf("summaries %q %q", got[1].Event.Summary, got[2].Event.Summary)
	}
}

func TestWatchOncePerDate(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "p.db"), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	now := time.Now()
	until := now.AddDate(0, 0, 10).Format(time.DateOnly)
	id, err := st.AddAsset(ctx, store.AssetInput{Name: "nas-01", WarrantyUntil: until}, "admin", now)
	if err != nil {
		t.Fatal(err)
	}
	var published []model.Event
	w := &Watch{Store: st, Publish: func(e []model.Event) { published = append(published, e...) }}
	for range 3 {
		if _, err := w.Check(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if len(published) != 1 || published[0].ID == 0 || !strings.Contains(published[0].Summary, "nas-01: warranty ends in 10 days") {
		t.Fatalf("published %+v", published)
	}
	// A shorter window: a date 10 days off isn't due yet.
	later := now.AddDate(0, 0, 12).Format(time.DateOnly)
	if err := st.UpdateAsset(ctx, id, store.AssetInput{Name: "nas-01", WarrantyUntil: later}, "admin", now); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSetting(ctx, SettingWindow, "7"); err != nil {
		t.Fatal(err)
	}
	if evs, _ := w.Check(ctx); len(evs) != 0 {
		t.Errorf("outside a 7-day window: %v", evs)
	}
	evs, err := st.Events(ctx, store.EventQuery{Subject: Subject(id)})
	if err != nil || len(evs) != 1 {
		t.Errorf("stored %v %v", evs, err)
	}
}
