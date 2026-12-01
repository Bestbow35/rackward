// The UI's own settings (decision 0044): the page Rackward opens on and the
// pages pinned to the sidebar. One set for the install, so every browser and
// phone gets the same.
package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"slices"
)

const (
	settingDefaultPage = "default_page"
	settingNav         = "nav"
)

// startPages can be the page Rackward opens on: the ones that show the lab.
var startPages = []string{"home", "map", "racks", "floors", "domains", "ipam", "exposure", "models",
	"services", "health", "backups", "power", "updates", "configs", "alerts", "logs", "media",
	"notes", "recovery", "assets"}

// navPages can be pinned to the sidebar: the start pages, plus the tools and
// setup pages. Account isn't one: it has a fixed place at the bottom of the
// sidebar (decision 0049), so a list saved with it is read without it.
var navPages = append(slices.Clone(startPages), "labels", "showcase", "start", "sources")

// UISettings is GET /api/settings.
type UISettings struct {
	DefaultPage string `json:"default_page"`
	// Nav is the pages pinned to the sidebar; null = the UI's own choice.
	Nav []string `json:"nav"`
}

// GET /api/settings
func (s *server) settings(w http.ResponseWriter, r *http.Request) {
	hd, ok := s.homeData(w)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	def, err := hd.UISetting(ctx, settingDefaultPage)
	var nav string
	if err == nil {
		nav, err = hd.UISetting(ctx, settingNav)
	}
	if err != nil {
		s.log.Error("api: settings", "err", err)
		writeError(w, http.StatusInternalServerError, "could not load the settings")
		return
	}
	out := UISettings{DefaultPage: def}
	if !slices.Contains(startPages, out.DefaultPage) {
		out.DefaultPage = "map"
	}
	if nav != "" {
		var saved []string
		if json.Unmarshal([]byte(nav), &saved) == nil {
			// A page this version no longer has is left out.
			out.Nav = slices.DeleteFunc(saved, func(p string) bool { return !slices.Contains(navPages, p) })
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// PUT /api/settings {default_page?, nav?}: what's left out stays; "nav": null
// goes back to the UI's own choice of pinned pages.
func (s *server) putSettings(w http.ResponseWriter, r *http.Request) {
	hd, ok := s.homeData(w)
	if !ok {
		return
	}
	var b struct {
		DefaultPage *string         `json:"default_page"`
		Nav         json.RawMessage `json:"nav"`
	}
	if !decodeStrict(w, r, &b) {
		return
	}
	save := map[string]string{}
	if b.DefaultPage != nil {
		if !slices.Contains(startPages, *b.DefaultPage) {
			writeError(w, http.StatusBadRequest, "default_page: not a page Rackward can open on")
			return
		}
		save[settingDefaultPage] = *b.DefaultPage
	}
	switch {
	case b.Nav == nil:
	case string(bytes.TrimSpace(b.Nav)) == "null":
		save[settingNav] = "" // removes it
	default:
		var pages []string
		if err := json.Unmarshal(b.Nav, &pages); err != nil || pages == nil {
			writeError(w, http.StatusBadRequest, "nav is a list of pages, or null")
			return
		}
		seen := map[string]bool{}
		for _, p := range pages {
			if !slices.Contains(navPages, p) || seen[p] {
				writeError(w, http.StatusBadRequest, "nav: each page once, from the sidebar's pages")
				return
			}
			seen[p] = true
		}
		enc, err := json.Marshal(pages)
		if err != nil {
			s.manualError(w, "save the settings", err)
			return
		}
		save[settingNav] = string(enc)
	}
	if len(save) == 0 {
		writeError(w, http.StatusBadRequest, "nothing to save: send default_page or nav")
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	for k, v := range save {
		if err := hd.SetUISetting(ctx, k, v); err != nil {
			s.manualError(w, "save the settings", err)
			return
		}
	}
	s.broker.PublishHome()
	w.WriteHeader(http.StatusNoContent)
}
