package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestTokens(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "p.db"), quiet())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	exp := now.Add(24 * time.Hour)

	id, err := s.CreateToken(ctx, APIToken{Name: "homepage", Hint: "wxyz", Scopes: []string{"read"}, Created: now, By: "admin", Expires: &exp}, "h1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateToken(ctx, APIToken{Name: "again", Scopes: []string{"read"}, Created: now}, "h1"); !errors.Is(err, ErrExists) {
		t.Fatalf("same hash twice: %v", err)
	}
	got, err := s.TokenByHash(ctx, "h1")
	if err != nil || got.ID != id || got.Name != "homepage" || got.Hint != "wxyz" || got.By != "admin" ||
		len(got.Scopes) != 1 || got.Scopes[0] != "read" || got.Expires == nil || !got.Expires.Equal(exp) || got.LastUsed != nil {
		t.Fatalf("token = %+v, %v", got, err)
	}
	if !got.Live(now) || got.Live(exp) {
		t.Fatal("live until it expires, not at or after")
	}
	for _, h := range []string{"", "nope"} {
		if _, err := s.TokenByHash(ctx, h); !errors.Is(err, ErrNoToken) || !errors.Is(err, ErrNotFound) {
			t.Fatalf("hash %q: %v", h, err)
		}
	}

	// A use is written at most once a minute.
	if err := s.TouchToken(ctx, id, now, "10.0.0.5"); err != nil {
		t.Fatal(err)
	}
	if err := s.TouchToken(ctx, id, now.Add(30*time.Second), "10.0.0.6"); err != nil {
		t.Fatal(err)
	}
	got, _ = s.TokenByHash(ctx, "h1")
	if got.LastUsed == nil || !got.LastUsed.Equal(now) || got.LastFrom != "10.0.0.5" {
		t.Fatalf("a second use inside a minute was written: %+v", got)
	}
	if err := s.TouchToken(ctx, id, now.Add(61*time.Second), "10.0.0.6"); err != nil {
		t.Fatal(err)
	}
	got, _ = s.TokenByHash(ctx, "h1")
	if got.LastFrom != "10.0.0.6" {
		t.Fatalf("a use after a minute was not written: %+v", got)
	}

	// Revoking stops it at once, keeps the first time, and an unknown ID is an error.
	if err := s.RevokeToken(ctx, id, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := s.RevokeToken(ctx, id, now.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	got, _ = s.TokenByHash(ctx, "h1")
	if got.Live(now) || got.Revoked == nil || !got.Revoked.Equal(now.Add(time.Hour)) {
		t.Fatalf("revoked = %+v", got)
	}
	if err := s.RevokeToken(ctx, 999, now); !errors.Is(err, ErrNoToken) {
		t.Fatalf("revoke unknown: %v", err)
	}
	list, err := s.Tokens(ctx)
	if err != nil || len(list) != 1 || list[0].ID != id {
		t.Fatalf("list = %+v, %v", list, err)
	}
}
