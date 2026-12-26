package store

import (
	"context"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
)

func TestStorageDays(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	day := time.Date(2026, 11, 22, 0, 0, 0, 0, time.UTC)
	pct := func(v float64) *float64 { return &v }
	save := func(at time.Time, used float64, detail map[string]any, history ...model.StorageDay) {
		t.Helper()
		st := &diff.State{StorageDays: history}
		st.Devices = []diff.Device{{Device: model.Device{ID: "dev_a", Kind: model.KindServer, Name: "pve-01", Source: "proxmox"}, Present: true}}
		st.Health = []diff.HealthItem{
			{Health: model.Health{DeviceID: "dev_a", Kind: model.HealthStorage, Name: "local", Status: model.HealthOK, UsedPct: pct(used), Detail: detail, Source: "proxmox"}, Since: at, ReadAt: at},
			{Health: model.Health{DeviceID: "dev_a", Kind: model.HealthDisk, Name: "sda", Status: model.HealthOK, UsedPct: pct(1), Source: "proxmox"}, Since: at, ReadAt: at},
		}
		if _, err := s.SaveCycle(ctx, st, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	old := func(ago int, used float64) model.StorageDay {
		return model.StorageDay{DeviceID: "dev_a", Kind: model.HealthStorage, Name: "local", Day: day.AddDate(0, 0, -ago), UsedPct: used}
	}
	save(day.Add(8*time.Hour), 40, map[string]any{"total": int64(1000), "used": int64(400)})
	save(day.Add(20*time.Hour), 45, map[string]any{"total": int64(1000), "used": int64(450)}, old(0, 99), old(1, 39), old(400, 1))
	got, err := s.StorageDays(ctx, day.AddDate(0, 0, -30))
	if err != nil {
		t.Fatal(err)
	}
	list := got["dev_a/storage/local"]
	if len(got) != 1 || len(list) != 2 {
		t.Fatalf("%+v", got)
	}
	if list[0].UsedPct != 39 || list[0].Total != 0 || !list[0].Day.Equal(day.AddDate(0, 0, -1)) {
		t.Errorf("the source's own day: %+v", list[0])
	}
	if list[1].UsedPct != 45 || list[1].Used != 450 || list[1].Total != 1000 {
		t.Errorf("the last reading of a day wins, and ours over the source's: %+v", list[1])
	}

	if _, _, err := s.PruneChecks(ctx, day, day.AddDate(-1, 0, 0)); err != nil {
		t.Fatal(err)
	}
	if got, _ = s.StorageDays(ctx, day.AddDate(-5, 0, 0)); len(got["dev_a/storage/local"]) != 2 {
		t.Errorf("a year is kept, no more: %+v", got)
	}
	if _, err := s.SaveCycle(ctx, &diff.State{}, nil, nil); err != nil { // the device is removed: its days go with it
		t.Fatal(err)
	}
	if got, _ = s.StorageDays(ctx, day.AddDate(-5, 0, 0)); len(got) != 0 {
		t.Errorf("left behind: %+v", got)
	}
}

// The forecast itself survives a restart.
func TestForecastRoundTrip(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	at := time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)
	want := model.Forecast{FullAt: at.AddDate(0, 0, 24), PerDay: 1.5, Days: 30}
	st := &diff.State{Devices: []diff.Device{{Device: model.Device{ID: "dev_a", Kind: model.KindServer, Name: "pve-01", Source: "proxmox"}, Present: true}},
		Health: []diff.HealthItem{{Health: model.Health{DeviceID: "dev_a", Kind: model.HealthPool, Name: "tank", Status: model.HealthOK, Full: &want, Source: "proxmox"}, Since: at, ReadAt: at}}}
	if _, err := s.SaveCycle(ctx, st, nil, nil); err != nil {
		t.Fatal(err)
	}
	got, err := s.LoadState(ctx)
	if err != nil || len(got.Health) != 1 || got.Health[0].Full == nil || *got.Health[0].Full != want {
		t.Fatalf("%+v %v", got.Health, err)
	}
}
