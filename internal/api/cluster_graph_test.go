package api

import "testing"

func TestClassifyWorkload(t *testing.T) {
	cases := []struct {
		ns, name string
		kind     string
		layer    int
		sys      bool
	}{
		{"kube-system", "coredns", "infra", 2, true},
		{"default", "postgres-cluster", "db", 2, false},
		{"apps", "redis", "cache", 2, false},
		{"mailpit", "mailpit", "mail", 2, false},
		{"monitoring", "prometheus", "observability", 2, false},
		{"apps", "web-frontend", "app", 1, false},
	}
	for _, tc := range cases {
		k, l, s := classifyWorkload(tc.ns, tc.name)
		if k != tc.kind || l != tc.layer || s != tc.sys {
			t.Errorf("classifyWorkload(%q,%q) = (%q,%d,%v), want (%q,%d,%v)", tc.ns, tc.name, k, l, s, tc.kind, tc.layer, tc.sys)
		}
	}
}

func TestInferProtocol(t *testing.T) {
	if got := inferProtocol("mailpit", "SMTP_HOST"); got != "smtp" {
		t.Errorf("want smtp, got %q", got)
	}
	if got := inferProtocol("postgres-cluster-rw", "DATABASE_URL"); got != "postgres" {
		t.Errorf("want postgres, got %q", got)
	}
	if got := inferProtocol("api-backend", "API_URL"); got != "http" {
		t.Errorf("want http, got %q", got)
	}
}
