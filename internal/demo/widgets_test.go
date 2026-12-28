package demo

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/Bestbow35/rackward/internal/widgets"
)

// TestDemoWidgetAnswers: the demo's answers are the synthetic fixtures.
func TestDemoWidgetAnswers(t *testing.T) {
	for _, slug := range WidgetSlugs() {
		want, err := os.ReadFile(filepath.Join("../../testdata/widgets", slug, "answers.json"))
		if err != nil {
			t.Fatal(err)
		}
		got, _ := widgetAnswers.ReadFile("widgets/" + slug + ".json")
		if !bytes.Equal(got, want) {
			t.Errorf("%s: internal/demo/widgets/%s.json differs from testdata/widgets/%s/answers.json", slug, slug, slug)
		}
	}
}

// TestDemoWidgetsRead: every demo widget reads values in process.
func TestDemoWidgetsRead(t *testing.T) {
	l := New(nil)
	for _, slug := range WidgetSlugs() {
		d, ok := widgets.Get(slug)
		if !ok {
			t.Fatalf("%s: no such widget", slug)
		}
		conf := &widgets.Conf{URL: "http://" + guestURL(t, slug), Inputs: map[string]string{}}
		for _, in := range d.Inputs {
			if in.Default != "" {
				conf.Inputs[in.Name] = in.Default
			}
			if in.Secret {
				conf.Inputs[in.Name] = "demo"
			}
		}
		for k, v := range widgetSettings[slug] {
			conf.Inputs[k] = v
		}
		c, err := widgets.NewClient(d, conf, nil, l.WidgetTransport(slug))
		if err != nil {
			t.Fatal(err)
		}
		vals, err := c.Read(context.Background(), nil, nil)
		if err != nil {
			t.Errorf("%s: %v", slug, err)
			continue
		}
		good := 0
		for _, v := range vals {
			if v.Error == "" {
				good++
			}
		}
		if good == 0 {
			t.Errorf("%s: no values: %+v", slug, vals)
		}
	}
}

// guestURL is host:port of the demo guest serving an app's widget.
func guestURL(t *testing.T, slug string) string {
	t.Helper()
	name := map[string]string{"pihole": "dns-01", "npm": "proxy-01", "plex": "media-01", "tautulli": "media-01", "openwrt": "openwrt-01", "bookstack": "wiki-01"}[slug]
	if name == "" {
		name = slug
	}
	for k := range pages {
		if len(k) > len(name) && k[:len(name)+1] == name+":" {
			for _, g := range guests {
				if g.name == name {
					return g.ip + k[len(name):]
				}
			}
		}
	}
	t.Fatalf("%s: no demo page", slug)
	return ""
}
