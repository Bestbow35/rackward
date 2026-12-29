package api

import "testing"

func TestProxyLabel(t *testing.T) {
	for in, want := range map[string]string{"kubernetes": "Kubernetes ingress", "caddy": "Caddy", "other": "other",
		"gateway:network/internal": "Gateway internal", "gateway:network/external,network/internal": "Gateway external + internal", "gateway:": "Gateway"} {
		if got := proxyLabel(in); got != want {
			t.Errorf("%s: %q, want %q", in, got, want)
		}
	}
}
