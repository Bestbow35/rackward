package widgets

import (
	"context"
	"errors"
	"slices"
	"sort"
	"strings"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
)

// StoreView is what Rackward already holds, for widgets that read it instead
// of calling the app (decision 0065: "values Rackward already holds are read
// from the store, with no call").
type StoreView interface {
	LoadState(ctx context.Context) (*diff.State, error)
}

// Store docs:
//   - store.guests: the source's VMs, LXCs and containers:
//     [{name, kind: vm|lxc|container, running, host}]
//   - store.pools: the source's pools, arrays and volumes:
//     [{name, status: ok|warning|critical|…, healthy, used_pct}]
const (
	DocGuests = "store.guests"
	DocPools  = "store.pools"
)

// storeDocs answers store docs for the borrowed source (Conf.Source).
func storeDocs(ctx context.Context, c *Conf, need []string) (Docs, error) {
	if c.Source == "" {
		return nil, errors.New("these fields come from what Rackward holds about a source: use one")
	}
	st, err := c.Store.LoadState(ctx)
	if err != nil {
		return nil, err
	}
	from := func(sources []string, source string) bool {
		return source == c.Source || slices.Contains(sources, c.Source)
	}
	names := map[string]string{}
	for _, d := range st.Devices {
		names[d.ID] = d.Name
	}
	out := Docs{}
	for _, n := range need {
		switch n {
		case DocGuests:
			var gs []any
			for _, d := range st.Devices {
				if !d.Present || d.GuestKind == "" || !from(d.Sources, d.Source) {
					continue
				}
				kind := string(d.GuestKind)
				switch d.GuestKind {
				case model.GuestVM:
					kind = "vm"
				case model.GuestLXC:
					kind = "lxc"
				case model.GuestContainer, model.GuestApp:
					kind = "container"
				}
				gs = append(gs, map[string]any{"name": d.Name, "kind": kind, "running": d.Status == model.StatusUp,
					"host": names[d.ParentID]})
			}
			sort.Slice(gs, func(i, j int) bool {
				return gs[i].(map[string]any)["name"].(string) < gs[j].(map[string]any)["name"].(string)
			})
			if gs == nil {
				gs = []any{}
			}
			out[n] = gs
		case DocPools:
			var ps []any
			for _, h := range st.Health {
				if h.Kind != model.HealthPool || !from(nil, h.Source) {
					continue
				}
				p := map[string]any{"name": h.Name, "status": string(h.Status),
					"healthy": h.Status == model.HealthOK}
				if h.UsedPct != nil {
					p["used_pct"] = *h.UsedPct
				}
				ps = append(ps, p)
			}
			for _, a := range st.Storage {
				if a.Source != c.Source || (a.Kind != model.AreaVolume && a.Kind != model.AreaArray && a.Kind != model.AreaPool) {
					continue
				}
				p := map[string]any{"name": a.Name, "status": "ok", "healthy": true}
				if a.Used+a.Available > 0 {
					p["used_pct"] = pct(float64(a.Used), float64(a.Used+a.Available))
				}
				ps = append(ps, p)
			}
			sort.Slice(ps, func(i, j int) bool {
				return strings.ToLower(ps[i].(map[string]any)["name"].(string)) <
					strings.ToLower(ps[j].(map[string]any)["name"].(string))
			})
			if ps == nil {
				ps = []any{}
			}
			out[n] = ps
		default:
			return nil, errors.New("unknown store doc " + n)
		}
	}
	return out, nil
}

// guestsRunning is a field value "running / total" of one guest kind.
func guestsRunning(kind string) func(Docs, *Conf) (any, error) {
	return func(d Docs, _ *Conf) (any, error) {
		a, err := list(d, DocGuests, "")
		if err != nil {
			return nil, err
		}
		run, all := 0, 0
		for _, g := range objs(a) {
			if str(g, "kind") != kind {
				continue
			}
			all++
			if truthy(g["running"]) {
				run++
			}
		}
		return itoa(run) + " / " + itoa(all), nil
	}
}

// poolList is a list field of the store's pools.
func poolList(d Docs, _ *Conf) (any, error) {
	a, err := list(d, DocPools, "")
	if err != nil {
		return nil, err
	}
	var items []Item
	for _, p := range objs(a) {
		it := Item{Title: str(p, "name"), Sub: str(p, "status")}
		if f, ok := num(p["used_pct"]); ok {
			it.Progress = &f
		}
		items = append(items, it)
	}
	if items == nil {
		items = []Item{}
	}
	return items, nil
}
