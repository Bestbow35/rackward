package api

import (
	"context"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/exposure"
	"github.com/Bestbow35/rackward/internal/home"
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
	Items  []ExposureDTO `json:"items"`
	UPnP   []UPnPDTO     `json:"upnp"`
	Off    []string      `json:"off"` // forwards that are configured but turned off
	Counts struct {
		Danger  int `json:"danger"`
		Warning int `json:"warning"`
		OK      int `json:"ok"`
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
		routes[r.Source+"|"+r.Host+r.Path] = r
		if r.Proxy == "cloudflare" {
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
				rep.Off = append(rep.Off, strings.ToUpper(f.Protocol)+" "+f.ExtPort+" → "+f.IntIP+" ("+firstNonEmpty(f.Name, "no name")+", "+ri.Source+")")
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

	owner := diff.Owner(st.Devices, st.Addresses)
	for _, it := range exposure.Collect(st.Routers, st.Routes, owner) {
		d := ExposureDTO{Item: it, RouterName: c.name(it.RouterID), Chain: []Step{}}
		if t, ok := since[it.Key]; ok {
			d.Since = &t
		}
		f := exposure.Facts{Kind: it.Kind, Protocol: it.Protocol, ExtPort: atoiPort(it.ExtPort), TLS: it.TLS, Peer: it.Peer}
		var svc *store.Service
		switch it.Kind {
		case exposure.KindForward, exposure.KindUPnP:
			d.Chain = append(d.Chain, Step{Kind: it.Kind, Label: it.Label, Detail: d.RouterName, DeviceID: it.RouterID,
				Status: c.status(it.RouterID)})
			steps, dev, s := c.reach(it.TargetIP, strconv.Itoa(it.TargetPort), "", it.RouterID, false)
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
			if r, ok := routes[it.Source+"|"+it.Host+it.Path]; ok {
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
		switch d.Level {
		case exposure.LevelDanger:
			rep.Counts.Danger++
		case exposure.LevelWarning:
			rep.Counts.Warning++
		default:
			rep.Counts.OK++
		}
		rep.Items = append(rep.Items, d)
	}
	sort.SliceStable(rep.Items, func(i, j int) bool {
		a, b := rep.Items[i], rep.Items[j]
		if ra, rb := exposure.Rank(a.Level), exposure.Rank(b.Level); ra != rb {
			return ra > rb
		}
		return a.Key < b.Key
	})
	return rep
}

func atoiPort(p string) int {
	lo, _, _ := strings.Cut(p, "-")
	lo, _, _ = strings.Cut(lo, ",")
	n, _ := strconv.Atoi(strings.TrimSpace(lo))
	return n
}

func firstNonEmpty(xs ...string) string {
	for _, x := range xs {
		if x != "" {
			return x
		}
	}
	return ""
}
