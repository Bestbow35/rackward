package widgets

import (
	"context"
	"testing"
)

// TestAttentionSettings: a card saved before the settings existed lists
// everything; each can be switched off (decision 0114).
func TestAttentionSettings(t *testing.T) {
	d, ok := Get("attention")
	if !ok {
		t.Fatal("no attention widget")
	}
	for _, c := range []struct {
		set  map[string]string
		rows int
		want Attention
	}{
		{nil, 0, Attention{Max: 5, Stalled: true, AppMessages: true}},
		{map[string]string{"stalled": "true"}, 10, Attention{Max: 10, Stalled: true, AppMessages: true}},
		{map[string]string{"stalled": "false"}, 0, Attention{Max: 5, AppMessages: true}},
		{map[string]string{"app_messages": "off"}, 0, Attention{Max: 5, Stalled: true}},
	} {
		conf, err := (&Manager{}).conf(context.Background(), d, Config{Slug: "attention", Settings: c.set, ListLen: c.rows}, nil)
		if err != nil {
			t.Fatal(err)
		}
		v, err := d.Fields[0].Value(nil, conf)
		// As the engine hands it to the page: a type it doesn't know becomes nothing.
		if got := normalise(v, FAttention, conf, d); err != nil || got != c.want {
			t.Errorf("%v: %+v (%v), want %+v", c.set, got, err, c.want)
		}
	}
}
