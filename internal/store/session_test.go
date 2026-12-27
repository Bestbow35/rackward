package store

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestLoginSessions(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "p.db")
	s, err := Open(ctx, path, quiet())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	hashes := func() []string {
		t.Helper()
		got, err := s.LoginSessions(ctx, now)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, x := range got {
			out = append(out, x.Hash)
		}
		slices.Sort(out)
		return out
	}
	for i, h := range []string{"a", "b", "c", "old"} {
		exp := now.Add(time.Duration(i+1) * time.Hour)
		if h == "old" {
			exp = now // expires at now: gone
		}
		if err := s.SaveLoginSession(ctx, LoginSession{Hash: h, Cred: "c1", Expires: exp}); err != nil {
			t.Fatal(err)
		}
	}
	// Saving the same hash again replaces it.
	if err := s.SaveLoginSession(ctx, LoginSession{Hash: "a", Cred: "c2", Expires: now.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if got := hashes(); !slices.Equal(got, []string{"a", "b", "c"}) {
		t.Fatalf("sessions = %v", got)
	}

	// They outlive the store being closed and opened again (a restart).
	_ = s.Close()
	if s, err = Open(ctx, path, quiet()); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got, err := s.LoginSessions(ctx, now)
	if err != nil || len(got) != 3 {
		t.Fatalf("after reopening: %v, %v", got, err)
	}
	for _, x := range got {
		if x.Hash == "a" && (x.Cred != "c2" || !x.Expires.Equal(now.Add(time.Hour))) {
			t.Errorf("a = %+v", x)
		}
	}

	if err := s.DeleteLoginSessions(ctx, "b", "missing"); err != nil {
		t.Fatal(err)
	}
	if got := hashes(); !slices.Equal(got, []string{"a", "c"}) {
		t.Fatalf("after deleting b: %v", got)
	}
	if err := s.DeleteLoginSessionsExcept(ctx, 0, "c"); err != nil {
		t.Fatal(err)
	}
	if got := hashes(); !slices.Equal(got, []string{"c"}) {
		t.Fatalf("after keeping only c: %v", got)
	}
	if err := s.DeleteLoginSessionsExcept(ctx, 0, ""); err != nil {
		t.Fatal(err)
	}
	if got := hashes(); len(got) != 0 {
		t.Fatalf("after deleting all: %v", got)
	}
}
