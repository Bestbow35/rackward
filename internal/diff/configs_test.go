package diff

import (
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

func configSnaps(content string, read bool) map[string]*collector.Snapshot {
	s := collector.NewSnapshot("sw", "swos")
	s.Devices = []model.Device{{Key: "self", Kind: model.KindSwitch, Name: "sw-core-01", Serial: "S1",
		MACs: []string{"02:00:00:00:03:01"}, Status: model.StatusUp, Source: "swos"}}
	if read {
		s.Configs = []model.ConfigFile{{DeviceKey: "self", Source: "sw", Name: "SwitchOS backup", Format: "ini",
			Ext: ".txt", Content: content}}
	}
	return map[string]*collector.Snapshot{"sw": s}
}

func TestConfigChanged(t *testing.T) {
	w := newWorld(t)
	v1 := "[link.b]\nnm Port1 = 'uplink'\nnm Port2 = ''\n[sys.b]\nid = 'sw-core-01'\n"
	want(t, w.cycle(configSnaps(v1, true)), model.EventBaseline)
	if len(w.state.Configs) != 1 || !w.state.Configs[0].New || w.state.Configs[0].DeviceID == "" {
		t.Fatalf("configs %+v", w.state.Configs)
	}
	since := w.state.Configs[0].Since

	// Same content: no event, not new, since kept.
	want(t, w.cycle(configSnaps(v1, true)))
	if c := w.state.Configs[0]; c.New || c.Since != since {
		t.Errorf("unchanged: %+v", c)
	}

	// Not read this time (the part failed): kept, no event.
	want(t, w.cycle(configSnaps("", false)))
	if len(w.state.Configs) != 1 || w.state.Configs[0].Content != v1 {
		t.Errorf("not kept: %+v", w.state.Configs)
	}

	// A port renamed by hand: one config_changed naming the section.
	v2 := strings.Replace(v1, "nm Port2 = ''", "nm Port2 = 'nas'", 1)
	evs := w.cycle(configSnaps(v2, true))
	want(t, evs, model.EventConfigChanged)
	e := evs[0]
	if e.Summary != "sw-core-01: SwitchOS backup changed (+1 −1 lines): link.b" || e.DeviceID == "" ||
		!strings.HasPrefix(e.Subject, "config:sw|") || e.Before["hash"] == e.After["hash"] || e.After["added"] != 1 {
		t.Errorf("event %+v", e)
	}
	if c := w.state.Configs[0]; !c.New || c.Content != v2 {
		t.Errorf("state %+v", c)
	}

	// The device is gone: its last config stays (the one to restore a
	// replacement from), as long as the device is in the inventory.
	for range 3 {
		w.cycle(map[string]*collector.Snapshot{"sw": collector.NewSnapshot("sw", "swos")})
	}
	if len(w.state.Configs) != 1 || w.state.Configs[0].Content != v2 {
		t.Errorf("config of a gone device: %+v", w.state.Configs)
	}
}

// Two nodes of one Proxmox cluster both read a guest's config: it is kept once,
// from the same one every time (decision 0135).
func TestConfigReadTwice(t *testing.T) {
	w := newWorld(t)
	both := func(content string, names ...string) map[string]*collector.Snapshot {
		out := map[string]*collector.Snapshot{}
		for _, n := range names {
			s := configSnaps(content, true)["sw"]
			s.Collector, s.Configs[0].Source = n, n
			out[n] = s
		}
		return out
	}
	source := func(want string) {
		t.Helper()
		if len(w.state.Configs) != 1 || w.state.Configs[0].Source != want {
			t.Fatalf("configs %+v, want one from %s", w.state.Configs, want)
		}
	}
	w.cycle(both("a = 1\n", "pve-a", "pve-b"))
	source("pve-a")
	want(t, w.cycle(both("a = 2\n", "pve-a", "pve-b")), model.EventConfigChanged)
	source("pve-a")
}
