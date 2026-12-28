package api

import (
	"cmp"
	"context"
	"math"
	"net"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/health"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// Proxy kinds as people name them.
var proxyLabels = map[string]string{
	"caddy": "Caddy", "npm": "Nginx Proxy Manager", "traefik": "Traefik", "cloudflare": "Cloudflare Tunnel",
	"kubernetes": "Kubernetes ingress", "pangolin": "Pangolin",
}

// Step is one hop of a route's chain: domain → proxy → service → guest →
// host → switch port (M11, decision 0025).
type Step struct {
	Kind      string `json:"kind"` // domain | proxy | tunnel | service | backend | guest | host | device | port
	Label     string `json:"label"`
	Detail    string `json:"detail,omitempty"`
	DeviceID  string `json:"device_id,omitempty"`
	ServiceID int64  `json:"service_id,omitempty"`
	Port      string `json:"port,omitempty"` // the port's interface name (kind port)
	Status    string `json:"status,omitempty"`
}

// CertDTO is the certificate a proxy serves for a route's name.
type CertDTO struct {
	Status   string     `json:"status"`
	Issuer   string     `json:"issuer,omitempty"`
	NotAfter *time.Time `json:"not_after,omitempty"`
	DaysLeft *float64   `json:"days_left,omitempty"`
	Trusted  bool       `json:"trusted"`
	Summary  string     `json:"summary"`
	ReadAt   *time.Time `json:"read_at,omitempty"`
}

// RouteDTO is one name a proxy or tunnel answers for.
type RouteDTO struct {
	Host       string   `json:"host"`
	Path       string   `json:"path,omitempty"`
	URL        string   `json:"url"` // what to open
	Proxy      string   `json:"proxy"`
	ProxyLabel string   `json:"proxy_label"`
	Name       string   `json:"name,omitempty"`
	Source     string   `json:"source"`
	Enabled    bool     `json:"enabled"`
	TLS        bool     `json:"tls"`
	Backend    string   `json:"backend"`
	Login      string   `json:"login,omitempty"`      // what a visitor must get past first ("" = not known, "none")
	Port       int      `json:"port,omitempty"`       // a public port instead of a name (Exposure lists those)
	Protocol   string   `json:"protocol,omitempty"`   // of that port
	DeviceID   string   `json:"device_id,omitempty"`  // the device the backend runs on
	ServiceID  int64    `json:"service_id,omitempty"` // the service it reaches
	ProxyID    string   `json:"proxy_id,omitempty"`   // the proxy's device
	Cert       *CertDTO `json:"cert,omitempty"`
	Chain      []Step   `json:"chain"`
	Resolved   bool     `json:"resolved"` // the backend is a known device
}

// RouteData is the slice of the store the routes need.
type RouteData interface {
	Services(ctx context.Context) ([]store.Service, error)
}

// GET /api/routes
func (s *server) routes(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	list, err := s.routeList(ctx)
	if err != nil {
		s.log.Error("api: routes", "err", err)
		writeError(w, http.StatusInternalServerError, "could not load the routes")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"routes": list})
}

func (s *server) routeList(ctx context.Context) ([]RouteDTO, error) {
	st, err := s.data.LoadState(ctx)
	if err != nil {
		return nil, err
	}
	var svcs []store.Service
	if rd, ok := s.data.(RouteData); ok {
		if svcs, err = rd.Services(ctx); err != nil {
			return nil, err
		}
	}
	// The names; a tunnel's plain ports have none and are on Exposure.
	return slices.DeleteFunc(buildRoutes(st, svcs, time.Now()), func(r RouteDTO) bool { return r.Host == "" }), nil
}

// buildRoutes resolves every route's backend and chain.
func buildRoutes(st *diff.State, svcs []store.Service, now time.Time) []RouteDTO {
	c := newChainer(st, svcs)
	out := make([]RouteDTO, 0, len(st.Routes))
	for _, rt := range st.Routes {
		out = append(out, c.route(rt, now))
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Host != out[j].Host {
			return out[i].Host < out[j].Host
		}
		if out[i].Path != out[j].Path {
			return out[i].Path < out[j].Path
		}
		return out[i].Source < out[j].Source
	})
	return out
}

func newChainer(st *diff.State, svcs []store.Service) *chainer {
	ix := newIndex(st)
	c := chainer{ix: ix, svcs: svcs, byIP: map[string][]string{}, certs: map[string]*diff.HealthItem{}}
	for _, a := range st.Addresses {
		if !slices.Contains(c.byIP[a.IP], a.DeviceID) {
			c.byIP[a.IP] = append(c.byIP[a.IP], a.DeviceID)
		}
	}
	for i := range st.Devices {
		d := &st.Devices[i]
		if d.MgmtIP != "" && !slices.Contains(c.byIP[d.MgmtIP], d.ID) {
			c.byIP[d.MgmtIP] = append(c.byIP[d.MgmtIP], d.ID)
		}
	}
	for i := range st.Health {
		h := &st.Health[i]
		if h.Kind == model.HealthCert {
			c.certs[h.DeviceID+"|"+h.Name] = h
		}
	}
	return &c
}

type chainer struct {
	ix    *index
	svcs  []store.Service
	byIP  map[string][]string
	certs map[string]*diff.HealthItem
}

func (c *chainer) name(id string) string {
	if d := c.ix.devices[id]; d != nil {
		if d.Name != "" {
			return d.Name
		}
		if d.Hostname != "" {
			return d.Hostname
		}
		return d.MgmtIP
	}
	return id
}

func (c *chainer) status(id string) string {
	if d := c.ix.devices[id]; d != nil {
		if !d.Present {
			return "gone"
		}
		return string(d.Status)
	}
	return ""
}

func (c *chainer) route(rt model.Route, now time.Time) RouteDTO {
	scheme := "http"
	if rt.TLS {
		scheme = "https"
	}
	host := strings.TrimPrefix(rt.Host, "*.")
	d := RouteDTO{Host: rt.Host, Path: rt.Path, URL: scheme + "://" + host + rt.Path, Proxy: rt.Proxy,
		ProxyLabel: proxyLabels[rt.Proxy], Name: rt.Name, Source: rt.Source, Enabled: rt.Enabled, TLS: rt.TLS,
		Backend: rt.Backend, ProxyID: rt.DeviceID, Login: rt.Login, Port: rt.Port, Protocol: rt.Protocol}
	if d.ProxyLabel == "" {
		d.ProxyLabel = rt.Proxy
	}
	if rt.Host == "" {
		d.URL = ""
		d.Chain = append(d.Chain, Step{Kind: "domain", Label: strings.ToUpper(rt.Protocol) + " " + strconv.Itoa(rt.Port)})
	} else {
		d.Chain = append(d.Chain, Step{Kind: "domain", Label: rt.Host + rt.Path, Detail: d.URL})
	}
	if rt.Tunnel() {
		d.Chain = append(d.Chain, Step{Kind: "tunnel", Label: strings.TrimSpace(d.ProxyLabel + " " + rt.Name), Detail: rt.Source})
	} else {
		st := Step{Kind: "proxy", Label: d.ProxyLabel, Detail: rt.Source}
		if rt.DeviceID != "" {
			st.Label += " on " + c.name(rt.DeviceID)
			st.DeviceID, st.Status = rt.DeviceID, c.status(rt.DeviceID)
		}
		d.Chain = append(d.Chain, st)
	}
	if h := cmp.Or(c.certs[rt.DeviceID+"|"+certName(rt.Host)], c.certs[c.clusterOf(rt.Source)+"|"+certName(rt.Host)]); h != nil && rt.TLS {
		d.Cert = certDTO(h, now)
	}

	// An app of a cluster has no address of its own: the source knows which one it is.
	if id := c.ix.st.ClusterApp(rt); id != "" {
		d.DeviceID, d.Resolved = id, true
		if v := c.nameService(id, rt); v != nil {
			d.ServiceID = v.ID
			d.Chain[0].ServiceID, d.Chain[0].Status = v.ID, v.Check.Status
		}
		d.Chain = append(d.Chain, Step{Kind: "backend", Label: rt.Backend}, Step{Kind: "guest", Label: c.name(id), DeviceID: id, Status: c.status(id), Detail: "Kubernetes"})
		return d
	}

	// The backend: a service, the device it runs on, and how that is cabled.
	u, err := model.ParseBackend(rt.Backend)
	if err != nil || u.Host == "" {
		if rt.Backend == "" {
			return d
		}
		d.Chain = append(d.Chain, Step{Kind: "backend", Label: rt.Backend})
		return d
	}
	bport := u.Port()
	if bport == "" {
		bport = map[string]string{"https": "443", "http": "80", "ssh": "22"}[u.Scheme]
	}
	steps, dev, svc := c.reach(u.Hostname(), bport, u.Scheme, rt.DeviceID, tunnelEnd(rt))
	d.Chain = append(d.Chain, steps...)
	if svc != nil {
		d.ServiceID = svc.ID
	}
	d.DeviceID, d.Resolved = dev, dev != ""
	return d
}

// clusterOf is the device of a source's cluster, which its certificates are kept with.
func (c *chainer) clusterOf(source string) string {
	for i := range c.ix.st.Clusters {
		if c.ix.st.Clusters[i].Source == source {
			return c.ix.st.Clusters[i].DeviceID
		}
	}
	return ""
}

// nameService is the check of a cluster app's name (decision 0143): the one of its host with this path, else the host's.
func (c *chainer) nameService(app string, rt model.Route) *store.Service {
	var host *store.Service
	for i := range c.svcs {
		v := &c.svcs[i]
		if v.Source != store.ServiceName || v.DeviceID != app {
			continue
		}
		if v.Name == strings.ToLower(rt.Host)+strings.TrimSuffix(rt.Path, "/") {
			return v
		}
		if h, _, _ := strings.Cut(v.Name, "/"); h == strings.ToLower(rt.Host) {
			host = v
		}
	}
	return host
}

// tunnelEnd says which machine a tunnel's "localhost" is, "" for a proxy.
func tunnelEnd(rt model.Route) string {
	switch {
	case !rt.Tunnel():
		return ""
	case rt.Proxy == "cloudflare":
		return "on the machine that runs this tunnel's cloudflared (Cloudflare doesn't say which)"
	case rt.Name != "":
		return "on the machine that runs the Pangolin site " + rt.Name
	}
	return "on the Pangolin server"
}

// reach is the chain from an address and port to the switch port: the
// service there, its guest, the host and how that is cabled. proxy is the
// device "localhost" means, tunnel what to say when that is a tunnel's own machine. It returns the device and service it found.
func (c *chainer) reach(bhost, bport, scheme, proxy, tunnel string) ([]Step, string, *store.Service) {
	var out []Step
	dev := c.deviceFor(bhost, proxy)
	port, _ := strconv.Atoi(bport)
	svc := c.serviceFor(dev, bhost, port)
	if svc == nil {
		if app := c.ix.st.ClusterPort(bhost, port); app != "" {
			dev, svc = app, c.serviceFor(app, bhost, port)
		}
	}
	if svc != nil {
		if dev == "" {
			dev = svc.DeviceID
		}
		out = append(out, Step{Kind: "service", Label: svc.Name, Detail: net.JoinHostPort(bhost, bport), ServiceID: svc.ID,
			Status: svc.Check.Status})
	} else {
		st := Step{Kind: "backend", Label: net.JoinHostPort(bhost, bport), Detail: scheme}
		if tunnel != "" && isLoopback(bhost) {
			st.Detail = tunnel
		}
		out = append(out, st)
	}
	if dev == "" {
		return out, "", svc
	}
	// A container or app answering on its host's address (a cluster's: on a node's): the chain goes through it.
	if svc != nil && svc.DeviceID != dev {
		if x := c.ix.devices[svc.DeviceID]; x != nil && x.IsGuest() && (x.ParentID == dev || x.PortNote == model.PortNoteCluster) {
			dev = svc.DeviceID
		}
	}
	phys := dev
	if x := c.ix.devices[dev]; x != nil && x.IsGuest() {
		out = append(out, Step{Kind: "guest", Label: c.name(dev), DeviceID: dev, Status: c.status(dev),
			Detail: string(x.GuestKind)})
		if x.ParentID != "" {
			phys = x.ParentID
			out = append(out, Step{Kind: "host", Label: c.name(phys), DeviceID: phys, Status: c.status(phys)})
		}
	} else {
		out = append(out, Step{Kind: "device", Label: c.name(dev), DeviceID: dev, Status: c.status(dev)})
	}
	return append(out, c.ports(phys)...), dev, svc
}

// certName is the health item's name for a route's host (see proxy.certHost).
func certName(h string) string {
	h = strings.TrimSuffix(strings.ToLower(h), ".")
	if strings.HasPrefix(h, "*.") {
		return "rackward-check" + h[1:]
	}
	return h
}

func certDTO(h *diff.HealthItem, now time.Time) *CertDTO {
	c := &CertDTO{Status: string(h.Status), Summary: health.Summary(&h.Health), NotAfter: h.NotAfter}
	if v, ok := h.Detail["issuer"].(string); ok {
		c.Issuer = v
	}
	if v, ok := h.Detail["trusted"].(bool); ok {
		c.Trusted = v
	}
	if h.NotAfter != nil {
		days := math.Floor(h.NotAfter.Sub(now).Hours()/24*10) / 10
		c.DaysLeft = &days
	}
	if !h.ReadAt.IsZero() {
		t := h.ReadAt
		c.ReadAt = &t
	}
	return c
}

func isLoopback(h string) bool {
	switch strings.ToLower(h) {
	case "localhost", "::1":
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

// deviceFor finds the device a backend host is: an address one device has,
// a device's name, or the proxy itself for localhost.
func (c *chainer) deviceFor(host, proxy string) string {
	if isLoopback(host) || strings.EqualFold(host, "host.docker.internal") {
		return proxy
	}
	if ip := net.ParseIP(host); ip != nil {
		if ids := c.byIP[ip.String()]; len(ids) == 1 {
			return ids[0]
		} else if len(ids) > 1 {
			// A guest and its host can both list an address; the guest is more specific.
			for _, id := range ids {
				if x := c.ix.devices[id]; x != nil && x.IsGuest() {
					return id
				}
			}
		}
		return ""
	}
	h := strings.ToLower(strings.TrimSuffix(host, "."))
	short, _, _ := strings.Cut(h, ".")
	var found []string
	for id, d := range c.ix.devices {
		for _, n := range d.Names() {
			n = strings.ToLower(n)
			if n != "" && (n == h || n == short) {
				found = append(found, id)
				break
			}
		}
	}
	if len(found) == 1 {
		return found[0]
	}
	return ""
}

// serviceFor finds the service a backend reaches: a service of the device on
// that port, or a check aimed at that host and port.
func (c *chainer) serviceFor(dev, host string, port int) *store.Service {
	for i := range c.svcs {
		v := &c.svcs[i]
		if dev != "" && v.DeviceID == dev && v.Port == port {
			return v
		}
	}
	for i := range c.svcs {
		v := &c.svcs[i]
		if t := targetHostPort(v.Check.Target); t != "" && t == net.JoinHostPort(host, strconv.Itoa(port)) {
			return v
		}
	}
	// "localhost" or a name: a container that publishes the port on the machine's own address.
	var found *store.Service
	for i := range c.svcs {
		v := &c.svcs[i]
		x := c.ix.devices[v.DeviceID]
		if dev == "" || v.Port != port || x == nil || x.ParentID != dev || x.GuestKind != model.GuestContainer {
			continue
		}
		h, _, err := net.SplitHostPort(targetHostPort(v.Check.Target))
		if err != nil || !slices.Contains(c.byIP[h], dev) {
			continue // an address of its own (macvlan)
		}
		if found != nil {
			return nil
		}
		found = v
	}
	return found
}

func targetHostPort(t string) string {
	if u, err := url.Parse(t); err == nil && u.Host != "" {
		p := u.Port()
		if p == "" {
			p = map[string]string{"https": "443", "http": "80"}[u.Scheme]
		}
		return net.JoinHostPort(u.Hostname(), p)
	}
	return t
}

// ports is how a physical device is cabled: one step per switch (all of its
// ports to the device, e.g. a bond's members, in one step).
func (c *chainer) ports(dev string) []Step {
	type far struct {
		dev   string
		ports []string
		names []string
	}
	by := map[string]*far{}
	var order []string
	for i := range c.ix.st.Links {
		l := &c.ix.st.Links[i]
		var other model.Endpoint
		switch dev {
		case l.A.DeviceID:
			other = l.B
		case l.B.DeviceID:
			other = l.A
		default:
			continue
		}
		o := c.ix.devices[other.DeviceID]
		if o == nil || o.IsGuest() || o.Kind == model.KindClient {
			continue
		}
		f := by[other.DeviceID]
		if f == nil {
			f = &far{dev: other.DeviceID}
			by[other.DeviceID] = f
			order = append(order, other.DeviceID)
		}
		label := c.ix.end(other).Label
		if label != "" && !slices.Contains(f.names, label) {
			f.names = append(f.names, label)
			f.ports = append(f.ports, other.Interface)
		}
	}
	sort.Strings(order)
	var out []Step
	for _, id := range order {
		f := by[id]
		st := Step{Kind: "port", DeviceID: id, Status: c.status(id)}
		switch len(f.names) {
		case 0:
			st.Label = c.name(id)
		case 1:
			st.Label, st.Port = c.name(id)+" port "+f.names[0], f.ports[0]
		default:
			sort.Strings(f.names)
			st.Label, st.Port = c.name(id)+" ports "+strings.Join(f.names, ", "), f.ports[0]
		}
		out = append(out, st)
	}
	return out
}
