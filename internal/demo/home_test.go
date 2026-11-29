package demo_test

import (
	"context"
	"testing"

	"github.com/Bestbow35/rackward/internal/demo"
	"github.com/Bestbow35/rackward/internal/home"
)

// The demo's web apps are recognised like real ones (M10).
func TestDemoStartPage(t *testing.T) {
	l := demo.New(nil)
	for target, want := range map[string]string{
		"http://10.10.1.15:3000/":  "grafana",
		"https://10.10.1.12:443/":  "nginx-proxy-manager",
		"http://10.10.1.13:32400/": "plex",
		"http://10.10.1.21:8123/":  "home-assistant",
		"http://10.10.1.14:8000/":  "bookstack",
	} {
		p, _, err := l.Read(context.Background(), target, false)
		if err != nil {
			t.Fatalf("%s: %v", target, err)
		}
		if a := home.Identify(p); a == nil || a.Slug != want {
			t.Errorf("%s: got %v, want %s", target, a, want)
		}
	}
	if _, _, err := l.Read(context.Background(), "http://10.10.1.99:80/", false); err == nil {
		t.Error("an address nothing answers on should fail")
	}
}
