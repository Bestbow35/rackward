package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
)

func TestAssets(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	now := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	price := int64(45900)

	for _, bad := range []AssetInput{
		{},
		{Name: "x", Status: "lost"},
		{Name: "x", Purchased: "2026-02-30"},
		{Name: "x", Purchased: "2026-05-01", WarrantyUntil: "2026-01-01"},
		{Name: "x", DeviceID: "dev_1", Quantity: 2},
		{Name: "x", Quantity: -1},
		{Name: "x", Bin: "a\nb"},
		{Name: "x", PriceCents: new(int64(-1))},
	} {
		if _, err := s.AddAsset(ctx, bad, "", now); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v: %v", bad, err)
		}
	}
	id, err := s.AddAsset(ctx, AssetInput{DeviceID: "dev_1", Name: " sw-core-01 ", Purchased: "2024-03-01", PriceCents: &price,
		WarrantyUntil: "2026-12-20", Location: "rack A"}, "admin", now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddAsset(ctx, AssetInput{DeviceID: "dev_1", Name: "again"}, "admin", now); !errors.Is(err, ErrConflict) {
		t.Errorf("second record for a device: %v", err)
	}
	spare, err := s.AddAsset(ctx, AssetInput{Name: "SFP+ SR module", Status: AssetSpare, Quantity: 4, Bin: "B2"}, "admin", now)
	if err != nil {
		t.Fatal(err)
	}
	list, err := s.Assets(ctx)
	if err != nil || len(list) != 2 {
		t.Fatalf("assets %v %v", list, err)
	}
	a := list[1]
	if a.Name != "sw-core-01" || a.Status != AssetInUse || a.Quantity != 1 || a.PriceCents == nil || *a.PriceCents != 45900 || a.DeviceID != "dev_1" {
		t.Errorf("asset %+v", a)
	}
	if list[0].ID != spare || list[0].PriceCents != nil || list[0].Quantity != 4 || list[0].DeviceID != "" {
		t.Errorf("spare %+v", list[0])
	}

	// A warranty mark is applied once per date; an edited date re-arms it.
	ev := model.Event{TS: now, Kind: model.EventWarrantyEnding, Subject: "asset:1", Summary: "ends"}
	mark := []WarrantyMark{{AssetID: id, Until: "2026-12-20", Event: ev}}
	if got, err := s.SaveWarrantyEvents(ctx, mark); err != nil || len(got) != 1 || got[0].ID == 0 {
		t.Fatalf("first mark %v %v", got, err)
	}
	if got, err := s.SaveWarrantyEvents(ctx, mark); err != nil || len(got) != 0 {
		t.Errorf("second mark %v %v", got, err)
	}
	if got, _ := s.SaveWarrantyEvents(ctx, []WarrantyMark{{AssetID: id, Until: "2027-01-01", Event: ev}}); len(got) != 0 {
		t.Errorf("a date the asset doesn't have: %v", got)
	}
	in := AssetInput{DeviceID: "dev_1", Name: "sw-core-01", WarrantyUntil: "2027-01-01"}
	if err := s.UpdateAsset(ctx, id, in, "admin", now); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.SaveWarrantyEvents(ctx, []WarrantyMark{{AssetID: id, Until: "2027-01-01", Event: ev}}); len(got) != 1 {
		t.Errorf("new date: %v", got)
	}
	if a, _ := s.AssetByID(ctx, id); a.WarnedFor != "2027-01-01" || a.PriceCents != nil {
		t.Errorf("after update %+v", a)
	}
	if err := s.UpdateAsset(ctx, spare, AssetInput{DeviceID: "dev_1", Name: "x"}, "", now); !errors.Is(err, ErrConflict) {
		t.Errorf("move to a taken device: %v", err)
	}
	if err := s.DeleteAsset(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteAsset(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Errorf("delete twice: %v", err)
	}
	if err := s.UpdateAsset(ctx, id, in, "", now); !errors.Is(err, ErrNotFound) {
		t.Errorf("update gone: %v", err)
	}
}
