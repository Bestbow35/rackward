package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func TestAccountOnceOnly(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "p.db"), quiet())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	if _, err := s.Account(ctx); !errors.Is(err, ErrNotFound) {
		t.Fatalf("fresh DB: err = %v, want ErrNotFound", err)
	}
	if err := s.CreateAccount(ctx, Account{Username: "owner", PasswordHash: "h1"}); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateAccount(ctx, Account{Username: "intruder", PasswordHash: "h2"}); !errors.Is(err, ErrExists) {
		t.Fatalf("second create: err = %v, want ErrExists", err)
	}
	a, err := s.Account(ctx)
	if err != nil || a.Username != "owner" || a.PasswordHash != "h1" {
		t.Fatalf("account = %+v, %v", a, err)
	}
	next := Account{Username: "owner", PasswordHash: "h3", RecoveryHash: "r1", ReplacesConfig: "c1"}
	if err := s.UpdateAccount(ctx, next); err != nil {
		t.Fatal(err)
	}
	if a, _ := s.Account(ctx); a != next {
		t.Fatalf("after update: %+v", a)
	}
	if err := s.DeleteAccount(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteAccount(ctx); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete: %v", err)
	}
}

func TestAlertRules(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "p.db"), quiet())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	r := AlertRule{Name: "down", Kinds: []string{"service_down"}, Notify: []string{"phone"}, CooldownS: 600, Immediate: true}
	if err := s.SaveAlertRule(ctx, r); err != nil {
		t.Fatal(err)
	}
	r.Kinds = append(r.Kinds, "device_down")
	if err := s.SaveAlertRule(ctx, r); err != nil {
		t.Fatal(err)
	}
	rs, err := s.AlertRules(ctx)
	if err != nil || len(rs) != 1 || len(rs[0].Kinds) != 2 || !rs[0].Immediate || rs[0].CooldownS != 600 ||
		rs[0].Device == nil || len(rs[0].Device) != 0 {
		t.Fatalf("rules = %+v, %v", rs, err)
	}
	if err := s.DeleteAlertRule(ctx, "down"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteAlertRule(ctx, "down"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete: %v", err)
	}
}
