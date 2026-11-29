package api

import (
	"context"
	"sync"
	"testing"

	"github.com/Bestbow35/rackward/internal/store"
)

type memAccounts struct {
	mu sync.Mutex
	a  *store.Account
}

func (m *memAccounts) Account(context.Context) (store.Account, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.a == nil {
		return store.Account{}, store.ErrNotFound
	}
	return *m.a, nil
}

func (m *memAccounts) CreateAccount(_ context.Context, a store.Account) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.a != nil {
		return store.ErrExists
	}
	m.a = &a
	return nil
}

func (m *memAccounts) UpdateAccount(_ context.Context, a store.Account) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.a == nil {
		return store.ErrNotFound
	}
	m.a = &a
	return nil
}

// First run (decision 0027): no account → setup; the first visitor creates it
// and is logged in; nobody can create a second one; login takes the username.
func TestFirstRunAccount(t *testing.T) {
	st, _ := labStore(t)
	accts := &memAccounts{}
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthPassword, Accounts: accts}})
	c := jarClient(t)

	_, body := do(t, c, "GET", srv.URL+"/api/session", "")
	if s := decode[sessionInfo](t, body); !s.Setup || s.Authenticated {
		t.Fatalf("fresh install session: %+v", s)
	}
	if resp, _ := do(t, c, "GET", srv.URL+"/api/topology", ""); resp.StatusCode != 401 {
		t.Fatalf("topology before setup: %d", resp.StatusCode)
	}
	if resp, _ := do(t, c, "POST", srv.URL+"/api/login", `{"username":"x","password":"whatever1"}`); resp.StatusCode != 409 {
		t.Errorf("login before setup: %d, want 409", resp.StatusCode)
	}
	for _, bad := range []string{
		`{"username":"owner","password":"short"}`,
		`{"username":"","password":"correct horse"}`,
		`{"username":"owner","password":"correct horse","confirm":"other horse"}`,
	} {
		if resp, _ := do(t, c, "POST", srv.URL+"/api/setup", bad); resp.StatusCode != 400 {
			t.Errorf("setup %s: %d, want 400", bad, resp.StatusCode)
		}
	}
	resp, body := do(t, c, "POST", srv.URL+"/api/setup", `{"username":"owner","password":"correct horse","confirm":"correct horse"}`)
	if resp.StatusCode != 200 {
		t.Fatalf("setup: %d %s", resp.StatusCode, body)
	}
	if resp, _ := do(t, c, "GET", srv.URL+"/api/topology", ""); resp.StatusCode != 200 {
		t.Errorf("setup must log in: topology %d", resp.StatusCode)
	}
	_, body = do(t, c, "GET", srv.URL+"/api/session", "")
	if s := decode[sessionInfo](t, body); s.User != "owner" || s.Account != "app" || s.Setup {
		t.Errorf("session after setup: %+v", s)
	}
	other := jarClient(t)
	if resp, _ := do(t, other, "POST", srv.URL+"/api/setup", `{"username":"intruder","password":"correct horse"}`); resp.StatusCode != 409 {
		t.Errorf("second setup: %d, want 409", resp.StatusCode)
	}
	if resp, _ := do(t, other, "POST", srv.URL+"/api/login", `{"username":"intruder","password":"correct horse"}`); resp.StatusCode != 401 {
		t.Errorf("wrong username: %d", resp.StatusCode)
	}
	if resp, _ := do(t, other, "POST", srv.URL+"/api/login", `{"username":"Owner","password":"correct horse"}`); resp.StatusCode != 200 {
		t.Errorf("login (username case-insensitive): %d", resp.StatusCode)
	}

	// Change the password: wrong current refused; then other browsers are logged out.
	if resp, _ := do(t, c, "POST", srv.URL+"/api/account/password", `{"current":"nope","password":"new password 1"}`); resp.StatusCode != 403 {
		t.Errorf("wrong current password: %d", resp.StatusCode)
	}
	if resp, body := do(t, c, "POST", srv.URL+"/api/account/password", `{"current":"correct horse","password":"new password 1","confirm":"new password 1"}`); resp.StatusCode != 200 {
		t.Fatalf("change password: %d %s", resp.StatusCode, body)
	}
	if resp, _ := do(t, c, "GET", srv.URL+"/api/topology", ""); resp.StatusCode != 200 {
		t.Errorf("this browser stays logged in: %d", resp.StatusCode)
	}
	if resp, _ := do(t, other, "GET", srv.URL+"/api/topology", ""); resp.StatusCode != 401 {
		t.Errorf("other browser must be logged out: %d", resp.StatusCode)
	}
	if resp, _ := do(t, other, "POST", srv.URL+"/api/login", `{"username":"owner","password":"new password 1"}`); resp.StatusCode != 200 {
		t.Errorf("login with the new password: %d", resp.StatusCode)
	}
}

// A hash in the config is the account "admin"; setup is off and the password
// can't be changed in the app.
func TestConfigPasswordAccount(t *testing.T) {
	hash := []byte("$2a$04$Ez6nB5lDJ4B3m4y1o0wQxOQ0p7m5i7s1j3Gx1nXnHh2wQ0YqVd6mK")
	srv := apiServer(t, Deps{Auth: AuthConfig{Mode: AuthPassword, PasswordHash: hash, Accounts: &memAccounts{}}})
	_, body := do(t, nil, "GET", srv.URL+"/api/session", "")
	if s := decode[sessionInfo](t, body); s.Setup {
		t.Errorf("config hash: no setup, got %+v", s)
	}
	if resp, _ := do(t, nil, "POST", srv.URL+"/api/setup", `{"username":"x","password":"correct horse"}`); resp.StatusCode != 409 {
		t.Errorf("setup with a config hash: %d, want 409", resp.StatusCode)
	}
}
