package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/faceplate"
)

func TestFaceplateOverrideRoundTrip(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	now := time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)
	next, evs := diff.Diff(nil, labResult(t), diff.Options{Now: now, GoneAfter: 2})
	if _, err := s.SaveCycle(ctx, next, evs, nil); err != nil {
		t.Fatal(err)
	}
	id := next.Devices[0].ID
	if o, err := s.FaceplateOverride(ctx, id); err != nil || o != nil {
		t.Fatalf("none yet: %+v %v", o, err)
	}
	l := &faceplate.Layout{Model: "X", Groups: []faceplate.Group{{Type: "sfp+", Count: 4, Rows: 2,
		NamePatterns: map[string]string{"swos": "SFP{n}"}}}}
	if err := s.SaveFaceplateOverride(ctx, faceplate.Override{DeviceID: id, Model: "some-slug", Layout: l}); err != nil {
		t.Fatal(err)
	}
	o, err := s.FaceplateOverride(ctx, id)
	if err != nil || o == nil || o.Model != "some-slug" || o.Layout == nil || o.Layout.Groups[0].Order != "odd-top" ||
		o.Layout.Groups[0].NamePatterns["swos"] != "SFP{n}" || o.UpdatedAt.IsZero() {
		t.Fatalf("round trip: %+v %v", o, err)
	}
	if err := s.SaveFaceplateOverride(ctx, faceplate.Override{DeviceID: "dev_nope", Model: "x"}); !errors.Is(err, ErrNoDevice) {
		t.Errorf("unknown device: %v", err)
	}
	// A discovery cycle never touches it.
	next2, evs2 := diff.Diff(next, labResult(t), diff.Options{Now: now.Add(time.Minute), GoneAfter: 2})
	if _, err := s.SaveCycle(ctx, next2, evs2, nil); err != nil {
		t.Fatal(err)
	}
	if o, _ := s.FaceplateOverride(ctx, id); o == nil || o.Model != "some-slug" {
		t.Errorf("override lost after a cycle: %+v", o)
	}
	// Empty override = delete.
	if err := s.SaveFaceplateOverride(ctx, faceplate.Override{DeviceID: id}); err != nil {
		t.Fatal(err)
	}
	if o, _ := s.FaceplateOverride(ctx, id); o != nil {
		t.Errorf("not deleted: %+v", o)
	}
}

func TestDevicetypeCache(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	at := time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)
	if _, _, ok, err := s.CacheGet(ctx, "k"); ok || err != nil {
		t.Fatalf("empty cache: %v %v", ok, err)
	}
	if err := s.CachePut(ctx, "k", []byte(`{"a":1}`), at); err != nil {
		t.Fatal(err)
	}
	if err := s.CachePut(ctx, "k", []byte(`null`), at.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	b, got, ok, err := s.CacheGet(ctx, "k")
	if err != nil || !ok || string(b) != "null" || !got.Equal(at.Add(time.Hour)) {
		t.Errorf("cache: %s %v %v %v", b, got, ok, err)
	}
	if err := s.CachePut(ctx, "bad", []byte(`{`), at); err == nil {
		t.Error("non-JSON data must be refused")
	}
}
