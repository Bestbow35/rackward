package api

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/exposure"
	"github.com/Bestbow35/rackward/internal/home"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// ExposureDTO is one thing the internet can reach, traced and graded (M17,
// decision 0032).
type ExposureDTO struct {
	exposure.Item
	Level       string     `json:"level"` // danger | warning | ok
	Reasons     []string   `json:"reasons"`
	Since       *time.Time `json:"since,omitempty"`
	RouterName  string     `json:"router_name,omitempty"`
	DeviceID    string     `json:"device_id,omitempty"`
	DeviceName  string     `json:"device_name,omitempty"`
	ServiceID   int64      `json:"service_id,omitempty"`
	ServiceName string     `json:"service_name,omitempty"`
	App         string     `json:"app,omitempty"` // the web app recognised behind it
	Chain       []Step     `json:"chain"`
	// Accepted: the user said it is meant to be there, so it isn't counted as something to fix or check (decision 0141).
	// With Lapsed that word no longer holds: it leads somewhere else now, or is graded worse.
	Accepted *AcceptedDTO `json:"accepted,omitempty"`
}

// AcceptedDTO is who said an exposure is fine, when and why.
type AcceptedDTO struct {
	Note   string    `json:"note,omitempty"`
	By     string    `json:"by,omitempty"`
	At     time.Time `json:"at"`
	Lapsed bool      `json:"lapsed,omitempty"`
}

// UPnPDTO is one router's UPnP state.
type UPnPDTO struct {
	Source          string `json:"source"`
	RouterID        string `json:"router_id,omitempty"`
	RouterName      string `json:"router_name,omitempty"`
	Enabled         bool   `json:"enabled"`
	Mappings        int    `json:"mappings"`
	MappingsUnknown bool   `json:"mappings_unknown,omitempty"`
}

// ExposureReport is the Exposure page.
type ExposureReport struct {
	Items []ExposureDTO `json:"items"`
	UPnP  []UPnPDTO     `json:"upnp"`
	Off   []string      `json:"off"` // forwards that are configured but turned off
	// Private is what machines of a private network may reach through one of
	// them: not the internet, so not among Items or Counts (decision 0178).
	Private []PrivateRouteDTO `json:"private"`
	// Blockers is what CrowdSec keeps out (decision 0211).
	Blockers []BlockerDTO `json:"blockers"`
	Counts   struct {
		Danger  int `json:"danger"`
		Warning int `json:"warning"`
		OK      int `json:"ok"`
		// Accepted ones are in none of the others.
		Accepted int `json:"accepted"`
	} `json:"counts"`
	// Have counts the sources behind the page, so it can say what's missing.
	Have struct {
		Routers int `json:"routers"`
		Proxies int `json:"proxies"`
		Tunnels int `json:"tunnels"`
	} `json:"have"`
}

// GET /api/exposure
func (s *server) exposure(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	st, err := s.data.LoadState(ctx)
	if err != nil {
		s.log.Error("api: exposure", "err", err)
		writeError(w, http.StatusInternalServerError, "could not load the inventory")
		return
	}
	rep, err := s.exposureFor(ctx, st)
	if err != nil {
		s.log.Error("api: exposure", "err", err)
		writeError(w, http.StatusInternalServerError, "could not load the services")
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

// exposureFor grades everything the internet can reach in a loaded state.
func (s *server) exposureFor(ctx context.Context, st *diff.State) (ExposureReport, error) {
	var svcs []store.Service
	var err error
	if rd, ok := s.data.(RouteData); ok {
		if svcs, err = rd.Services(ctx); err != nil {
			return ExposureReport{}, err
		}
	}
	var idents map[string]store.WebIdent
	if hd, ok := s.data.(HomeData); ok {
		if idents, err = hd.WebIdents(ctx); err != nil {
			s.log.Warn("api: exposure: web pages", "err", err)
		}
	}
	return buildExposure(st, svcs, idents, time.Now()), nil
}

func buildExposure(st *diff.State, svcs []store.Service, idents map[string]store.WebIdent, now time.Time) ExposureReport {
	rep := ExposureReport{Items: []ExposureDTO{}, UPnP: []UPnPDTO{}, Off: []string{}}
	c := newChainer(st, svcs)
	routes := map[string]RouteDTO{}
	proxies, tunnels := map[string]bool{}, map[string]bool{}
	for _, r := range buildRoutes(st, svcs, now) {
		k := r.Source + "|" + (&model.Route{Host: r.Host, Path: r.Path, Port: r.Port, Protocol: r.Protocol}).Public()
		if _, ok := routes[k]; !ok { // of several backends the first, like exposure.Collect
			routes[k] = r
		}
		if (&model.Route{Proxy: r.Proxy}).Tunnel() {
			tunnels[r.Source] = true
		} else {
			proxies[r.Source] = true
		}
	}
	rep.Have.Routers, rep.Have.Proxies, rep.Have.Tunnels = len(st.Routers), len(proxies), len(tunnels)
	since := map[string]time.Time{}
	for _, x := range st.Exposures {
		since[x.Key] = x.Since
	}
	for _, ri := range st.Routers {
		for _, f := range ri.Forwards {
			if !f.Enabled {
				rep.Off = append(rep.Off, strings.ToUpper(f.Protocol)+" "+f.ExtPort+" → "+f.IntIP+" ("+cmp.Or(f.Name, "no name")+", "+ri.Source+")")
			}
		}
		if ri.UPnP != nil {
			rep.UPnP = append(rep.UPnP, UPnPDTO{Source: ri.Source, RouterID: ri.DeviceID, RouterName: c.name(ri.DeviceID),
				Enabled: ri.UPnP.Enabled, Mappings: len(ri.UPnP.Mappings), MappingsUnknown: ri.UPnP.MappingsUnknown})
		}
	}

	// A service's app and HTTP status (M10's read of its page).
	appOf := func(svc *store.Service) (slug, name string, status int) {
		if svc == nil {
			return "", "", 0
		}
		w, ok := idents["service:"+strconv.FormatInt(svc.ID, 10)]
		if !ok {
			return "", "", 0
		}
		if a := home.AppBySlug(w.App); a != nil {
			name = a.Name
		}
		return w.App, name, w.Status
	}
	svcByID := map[int64]*store.Service{}
	for i := range svcs {
		svcByID[svcs[i].ID] = &svcs[i]
	}

	rep.Private = privateRoutes(st, c.name)
	rep.Blockers = buildBlocked(st, c.name)
	owner := diff.Owner(st.Devices, st.Addresses)
	for _, it := range exposure.Collect(st.Routers, st.Routes, owner, st.Entrances) {
		d := ExposureDTO{Item: it, RouterName: c.name(it.RouterID), Chain: []Step{}}
		if t, ok := since[it.Key]; ok {
			d.Since = &t
		}
		f := exposure.Facts{Kind: it.Kind, Protocol: it.Protocol, ExtPort: atoiPort(it.ExtPort), TLS: it.TLS, Peer: it.Peer, Login: it.Login,
			RawPort: it.Kind == exposure.KindTunnel && it.Host == ""}
		var svc *store.Service
		switch it.Kind {
		case exposure.KindForward, exposure.KindUPnP:
			d.Chain = append(d.Chain, Step{Kind: it.Kind, Label: it.Label, Detail: d.RouterName, DeviceID: it.RouterID,
				Status: c.status(it.RouterID)})
			steps, dev, s := c.reach(it.TargetIP, strconv.Itoa(it.TargetPort), "", it.RouterID, "")
			d.Chain = append(d.Chain, steps...)
			d.DeviceID, svc = dev, s
			f.Port = it.TargetPort
		case exposure.KindVPN:
			st := Step{Kind: "vpn", Label: it.Label, Detail: d.RouterName}
			d.Chain = append(d.Chain, st)
			if it.RouterID != "" {
				d.Chain = append(d.Chain, Step{Kind: "device", Label: d.RouterName, DeviceID: it.RouterID, Status: c.status(it.RouterID)})
				d.DeviceID = it.RouterID
			}
		case exposure.KindTunnel, exposure.KindDomain:
			if it.Kind == exposure.KindDomain {
				d.Chain = append(d.Chain, Step{Kind: "forward", Label: strings.TrimPrefix(it.Via, "proxy "+it.Source+", reached by "),
					DeviceID: it.RouterID, Status: c.status(it.RouterID)})
			}
			k := it.Source + "|" + it.Host + it.Path
			if it.Kind == exposure.KindTunnel {
				k = strings.TrimPrefix(it.Key, exposure.KindTunnel+"|") // a port has no name
			}
			if r, ok := routes[k]; ok {
				d.Chain = append(d.Chain, r.Chain...)
				d.DeviceID = r.DeviceID
				svc = svcByID[r.ServiceID]
			}
			_, f.Port = exposure.BackendHostPort(it.Backend)
		}
		if svc != nil {
			d.ServiceID, d.ServiceName = svc.ID, svc.Name
			f.Scheme = svc.Protocol
			if f.Port == 0 {
				f.Port = svc.Port
			}
		}
		f.App, f.AppName, f.Status = appOf(svc)
		d.App = f.App
		f.Resolved = d.DeviceID != ""
		if it.Kind == exposure.KindVPN {
			f.Resolved = true
		}
		d.DeviceName = c.name(d.DeviceID)
		d.Level, d.Reasons = exposure.Grade(f)
		if a, ok := st.AcceptedExposures[it.Key]; ok && d.Level != exposure.LevelOK {
			d.Accepted = &AcceptedDTO{Note: a.Note, By: a.By, At: a.At, Lapsed: !a.Covers(it, d.Level)}
		}
		switch {
		case d.accepted():
			rep.Counts.Accepted++
		case d.Level == exposure.LevelDanger:
			rep.Counts.Danger++
		case d.Level == exposure.LevelWarning:
			rep.Counts.Warning++
		default:
			rep.Counts.OK++
		}
		rep.Items = append(rep.Items, d)
	}
	sort.SliceStable(rep.Items, func(i, j int) bool {
		a, b := rep.Items[i], rep.Items[j]
		if ra, rb := a.rank(), b.rank(); ra != rb {
			return ra > rb
		}
		return a.Key < b.Key
	})
	return rep
}

// accepted: the user's word holds.
func (d *ExposureDTO) accepted() bool { return d.Accepted != nil && !d.Accepted.Lapsed }

// rank sorts what the user accepted with what is fine.
func (d *ExposureDTO) rank() int {
	if d.accepted() {
		return exposure.Rank(exposure.LevelOK)
	}
	return exposure.Rank(d.Level)
}

// maxAcceptNote is the longest comment on an accepted exposure, in characters.
const maxAcceptNote = 500

// PUT /api/exposure/accepted {key, accepted, note}: this exposure is meant to be there, or isn't after all (decision
// 0141). Accepting it again changes the comment.
func (s *server) acceptExposure(w http.ResponseWriter, r *http.Request) {
	ad, ok := s.data.(interface {
		AcceptExposure(ctx context.Context, key string, a *exposure.Accepted) error
	})
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "nothing to save this in")
		return
	}
	var b struct {
		Key      string `json:"key"`
		Accepted bool   `json:"accepted"`
		Note     string `json:"note"`
	}
	if !decodeStrict(w, r, &b) {
		return
	}
	b.Note = strings.TrimSpace(b.Note)
	if utf8.RuneCountInString(b.Note) > maxAcceptNote {
		writeError(w, http.StatusBadRequest, "the comment is at most "+strconv.Itoa(maxAcceptNote)+" characters")
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	var a *exposure.Accepted
	if b.Accepted {
		st, err := s.data.LoadState(ctx)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not load the inventory")
			return
		}
		rep, err := s.exposureFor(ctx, st)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not load the services")
			return
		}
		i := slices.IndexFunc(rep.Items, func(x ExposureDTO) bool { return x.Key == b.Key })
		if i < 0 {
			writeError(w, http.StatusNotFound, "the internet can't reach that any more")
			return
		}
		x := rep.Items[i]
		if x.Level == exposure.LevelOK {
			writeError(w, http.StatusBadRequest, "that one is fine already")
			return
		}
		a = &exposure.Accepted{Level: x.Level, Target: x.Target(), Note: b.Note, By: requestUser(r), At: time.Now().UTC()}
		if a.By == "anonymous" {
			a.By = "" // no login is asked for (auth.user)
		}
	}
	if err := ad.AcceptExposure(ctx, b.Key, a); err != nil {
		s.manualError(w, "save the choice", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func atoiPort(p string) int {
	lo, _, _ := strings.Cut(p, "-")
	lo, _, _ = strings.Cut(lo, ",")
	n, _ := strconv.Atoi(strings.TrimSpace(lo))
	return n
}
