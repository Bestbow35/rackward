package diff

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/configs"
	"github.com/Bestbow35/rackward/internal/model"
)

// ConfigState is one device config's latest version (M20, decision 0035).
// The store keeps every version; the state holds the last one, with its
// content, so a change can say what it touched.
type ConfigState struct {
	Key      string
	DeviceID string
	Source   string
	Name     string
	Format   string
	Ext      string
	Hash     string
	Content  string
	Masked   int
	Since    time.Time // this version first read
	Checked  time.Time // last read
	// New: this cycle read a version the store doesn't have as the latest
	// yet; SaveCycle keeps it.
	New bool
}

// ConfigSubject is the event subject of a config.
func ConfigSubject(key string) string { return "config:" + key }

// configs tracks each config's latest version and raises config_changed
// when a fresh read differs from it. Never on first sight or the baseline.
// A config not read this cycle is kept while its device is in the inventory
// (a gone device keeps its last config: the one to restore a replacement
// from); one without a device, while its source still runs.
// Two sources that read the same config of a device (two nodes of one Proxmox
// cluster) are one config: the first keeps it for as long as it sees the
// device (decision 0135).
func (d *differ) configs(next *State, baseline bool) {
	prev := map[string]*ConfigState{}
	for i := range d.prev.Configs {
		prev[d.prev.Configs[i].Key] = &d.prev.Configs[i]
	}
	known := map[string]bool{}
	for i := range next.Devices {
		known[next.Devices[i].ID] = true
	}
	reader := map[[2]string]string{} // device, config name → the source it's read from
	for _, p := range d.prev.Configs {
		k := [2]string{p.DeviceID, p.Name}
		if x := d.next[p.DeviceID]; x != nil && reader[k] == "" && slices.Contains(x.Sources, p.Source) {
			reader[k] = p.Source
		}
	}
	seen := map[string]bool{}
	for _, c := range d.res.Configs {
		c.DeviceID = d.stable(c.DeviceID)
		if c.DeviceID != "" && !known[c.DeviceID] {
			continue
		}
		if k := [2]string{c.DeviceID, c.Name}; c.DeviceID != "" {
			if r := reader[k]; r != "" && r != c.Source {
				continue
			}
			reader[k] = c.Source
		}
		n := ConfigState{Key: c.Key(), DeviceID: c.DeviceID, Source: c.Source, Name: c.Name, Format: c.Format,
			Ext: c.Ext, Hash: configs.Hash(c.Content), Content: c.Content, Masked: c.Masked, Checked: d.o.Now}
		if seen[n.Key] {
			continue
		}
		seen[n.Key] = true
		p := prev[n.Key]
		switch {
		case p != nil && p.Hash == n.Hash:
			n.Since = p.Since
		default:
			n.Since, n.New = d.o.Now, true
			if p != nil && p.Hash != "" && !baseline {
				d.configChanged(p, &n)
			}
		}
		next.Configs = append(next.Configs, n)
	}
	for _, p := range d.prev.Configs {
		if seen[p.Key] {
			continue
		}
		if r := reader[[2]string{p.DeviceID, p.Name}]; p.DeviceID != "" && r != "" && r != p.Source {
			continue
		}
		_, ran := d.res.Collectors[p.Source]
		if (p.DeviceID != "" && known[p.DeviceID]) || (p.DeviceID == "" && (ran || d.o.Failed[p.Source])) {
			p.New = false
			next.Configs = append(next.Configs, p)
		}
	}
	slices.SortStableFunc(next.Configs, func(a, b ConfigState) int { return strings.Compare(a.Key, b.Key) })
}

func (d *differ) configChanged(p, n *ConfigState) {
	who := n.Source
	if dev := d.next[n.DeviceID]; dev != nil {
		who = label(&dev.Device)
	}
	es := configs.Lines(p.Content, n.Content)
	added, removed := configs.Stat(es)
	sections := configs.Sections(n.Format, p.Content, n.Content, es)
	what := fmt.Sprintf("%s: %s changed (%s)", who, n.Name, lineCount(added, removed))
	if len(sections) > 0 {
		shown := sections
		if len(shown) > 3 {
			shown = shown[:3]
		}
		what += ": " + strings.Join(shown, ", ")
		if len(sections) > 3 {
			what += fmt.Sprintf(" and %d more", len(sections)-3)
		}
	}
	d.emit(model.Event{Kind: model.EventConfigChanged, DeviceID: n.DeviceID, Subject: ConfigSubject(n.Key),
		Summary: what,
		Before:  map[string]any{"hash": p.Hash, "since": p.Since},
		After: map[string]any{"hash": n.Hash, "config": n.Key, "name": n.Name, "added": added, "removed": removed,
			"sections": sections}})
}

func lineCount(added, removed int) string {
	switch {
	case added > 0 && removed > 0:
		return fmt.Sprintf("+%d −%d lines", added, removed)
	case added > 0:
		return fmt.Sprintf("+%d line%s", added, plural(added))
	case removed > 0:
		return fmt.Sprintf("−%d line%s", removed, plural(removed))
	}
	return "whitespace"
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}
