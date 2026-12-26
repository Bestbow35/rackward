package config

import (
	"strings"
	"testing"
)

func TestSameServer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"https://10.0.0.1", "https://10.0.0.1:443/admin", true},
		{"http://NAS.lan:8080", "http://nas.lan:8080/x", true},
		{"http://10.0.0.1", "https://10.0.0.1", false},
		{"http://10.0.0.1:8080", "http://10.0.0.1:8081", false},
		{"http://10.0.0.1", "http://10.0.0.1@evil.example", false},
		{"10.0.0.3", "10.0.0.3", true},
		{"10.0.0.3", "10.0.0.4", false},
		{"", "http://10.0.0.1", false},
		{"http://[::1", "http://[::2", false},
	} {
		if got := SameServer(c.a, c.b); got != c.want {
			t.Errorf("SameServer(%q, %q) = %v", c.a, c.b, got)
		}
	}
}

func TestLoginInAnAddress(t *testing.T) {
	if !HasLogin("http://bob:pw@10.0.0.1") || HasLogin("http://10.0.0.1/@x") || HasLogin("10.0.0.3:161") {
		t.Error("HasLogin")
	}
	if got := HideLogin("http://bob:hunter2@10.0.0.1/x"); strings.Contains(got, "hunter2") || !strings.Contains(got, "10.0.0.1/x") {
		t.Errorf("HideLogin = %q", got)
	}
	if got := HideLogin("10.0.0.3:161"); got != "10.0.0.3:161" {
		t.Errorf("HideLogin = %q", got)
	}
	// In config.yaml it still works, with a warning that doesn't repeat it.
	cfg := "collectors:\n  proxmox:\n    - {name: a, enabled: true, url: 'https://bob:hunter2@10.0.0.10:8006', token_id: 'a@pve!x', token_secret: s}\n"
	w := strings.Join(mustParse(t, cfg, nil).Warnings, "\n")
	if !strings.Contains(w, "carries a login") || strings.Contains(w, "hunter2") {
		t.Errorf("warnings: %s", w)
	}
}
