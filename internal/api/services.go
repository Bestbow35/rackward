package api

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/checks"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/store"
)

// ServiceData is the slice of the store the services endpoints use (M5).
type ServiceData interface {
	Services(ctx context.Context) ([]store.Service, error)
	ServiceByID(ctx context.Context, id int64) (store.Service, error)
	Rollups(ctx context.Context, since time.Time) (map[int64][]store.Rollup, error)
	CheckResults(ctx context.Context, checkID int64, limit int) ([]store.CheckResult, error)
	EditCheck(ctx context.Context, serviceID int64, e store.CheckEdit) error
	DeleteService(ctx context.Context, id int64) error
	RemoveService(ctx context.Context, id int64, now time.Time) error
	RemovedServices(ctx context.Context) ([]store.RemovedService, error)
	RestoreService(ctx context.Context, device string, port int, host string) error
	ServicePorts(ctx context.Context) ([]store.ServicePort, error)
	AddServicePort(ctx context.Context, device string, port int, now time.Time) error
	RemoveServicePort(ctx context.Context, device string, port int) error
}

// Uptime windows (plan §8: 24 h / 7 d / 30 d) and their bar sizes.
var windows = []struct {
	name    string
	length  time.Duration
	bucket  time.Duration
	buckets int
}{
	{"24h", 24 * time.Hour, time.Hour, 24},
	{"7d", 7 * 24 * time.Hour, 24 * time.Hour, 7},
	{"30d", 30 * 24 * time.Hour, 24 * time.Hour, 30},
}

// CheckDTO is a service's check and its state.
type CheckDTO struct {
	Kind          string     `json:"kind"`
	Target        string     `json:"target"`
	IntervalS     int        `json:"interval_s"`
	TimeoutS      int        `json:"timeout_s"`
	Expect        string     `json:"expect,omitempty"`
	Enabled       bool       `json:"enabled"`
	Insecure      bool       `json:"insecure"`
	Manual        bool       `json:"manual"` // edited by the user; discovery leaves it alone
	Status        string     `json:"status"` // unknown | up | down | paused
	Fails         int        `json:"fails"`
	Since         *time.Time `json:"since"`
	LastTS        *time.Time `json:"last_ts"`
	LastOK        bool       `json:"last_ok"`
	LastLatencyMS *float64   `json:"last_latency_ms"`
	LastDetail    string     `json:"last_detail,omitempty"`
}

// Bar is one uptime bar: a bucket of hourly rollups. Pct is null without data.
type Bar struct {
	Start time.Time `json:"start"`
	OK    int       `json:"ok"`
	Fail  int       `json:"fail"`
	Pct   *float64  `json:"pct"`
}

// ServiceDTO is a service on the services page and the device page.
type ServiceDTO struct {
	ID            int64               `json:"id"`
	DeviceID      string              `json:"device_id,omitempty"`
	DeviceName    string              `json:"device_name,omitempty"`
	DevicePresent bool                `json:"device_present"`
	Name          string              `json:"name"`
	Port          int                 `json:"port,omitempty"`
	Protocol      string              `json:"protocol,omitempty"`
	Source        string              `json:"source"`
	FirstSeen     *time.Time          `json:"first_seen"`
	LastSeen      *time.Time          `json:"last_seen"` // last time discovery found it open
	OpenURL       string              `json:"open_url,omitempty"`
	Check         CheckDTO            `json:"check"`
	Uptime        map[string]*float64 `json:"uptime"` // "24h" | "7d" | "30d" → % or null
	P95MS         *float64            `json:"p95_ms"` // slowest hourly p95 in the last 24 h
	Bars          []Bar               `json:"bars,omitempty"`
}

// ServiceSummary counts services by status.
type ServiceSummary struct {
	Up      int `json:"up"`
	Down    int `json:"down"`
	Unknown int `json:"unknown"`
	Paused  int `json:"paused"`
}

// ServiceList is GET /api/services.
type ServiceList struct {
	Window   string         `json:"window"`
	Now      time.Time      `json:"now"`
	Summary  ServiceSummary `json:"summary"`
	Services []ServiceDTO   `json:"services"`
	// ChecksOff: services.checks is false in the config (M30): nothing is
	// checked or probed; services found before are listed, paused.
	ChecksOff bool `json:"checks_off,omitempty"`
	// Unchecked are the running containers without a service, and why. The
	// query's filters don't apply to it.
	Unchecked []UncheckedDTO `json:"unchecked,omitempty"`
	// Removed are the services removed by hand, which discovery leaves alone
	// (decision 0135). The query's filters don't apply to it.
	Removed []RemovedServiceDTO `json:"removed,omitempty"`
	// CanAddPort: discovery runs, so POST /api/services works.
	CanAddPort bool `json:"can_add_port,omitempty"`
}

// RemovedServiceDTO is a service removed by hand.
type RemovedServiceDTO struct {
	DeviceID   string    `json:"device_id"`
	DeviceName string    `json:"device_name"`
	Port       int       `json:"port"`
	Host       string    `json:"host,omitempty"` // it was a cluster app's domain name (decision 0143)
	Name       string    `json:"name"`
	Removed    time.Time `json:"removed_at"`
}

// ResultDTO is one raw check result.
type ResultDTO struct {
	TS        time.Time `json:"ts"`
	OK        bool      `json:"ok"`
	LatencyMS *float64  `json:"latency_ms"`
	Detail    string    `json:"detail,omitempty"`
}

// ServiceDetail is GET /api/services/{id}.
type ServiceDetail struct {
	ServiceDTO
	Window  string      `json:"window"`
	Results []ResultDTO `json:"results"`
}

func optTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func serviceDTO(v store.Service) ServiceDTO {
	c := v.Check
	return ServiceDTO{ID: v.ID, DeviceID: v.DeviceID, DeviceName: v.DeviceName, DevicePresent: v.DevicePresent,
		Name: v.Name, Port: v.Port, Protocol: v.Protocol, Source: v.Source, FirstSeen: optTime(v.FirstSeen),
		LastSeen: optTime(v.LastSeen), Uptime: map[string]*float64{},
		Check: CheckDTO{Kind: c.Kind, Target: c.Target, IntervalS: c.IntervalS, TimeoutS: c.TimeoutS, Expect: c.Expect,
			Enabled: c.Enabled, Insecure: c.Insecure, Manual: c.Manual, Status: c.Status, Fails: c.Fails,
			Since: optTime(c.Since), LastTS: optTime(c.LastTS), LastOK: c.LastOK, LastLatencyMS: c.LastLatencyMS,
			LastDetail: c.LastDetail}}
}

func pct(ok, fail int) *float64 {
	if ok+fail == 0 {
		return nil
	}
	p := float64(ok) * 100 / float64(ok+fail)
	return &p
}

// uptime fills Uptime for every window, P95MS, and Bars for window w (if any).
// Windows end at the end of the current hour, so the current hour counts.
func uptime(d *ServiceDTO, rs []store.Rollup, now time.Time, w string) {
	end := now.UTC().Truncate(time.Hour).Add(time.Hour)
	for _, win := range windows {
		start := end.Add(-win.length)
		ok, fail := 0, 0
		var bars []Bar
		if win.name == w {
			bars = make([]Bar, win.buckets)
			for i := range bars {
				bars[i].Start = start.Add(time.Duration(i) * win.bucket)
			}
		}
		for _, r := range rs {
			if r.Hour.Before(start) || !r.Hour.Before(end) {
				continue
			}
			ok, fail = ok+r.OK, fail+r.Fail
			if bars != nil {
				i := int(r.Hour.Sub(start) / win.bucket)
				bars[i].OK, bars[i].Fail = bars[i].OK+r.OK, bars[i].Fail+r.Fail
			}
			if win.name == "24h" && r.P95MS != nil && (d.P95MS == nil || *r.P95MS > *d.P95MS) {
				v := *r.P95MS
				d.P95MS = &v
			}
		}
		d.Uptime[win.name] = pct(ok, fail)
		for i := range bars {
			bars[i].Pct = pct(bars[i].OK, bars[i].Fail)
		}
		if bars != nil {
			d.Bars = bars
		}
	}
}

func windowParam(r *http.Request) (string, bool) {
	w := r.URL.Query().Get("window")
	if w == "" {
		return "24h", true
	}
	for _, x := range windows {
		if x.name == w {
			return w, true
		}
	}
	return "", false
}

func (s *server) serviceData(w http.ResponseWriter) (ServiceData, bool) {
	sd, ok := s.data.(ServiceData)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "no service store")
	}
	return sd, ok
}

// services is GET /api/services?window=24h|7d|30d&device=<id>&status=down.
func (s *server) services(w http.ResponseWriter, r *http.Request) {
	sd, ok := s.serviceData(w)
	if !ok {
		return
	}
	win, ok := windowParam(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "window must be 24h, 7d or 30d")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	list, err := s.serviceDTOs(ctx, sd, win, r.URL.Query().Get("device"))
	if err != nil {
		s.log.Error("api: services", "err", err)
		writeError(w, http.StatusInternalServerError, "could not load services")
		return
	}
	out := ServiceList{Window: win, Now: time.Now().UTC(), Services: []ServiceDTO{}, ChecksOff: s.checksOff,
		CanAddPort: s.canAddPort()}
	status := r.URL.Query().Get("status")
	for _, d := range list {
		switch d.Check.Status {
		case checks.StatusUp:
			out.Summary.Up++
		case checks.StatusDown:
			out.Summary.Down++
		case checks.StatusPaused:
			out.Summary.Paused++
		default:
			out.Summary.Unknown++
		}
		if status == "" || status == d.Check.Status {
			out.Services = append(out.Services, d)
		}
	}
	// The list is what the page is for: it's sent without this when it fails.
	st, err := s.data.LoadState(ctx)
	if err == nil {
		out.Unchecked, _, err = s.uncheckedNow(ctx, sd, st, "")
	}
	if err != nil {
		s.log.Warn("api: containers without a service", "err", err)
	} else if out.Removed, err = removedServices(ctx, sd, st); err != nil {
		s.log.Warn("api: removed services", "err", err)
	}
	writeJSON(w, http.StatusOK, out)
}

// removedServices are the removed services of the devices that are there.
func removedServices(ctx context.Context, sd ServiceData, st *diff.State) ([]RemovedServiceDTO, error) {
	list, err := sd.RemovedServices(ctx)
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	for i := range st.Devices {
		if d := &st.Devices[i]; d.Present {
			names[d.ID] = displayName(d)
		}
	}
	var out []RemovedServiceDTO
	for _, r := range list {
		if n, ok := names[r.DeviceID]; ok {
			out = append(out, RemovedServiceDTO{DeviceID: r.DeviceID, DeviceName: n, Port: r.Port, Host: r.Host, Name: r.Name, Removed: r.Removed})
		}
	}
	slices.SortStableFunc(out, func(a, b RemovedServiceDTO) int {
		return strings.Compare(strings.ToLower(a.DeviceName), strings.ToLower(b.DeviceName))
	})
	return out, nil
}

// serviceDTOs lists services (of one device if device != "") with uptime and,
// when win != "", that window's bars.
func (s *server) serviceDTOs(ctx context.Context, sd ServiceData, win, device string) ([]ServiceDTO, error) {
	svcs, err := sd.Services(ctx)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	rolls, err := sd.Rollups(ctx, now.Add(-31*24*time.Hour))
	if err != nil {
		return nil, err
	}
	out := []ServiceDTO{}
	tsRes := s.loadTailscaleResolver(ctx)
	for _, v := range svcs {
		if device != "" && v.DeviceID != device {
			continue
		}
		d := serviceDTO(v)
		uptime(&d, rolls[v.Check.ID], now, win)
		if v.Check.Kind == "http" && v.Check.Target != "" {
			d.OpenURL = tsRes.rewriteURL(v.Check.Target)
		}
		out = append(out, d)
	}
	return out, nil
}

func (s *server) serviceID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusNotFound, "no such service")
		return 0, false
	}
	return id, true
}

// service is GET /api/services/{id}?window=: one service, its bars and its
// newest raw results.
func (s *server) service(w http.ResponseWriter, r *http.Request) {
	sd, ok := s.serviceData(w)
	if !ok {
		return
	}
	id, ok := s.serviceID(w, r)
	if !ok {
		return
	}
	win, ok := windowParam(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "window must be 24h, 7d or 30d")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	v, err := sd.ServiceByID(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "no such service")
		return
	}
	if err != nil {
		s.log.Error("api: service", "err", err)
		writeError(w, http.StatusInternalServerError, "could not load the service")
		return
	}
	now := time.Now()
	rolls, err := sd.Rollups(ctx, now.Add(-31*24*time.Hour))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load uptime")
		return
	}
	out := ServiceDetail{ServiceDTO: serviceDTO(v), Window: win, Results: []ResultDTO{}}
	uptime(&out.ServiceDTO, rolls[v.Check.ID], now, win)
	res, err := sd.CheckResults(ctx, v.Check.ID, 60)
	if err == nil {
		for _, x := range res {
			out.Results = append(out.Results, ResultDTO{TS: x.TS, OK: x.OK, LatencyMS: x.LatencyMS, Detail: x.Detail})
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// ServiceEdit is the body of PUT /api/services/{id}. Absent fields are left
// alone. Editing anything but "enabled" makes the check manual (discovery
// stops updating it); "reset": true hands it back to discovery.
type ServiceEdit struct {
	Enabled   *bool   `json:"enabled"`
	Kind      *string `json:"kind"`
	Target    *string `json:"target"`
	Expect    *string `json:"expect"`
	IntervalS *int    `json:"interval_s"`
	TimeoutS  *int    `json:"timeout_s"`
	Insecure  *bool   `json:"insecure"`
	Reset     bool    `json:"reset"`
}

func (s *server) putService(w http.ResponseWriter, r *http.Request) {
	sd, ok := s.serviceData(w)
	if !ok {
		return
	}
	id, ok := s.serviceID(w, r)
	if !ok {
		return
	}
	var e ServiceEdit
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&e); err != nil {
		writeError(w, http.StatusBadRequest, "bad JSON: "+err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	cur, err := sd.ServiceByID(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "no such service")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the service")
		return
	}
	if cur.Source == store.ServiceManual && (e.Kind != nil || e.Target != nil || e.Expect != nil ||
		e.IntervalS != nil || e.TimeoutS != nil || e.Insecure != nil || e.Reset) {
		writeError(w, http.StatusConflict, "this service comes from the config file (services.manual): edit it there")
		return
	}
	if msg := validateEdit(cur.Check, e); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if err := sd.EditCheck(ctx, id, store.CheckEdit{Enabled: e.Enabled, Kind: e.Kind, Target: e.Target,
		Expect: e.Expect, IntervalS: e.IntervalS, TimeoutS: e.TimeoutS, Insecure: e.Insecure, Reset: e.Reset}); err != nil {
		s.log.Error("api: edit service", "err", err)
		writeError(w, http.StatusInternalServerError, "could not save")
		return
	}
	s.log.Info("service check edited", "service", id)
	s.service(w, r)
}

// deleteService is DELETE /api/services/{id}: remove a discovered service.
// Discovery leaves its port alone from then on (decision 0135). With ?again=1
// it is found again when it answers: what Home does with the card of an app
// that is gone (decision 0129).
func (s *server) deleteService(w http.ResponseWriter, r *http.Request) {
	sd, ok := s.serviceData(w)
	if !ok {
		return
	}
	id, ok := s.serviceID(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	remove := func() error { return sd.RemoveService(ctx, id, time.Now().UTC()) }
	if r.URL.Query().Get("again") == "1" {
		remove = func() error { return sd.DeleteService(ctx, id) }
	}
	switch err := remove(); {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "no such service")
	case errors.Is(err, store.ErrManualService):
		writeError(w, http.StatusConflict, "this service comes from the config file (services.manual): remove it there")
	case err != nil:
		s.log.Error("api: remove service", "err", err)
		writeError(w, http.StatusInternalServerError, "could not remove the service")
	default:
		s.log.Info("service removed", "service", id)
		if hd, ok := s.data.(HomeData); ok { // its card is gone too (decision 0129)
			s.dropTileExtras(ctx, hd, "service:"+strconv.FormatInt(id, 10))
			s.broker.PublishHome()
		}
		writeJSON(w, http.StatusOK, map[string]any{"removed": id})
	}
}

// restoreService is DELETE /api/services/removed/{device}/{port}?host= (host: a cluster app's name): discovery
// may find it again, and looks within half a minute.
func (s *server) restoreService(w http.ResponseWriter, r *http.Request) {
	sd, ok := s.serviceData(w)
	if !ok {
		return
	}
	port, err := strconv.Atoi(r.PathValue("port"))
	if err != nil {
		writeError(w, http.StatusNotFound, "no such removed service")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	switch err := sd.RestoreService(ctx, r.PathValue("device"), port, r.URL.Query().Get("host")); {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "no such removed service")
	case err != nil:
		s.log.Error("api: restore service", "err", err)
		writeError(w, http.StatusInternalServerError, "could not bring the service back")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// validateEdit checks the check the edit would produce.
func validateEdit(c store.Check, e ServiceEdit) string {
	kind, target, interval, timeout := c.Kind, c.Target, c.IntervalS, c.TimeoutS
	if e.Kind != nil {
		kind = *e.Kind
	}
	if e.Target != nil {
		target = strings.TrimSpace(*e.Target)
		*e.Target = target
	}
	if e.IntervalS != nil {
		interval = *e.IntervalS
	}
	if e.TimeoutS != nil {
		timeout = *e.TimeoutS
	}
	switch kind {
	case "tcp":
		if _, p, err := net.SplitHostPort(target); err != nil || p == "" {
			return "a tcp check needs host:port"
		}
	case "http":
		if u, err := url.Parse(target); err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
			return "an http check needs an http(s) URL"
		}
	case "icmp":
		if target == "" || (strings.ContainsAny(target, ":/") && net.ParseIP(target) == nil) {
			return "an icmp check needs a host name or IP"
		}
	default:
		return "kind must be tcp, http or icmp"
	}
	if e.Expect != nil {
		if kind != "http" && *e.Expect != "" {
			return "expect is only for http checks"
		}
		if err := checks.ValidExpect(*e.Expect); err != nil {
			return err.Error()
		}
	}
	if interval < 5 || interval > 86400 {
		return "interval_s must be between 5 and 86400"
	}
	if timeout < 1 || timeout >= interval {
		return "timeout_s must be at least 1 and shorter than the interval"
	}
	return ""
}
