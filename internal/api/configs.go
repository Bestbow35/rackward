package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/configs"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// ConfigData is what the config pages need from the store (M20, decision
// 0035).
type ConfigData interface {
	Configs(ctx context.Context, deviceID string) ([]store.Config, error)
	Config(ctx context.Context, key string) (store.Config, error)
	ConfigVersions(ctx context.Context, key string) ([]store.ConfigVersion, error)
	ConfigText(ctx context.Context, key, hash string) (string, error)
}

func (s *server) configData(w http.ResponseWriter) (ConfigData, bool) {
	c, ok := s.data.(ConfigData)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "config history is not available")
	}
	return c, ok
}

// ConfigDTO is one config in a list, with its device's name.
type ConfigDTO struct {
	store.Config
	DeviceName string `json:"device_name,omitempty"`
	DeviceKind string `json:"device_kind,omitempty"`
}

// ConfigsReport is the Configs page (or a device's configs).
type ConfigsReport struct {
	Configs []ConfigDTO   `json:"configs"`
	Recent  []model.Event `json:"recent"` // the latest config_changed events
}

// GET /api/configs[?device=]
func (s *server) configsPage(w http.ResponseWriter, r *http.Request) {
	cd, ok := s.configData(w)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	dev := r.URL.Query().Get("device")
	list, err := cd.Configs(ctx, dev)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the configs")
		return
	}
	st, err := s.data.LoadState(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the inventory")
		return
	}
	rep := ConfigsReport{Configs: withNames(st, list), Recent: []model.Event{}}
	q := store.EventQuery{Kinds: []string{string(model.EventConfigChanged)}, Limit: 50, DeviceID: dev}
	if evs, err := s.data.Events(ctx, q); err == nil && evs != nil {
		rep.Recent = evs
	}
	writeJSON(w, http.StatusOK, rep)
}

// withNames adds each config's device name and sorts by it.
func withNames(st *diff.State, list []store.Config) []ConfigDTO {
	names := map[string][2]string{}
	for _, d := range st.Devices {
		n := d.Name
		if n == "" {
			n = d.ID
		}
		names[d.ID] = [2]string{n, string(d.Kind)}
	}
	out := make([]ConfigDTO, 0, len(list))
	for _, c := range list {
		n := names[c.DeviceID]
		out = append(out, ConfigDTO{Config: c, DeviceName: n[0], DeviceKind: n[1]})
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := strings.ToLower(out[i].DeviceName), strings.ToLower(out[j].DeviceName)
		if a != b {
			return a < b
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// GET /api/configs/versions?key=
func (s *server) configVersions(w http.ResponseWriter, r *http.Request) {
	cd, ok := s.configData(w)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	key := r.URL.Query().Get("key")
	c, err := cd.Config(ctx, key)
	if errors.Is(err, store.ErrNoConfig) {
		writeError(w, http.StatusNotFound, "no such config")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the config")
		return
	}
	vs, err := cd.ConfigVersions(ctx, key)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the versions")
		return
	}
	dto := ConfigDTO{Config: c}
	if st, err := s.data.LoadState(ctx); err == nil {
		dto = withNames(st, []store.Config{c})[0]
	}
	writeJSON(w, http.StatusOK, map[string]any{"config": dto, "versions": vs})
}

// ConfigDiff is two versions side by side.
type ConfigDiff struct {
	From     string        `json:"from"` // "" = the first version: everything added
	To       string        `json:"to"`
	Added    int           `json:"added"`
	Removed  int           `json:"removed"`
	Sections []string      `json:"sections"`
	Rows     []configs.Row `json:"rows"`
}

// GET /api/configs/diff?key=&to=<hash>[&from=<hash>][&context=N|all]
// Without from, the version before to (none: to's whole text, added).
func (s *server) configDiff(w http.ResponseWriter, r *http.Request) {
	cd, ok := s.configData(w)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	q := r.URL.Query()
	key, to, from := q.Get("key"), q.Get("to"), q.Get("from")
	c, err := cd.Config(ctx, key)
	if err != nil {
		writeError(w, http.StatusNotFound, "no such config")
		return
	}
	if to == "" {
		to = c.Hash
	}
	if _, ok := q["from"]; !ok {
		vs, err := cd.ConfigVersions(ctx, key)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not load the versions")
			return
		}
		for i, v := range vs { // newest first
			if v.Hash == to && i+1 < len(vs) {
				from = vs[i+1].Hash
				break
			}
		}
	}
	b, err := cd.ConfigText(ctx, key, to)
	if err != nil {
		writeError(w, http.StatusNotFound, "no such version")
		return
	}
	a := ""
	if from != "" {
		if a, err = cd.ConfigText(ctx, key, from); err != nil {
			writeError(w, http.StatusNotFound, "no such version")
			return
		}
	}
	context := 3
	switch v := q.Get("context"); v {
	case "":
	case "all":
		context = -1
	default:
		if n, err := strconv.Atoi(v); err == nil && n >= 0 && n <= 1000 {
			context = n
		}
	}
	es := configs.Lines(a, b)
	added, removed := configs.Stat(es)
	sections := configs.Sections(c.Format, a, b, es)
	if sections == nil {
		sections = []string{}
	}
	writeJSON(w, http.StatusOK, ConfigDiff{From: from, To: to, Added: added, Removed: removed, Sections: sections,
		Rows: configs.SideBySide(es, context)})
}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// GET /api/configs/text?key=&hash=[&download=1]: a version's text, as a
// file to save with download=1 ("sw-core-01 SwitchOS backup 2026-11-26.txt").
func (s *server) configText(w http.ResponseWriter, r *http.Request) {
	cd, ok := s.configData(w)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	q := r.URL.Query()
	key, hash := q.Get("key"), q.Get("hash")
	c, err := cd.Config(ctx, key)
	if err != nil {
		writeError(w, http.StatusNotFound, "no such config")
		return
	}
	if hash == "" {
		hash = c.Hash
	}
	text, err := cd.ConfigText(ctx, key, hash)
	if err != nil {
		writeError(w, http.StatusNotFound, "no such version")
		return
	}
	ct := "text/plain; charset=utf-8"
	if c.Format == "xml" {
		ct = "application/xml; charset=utf-8"
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if q.Get("download") != "" {
		at := ""
		if vs, err := cd.ConfigVersions(ctx, key); err == nil {
			for _, v := range vs {
				if v.Hash == hash {
					if t, err := time.Parse(time.RFC3339, v.At); err == nil {
						at = t.Local().Format("2006-01-02_1504")
					}
					break
				}
			}
		}
		who := c.DeviceID
		if st, err := s.data.LoadState(ctx); err == nil {
			for _, d := range st.Devices {
				if d.ID == c.DeviceID && d.Name != "" {
					who = d.Name
				}
			}
		}
		name := strings.Trim(unsafeName.ReplaceAllString(strings.Join([]string{who, c.Name, at}, "_"), "-"), "-_")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s%s"`, name, c.Ext))
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(text)) //nolint:gosec // G705: served as text/plain or XML with nosniff, never as HTML
}
