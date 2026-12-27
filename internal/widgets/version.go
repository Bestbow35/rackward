package widgets

import (
	"cmp"
	"context"
	"slices"

	"github.com/Bestbow35/rackward/internal/store"
)

// versionAt reads "version" from a JSON answer.
func versionAt(path string) func(context.Context, *Client, *Conf) (string, error) {
	return func(ctx context.Context, c *Client, _ *Conf) (string, error) {
		v, err := c.GetJSON(ctx, path, nil)
		if err != nil {
			return "", err
		}
		m, _ := v.(map[string]any)
		s, _ := m["version"].(string)
		return s, nil
	}
}

// VersionApps are the home app slugs whose widget can read their version.
func (m *Manager) VersionApps() map[string]bool {
	out := map[string]bool{}
	for _, d := range All() {
		if d.Version != nil {
			for _, a := range d.Apps {
				out[a] = true
			}
		}
	}
	return out
}

// AppVersion reads an app's version with the login of the widget on its card
// (decision 0147). found is false when the card has none.
func (m *Manager) AppVersion(ctx context.Context, card, app string) (version string, found bool, err error) {
	ws, err := m.Store.HomeWidgets(ctx)
	if err != nil {
		return "", false, err
	}
	slices.SortFunc(ws, func(a, b store.HomeWidget) int { return cmp.Compare(a.ID, b.ID) })
	for _, w := range ws {
		d, ok := Get(w.Slug)
		if !ok || w.TileKey != card || d.Version == nil || !slices.Contains(d.Apps, app) {
			continue
		}
		plain, err := m.plainSecrets(&w, nil)
		if err != nil {
			return "", true, err
		}
		conf, err := m.conf(ctx, d, m.config(w), plain)
		if err != nil {
			return "", true, err
		}
		cl, err := m.client(w.ID, d, conf)
		if err != nil {
			return "", true, err
		}
		v, err := d.Version(ctx, cl, conf)
		return v, true, err
	}
	return "", false, nil
}
