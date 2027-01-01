package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/Bestbow35/rackward/internal/sources"
	"github.com/Bestbow35/rackward/internal/store"
)

// SourceSetup is the sources catalog (decision 0015): collectors from
// config.yaml (read-only) and added in the UI. Secrets go in, never out.
type SourceSetup interface {
	List(ctx context.Context) ([]sources.Info, error)
	Add(ctx context.Context, in sources.Input) error
	Update(ctx context.Context, name string, in sources.Input) error
	Remove(ctx context.Context, name string) error
	Test(ctx context.Context, in sources.Input) sources.TestResult
}

// SourceDTO is a source with its last run.
type SourceDTO struct {
	sources.Info
	LastRun *RunDTO `json:"last_run,omitempty"`
}

func (s *server) sourceSetup(w http.ResponseWriter) (SourceSetup, bool) {
	if s.sources == nil {
		msg := "source setup isn't available"
		if s.auth.cfg.Demo {
			msg = "this is the demo lab (rackward serve --demo): its sources are built in. Run rackward without --demo to add yours"
		}
		writeError(w, http.StatusServiceUnavailable, msg)
		return nil, false
	}
	return s.sources, true
}

// sourceList is GET /api/sources: every source, its last run, and the kinds
// the UI can add (with their fields).
func (s *server) sourceList(w http.ResponseWriter, r *http.Request) {
	ss, ok := s.sourceSetup(w)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	list, err := ss.List(ctx)
	if err != nil {
		s.log.Error("api: sources", "err", err)
		writeError(w, http.StatusInternalServerError, "could not load the sources")
		return
	}
	runs, _ := s.data.LastRuns(ctx)
	last := map[string]*RunDTO{}
	for _, r := range runs {
		last[r.Collector] = &RunDTO{Started: r.Started, Finished: r.Finished, OK: r.OK, Error: r.Error, Counts: r.Counts}
	}
	out := []SourceDTO{}
	for _, x := range list {
		out = append(out, SourceDTO{Info: x, LastRun: last[x.Name]})
	}
	writeJSON(w, http.StatusOK, map[string]any{"sources": out, "kinds": sourceKinds(), "categories": sources.Categories})
}

// sourceLogos: the bundled icon of each source kind that is one product; the others get a drawn one in the UI.
var sourceLogos = map[string]string{
	"adguard": "adguard", "caddy": "caddy", "cisco": "cisco", "crowdsec": "crowdsec", "cloudflare": "cloudflared", "docker": "docker", "esxi": "esxi", "fritzbox": "fritzbox",
	"kubernetes": "kubernetes", "mikrotik": "routeros", "node_exporter": "prometheus", "npm": "nginx-proxy-manager", "nut": "nut", "cups": "cups", "omada": "omada", "headscale": "headscale", "netbird": "netbird", "duplicati": "duplicati", "kopia": "kopia", "backrest": "backrest", "urbackup": "urbackup", "zerobyte": "zerobyte", "healthchecks": "healthchecks", "openwrt": "openwrt",
	"opnsense": "opnsense", "pbs": "proxmox-backup", "pangolin": "pangolin", "komodo": "komodo", "arcane": "arcane", "dockhand": "dockhand", "pfsense": "pfsense", "pihole": "pihole", "portainer": "portainer",
	"proxmox": "proxmox", "swos": "swos", "synology": "synology", "technitium": "technitium", "traefik": "traefik",
	"qnap": "qnap", "truenas": "truenas", "unifi": "unifi", "unifi_drive": "unifi-drive", "unraid": "unraid", "velop": "linksys",
}

// SourceKindDTO is a source kind with its logo (decision 0144).
type SourceKindDTO struct {
	sources.KindSpec
	Icon     string `json:"icon,omitempty"`
	IconDark string `json:"icon_dark,omitempty"`
}

func sourceKinds() []SourceKindDTO {
	kinds := sources.Kinds()
	out := make([]SourceKindDTO, 0, len(kinds))
	for _, k := range kinds {
		light, dark := bundledURLs(sourceLogos[k.Kind])
		out = append(out, SourceKindDTO{KindSpec: k, Icon: light, IconDark: dark})
	}
	return out
}

func decodeSourceInput(w http.ResponseWriter, r *http.Request) (sources.Input, bool) {
	var in sources.Input
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "bad JSON: "+err.Error())
		return in, false
	}
	return in, true
}

func (s *server) sourceError(w http.ResponseWriter, err error) {
	var inv *sources.ErrInvalid
	switch {
	case errors.As(err, &inv):
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": inv.Error(), "problems": inv.Problems})
	case errors.Is(err, sources.ErrFromConfig):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, store.ErrExists):
		writeError(w, http.StatusConflict, "a source with that name exists")
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "no such source")
	case errors.Is(err, sources.ErrKind):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, sources.ErrNoBox):
		writeError(w, http.StatusServiceUnavailable, err.Error())
	default:
		s.log.Error("api: source setup", "err", err)
		writeError(w, http.StatusInternalServerError, "could not save")
	}
}

func (s *server) addSource(w http.ResponseWriter, r *http.Request) {
	ss, ok := s.sourceSetup(w)
	if !ok {
		return
	}
	in, ok := decodeSourceInput(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	if err := ss.Add(ctx, in); err != nil {
		s.sourceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"added": in.Name})
}

func (s *server) putSource(w http.ResponseWriter, r *http.Request) {
	ss, ok := s.sourceSetup(w)
	if !ok {
		return
	}
	in, ok := decodeSourceInput(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	if err := ss.Update(ctx, r.PathValue("name"), in); err != nil {
		s.sourceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"saved": r.PathValue("name")})
}

func (s *server) deleteSource(w http.ResponseWriter, r *http.Request) {
	ss, ok := s.sourceSetup(w)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	if err := ss.Remove(ctx, r.PathValue("name")); err != nil {
		s.sourceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"removed": r.PathValue("name")})
}

var sourceTestLock sync.Mutex

// testSource is POST /api/sources/test: one collection with these settings.
func (s *server) testSource(w http.ResponseWriter, r *http.Request) {
	ss, ok := s.sourceSetup(w)
	if !ok {
		return
	}
	in, ok := decodeSourceInput(w, r)
	if !ok {
		return
	}
	if !sourceTestLock.TryLock() {
		writeError(w, http.StatusTooManyRequests, "a test is already running")
		return
	}
	defer sourceTestLock.Unlock()
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	writeJSON(w, http.StatusOK, ss.Test(ctx, in))
}

// sourceCertificate is POST /api/sources/certificate {kind, url}: whether that
// address's certificate verifies or is to be remembered (decisions 0049, 0204).
// Only a TLS handshake; nothing is saved.
func (s *server) sourceCertificate(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.sourceSetup(w); !ok {
		return
	}
	var b struct {
		Kind string `json:"kind"`
		URL  string `json:"url"`
	}
	if !decodeStrict(w, r, &b) {
		return
	}
	writeJSON(w, http.StatusOK, sources.CheckCertificate(r.Context(), b.Kind, b.URL))
}
