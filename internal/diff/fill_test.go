package diff

import (
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/correlate"
	"github.com/Bestbow35/rackward/internal/health"
	"github.com/Bestbow35/rackward/internal/model"
)

// fillWorld is one server with one storage, read once a day.
type fillWorld struct {
	t      *testing.T
	state  *State
	now    time.Time
	within time.Duration
	days   map[string][]model.StorageDay
}

func (w *fillWorld) read(pct float64, history ...model.StorageDay) (*HealthItem, []model.Event) {
	w.t.Helper()
	dev := model.Device{ID: "c1", Kind: model.KindServer, Name: "pve-01", Serial: "S1", Status: model.StatusUp, Source: "proxmox"}
	res := &correlate.Result{Devices: []model.Device{dev}, HealthRead: []string{"c1|proxmox"}, StorageDays: history,
		Health: []model.Health{{DeviceID: "c1", Kind: model.HealthStorage, Name: "backups", Status: model.HealthOK, UsedPct: &pct, Source: "proxmox"}}}
	next, evs := Diff(w.state, res, Options{Now: w.now, GoneAfter: 2, Fill: w.days, FullWithin: w.within})
	w.state = next
	h := healthItem(w.t, next, "storage/backups")
	if h == nil {
		w.t.Fatalf("no health item: %+v", next.Health)
	}
	d, _ := h.StorageDay(w.now)
	w.days[d.Key()] = append(w.days[d.Key()], d)
	w.now = w.now.Add(24 * time.Hour)
	return h, evs
}

func newFillWorld(t *testing.T) *fillWorld {
	return &fillWorld{t: t, now: time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC), within: 30 * 24 * time.Hour, days: map[string][]model.StorageDay{}}
}

func TestFillWarnsOnce(t *testing.T) {
	w := newFillWorld(t)
	var h *HealthItem
	var warned []model.Event
	since := time.Time{}
	for i := range 30 { // 1.5 points a day from 40 %: 30 days are left from 55 % on
		var evs []model.Event
		h, evs = w.read(40 + 1.5*float64(i))
		for _, e := range evs {
			if e.Kind == model.EventHealthWarning {
				warned, since = append(warned, e), h.Since
			}
		}
		if i < 7 && h.Full != nil {
			t.Fatalf("day %d: a forecast from %d readings", i, i+1)
		}
	}
	if h.Status != model.HealthWarning || h.Full == nil || len(h.Reasons) != 1 || !health.IsFullIn(h.Reasons[0]) {
		t.Fatalf("%+v", h)
	}
	if len(warned) != 1 || !strings.Contains(warned[0].Summary, "storage backups needs a look: full in about") {
		t.Fatalf("one message, not one a day: %+v", warned)
	}
	if !h.Since.Equal(since) {
		t.Errorf("since %s, want %s: it has been a warning all along", h.Since, since)
	}

	// Growing slower: it stays until the date is 1.5 times as far away, then clears.
	cleared := 0
	for range 25 {
		var evs []model.Event
		h, evs = w.read(*h.UsedPct)
		for _, e := range evs {
			if e.Kind == model.EventHealthOK {
				cleared++
			}
		}
		if left := h.Full; left != nil && h.Status == model.HealthOK && left.FullAt.Sub(h.ReadAt) <= 45*24*time.Hour {
			t.Fatalf("cleared with %s left", left.FullAt.Sub(h.ReadAt))
		}
	}
	if cleared != 1 || h.Status != model.HealthOK {
		t.Errorf("cleared %d times, now %s", cleared, h.Status)
	}
}

func TestFillFromHistoryAndOff(t *testing.T) {
	history := func(now time.Time) (out []model.StorageDay) {
		for ago := 30; ago > 0; ago-- {
			out = append(out, model.StorageDay{DeviceID: "c1", Kind: model.HealthStorage, Name: "backups",
				Day: now.Truncate(24*time.Hour).AddDate(0, 0, -ago), UsedPct: 64 - 1.5*float64(ago)})
		}
		return out
	}
	w := newFillWorld(t)
	h, _ := w.read(64, history(w.now)...)
	if h.Status != model.HealthWarning || h.Full == nil || h.Reasons[0] != "full in about 3 weeks" {
		t.Errorf("a source's own month counts on the first day: %+v", h)
	}
	if len(w.state.StorageDays) != 30 || w.state.StorageDays[0].DeviceID != h.DeviceID {
		t.Errorf("handed to the store: %d", len(w.state.StorageDays))
	}

	w = newFillWorld(t)
	w.within = 0 // never warn; the date still shows
	if h, _ = w.read(64, history(w.now)...); h.Status != model.HealthOK || h.Full == nil || len(h.Reasons) != 0 {
		t.Errorf("full_within 0: %+v", h)
	}
}

// A source that doesn't answer changes nothing.
func TestFillKeptWhenNotRead(t *testing.T) {
	w := newFillWorld(t)
	var h *HealthItem
	for i := range 20 {
		h, _ = w.read(40 + 2*float64(i))
	}
	want := *h.Full

	// Nor does a moment in which the stored days can't be read.
	days := w.days
	w.days = nil
	pct := *h.UsedPct
	again := &correlate.Result{Devices: []model.Device{{ID: "c1", Kind: model.KindServer, Name: "pve-01", Serial: "S1", Status: model.StatusUp, Source: "proxmox"}},
		HealthRead: []string{"c1|proxmox"}, Health: []model.Health{{DeviceID: "c1", Kind: model.HealthStorage, Name: "backups", Status: model.HealthOK, UsedPct: &pct, Source: "proxmox"}}}
	st, quiet := Diff(w.state, again, Options{Now: w.now, GoneAfter: 2, FullWithin: w.within})
	if h = healthItem(t, st, "storage/backups"); h.Full == nil || *h.Full != want || h.Status != model.HealthWarning || len(quiet) != 0 {
		t.Errorf("days not readable: %+v %+v", h, quiet)
	}
	w.days = days

	res := &correlate.Result{Devices: []model.Device{{ID: "c1", Kind: model.KindServer, Name: "pve-01", Serial: "S1", Status: model.StatusUp, Source: "proxmox"}}}
	next, evs := Diff(w.state, res, Options{Now: w.now.Add(240 * time.Hour), GoneAfter: 2, FullWithin: w.within})
	if h = healthItem(t, next, "storage/backups"); h == nil || h.Full == nil || *h.Full != want || h.Status != model.HealthWarning || len(evs) != 0 {
		t.Errorf("%+v %+v", h, evs)
	}
}
