package store

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
)

func TestHealthRoundTrip(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	now := time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)
	next, evs := diff.Diff(nil, labResult(t), diff.Options{Now: now, GoneAfter: 2})
	if _, err := s.SaveCycle(ctx, next, evs, nil); err != nil {
		t.Fatal(err)
	}
	got, err := s.LoadState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Health) != len(next.Health) || len(got.Health) == 0 {
		t.Fatalf("health items %d, saved %d", len(got.Health), len(next.Health))
	}
	for i := range next.Health {
		w, g := next.Health[i], got.Health[i]
		same := w.DeviceID == g.DeviceID && w.Key() == g.Key() && w.Status == g.Status && w.Source == g.Source &&
			reflect.DeepEqual(w.Reasons, g.Reasons) && reflect.DeepEqual(w.UsedPct, g.UsedPct) &&
			reflect.DeepEqual(w.LifeLeftPct, g.LifeLeftPct) && reflect.DeepEqual(w.TempC, g.TempC) &&
			w.Since.Equal(g.Since) && w.ReadAt.Equal(g.ReadAt) &&
			(w.LastScrub == nil) == (g.LastScrub == nil) && (w.LastScrub == nil || w.LastScrub.Equal(*g.LastScrub)) &&
			(w.LastSuccess == nil) == (g.LastSuccess == nil) && (w.LastSuccess == nil || w.LastSuccess.Equal(*g.LastSuccess))
		if !same {
			t.Errorf("round trip:\n got %+v\nwant %+v", g, w)
		}
	}

	// A degraded pool: stored with its reasons; the event keeps its subject.
	res := labResult(t)
	for i := range res.Health {
		if res.Health[i].Key() == "pool/rpool" {
			res.Health[i].Status, res.Health[i].Reasons = model.HealthDegraded, []string{"pool DEGRADED"}
		}
	}
	next2, evs2 := diff.Diff(got, res, diff.Options{Now: now.Add(15 * time.Minute), GoneAfter: 2})
	saved, err := s.SaveCycle(ctx, next2, evs2, nil)
	if err != nil || len(saved) != 1 || saved[0].Kind != model.EventHealthDegraded {
		t.Fatalf("saved %+v, %v", saved, err)
	}
	list, err := s.Events(ctx, EventQuery{Limit: 1})
	if err != nil || len(list) != 1 || list[0].Subject != saved[0].Subject || list[0].DeviceID == "" {
		t.Errorf("stored event %+v, %v", list, err)
	}
	var status, detail string
	if err := s.db.QueryRowContext(ctx, `SELECT status, detail FROM health WHERE name = 'rpool'`).Scan(&status, &detail); err != nil ||
		status != "degraded" || detail == "" {
		t.Errorf("row: %s %s %v", status, detail, err)
	}
}
