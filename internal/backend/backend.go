// Package backend finds what a reverse proxy, tunnel or port forward sends its visitors to: the device and the checked
// service behind an address or name and a port. The API draws its chains with it, and the check loop asks it which
// proxied names lead to something nobody checks yet (decision 0169).
package backend

import (
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// Finder looks backends up in one stored state and its services.
type Finder struct {
	st      *diff.State
	svcs    []store.Service
	devices map[string]*diff.Device
	byIP    map[string][]string
}

// New indexes a state.
func New(st *diff.State, svcs []store.Service) *Finder {
	f := &Finder{st: st, svcs: svcs, devices: map[string]*diff.Device{}, byIP: map[string][]string{}}
	for _, a := range st.Addresses {
		if !slices.Contains(f.byIP[a.IP], a.DeviceID) {
			f.byIP[a.IP] = append(f.byIP[a.IP], a.DeviceID)
		}
	}
	for i := range st.Devices {
		d := &st.Devices[i]
		f.devices[d.ID] = d
		if d.MgmtIP != "" && !slices.Contains(f.byIP[d.MgmtIP], d.ID) {
			f.byIP[d.MgmtIP] = append(f.byIP[d.MgmtIP], d.ID)
		}
	}
	return f
}

// Split takes a route's backend apart: its host, port and scheme. ok = false: it names no host.
func Split(backend string) (host, port, scheme string, ok bool) {
	u, err := model.ParseBackend(backend)
	if err != nil || u.Host == "" {
		return "", "", "", false
	}
	port = u.Port()
	if port == "" {
		port = map[string]string{"https": "443", "http": "80", "ssh": "22"}[u.Scheme]
	}
	return u.Hostname(), port, u.Scheme, true
}

// Route is where a proxy's route leads: the device ("" = not known) and the service checked there (nil = none).
func (f *Finder) Route(rt model.Route) (string, *store.Service) {
	host, port, _, ok := Split(rt.Backend)
	if !ok {
		return "", nil
	}
	return f.Find(host, port, rt.DeviceID)
}

// Find is the device and the service at a host and port. proxy is the device "localhost" means.
func (f *Finder) Find(host, port, proxy string) (string, *store.Service) {
	dev := f.device(host, proxy)
	p, _ := strconv.Atoi(port)
	svc := f.service(dev, host, p)
	if svc == nil {
		if app := f.st.ClusterPort(host, p); app != "" {
			dev, svc = app, f.service(app, host, p)
		}
	}
	if svc == nil {
		return dev, nil
	}
	if dev == "" {
		return svc.DeviceID, svc
	}
	// A container or app answering on its host's address (a cluster's: on a node's): what is behind it is that one.
	if x := f.devices[svc.DeviceID]; x != nil && x.IsGuest() && (x.ParentID == dev || x.PortNote == model.PortNoteCluster) {
		dev = svc.DeviceID
	}
	return dev, svc
}

// Loopback: the host is the machine that asks.
func Loopback(h string) bool {
	switch strings.ToLower(h) {
	case "localhost", "::1":
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

// device finds the device a backend host is: an address one device has,
// a device's name, or the proxy itself for localhost.
func (f *Finder) device(host, proxy string) string {
	if Loopback(host) || strings.EqualFold(host, "host.docker.internal") {
		return proxy
	}
	if ip := net.ParseIP(host); ip != nil {
		if ids := f.byIP[ip.String()]; len(ids) == 1 {
			return ids[0]
		} else if len(ids) > 1 {
			// A guest and its host can both list an address; the guest is more specific.
			for _, id := range ids {
				if x := f.devices[id]; x != nil && x.IsGuest() {
					return id
				}
			}
		}
		return ""
	}
	h := strings.ToLower(strings.TrimSuffix(host, "."))
	short, _, _ := strings.Cut(h, ".")
	var found []string
	for id, d := range f.devices {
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

// service finds the service a backend reaches: a service of the device on
// that port, or a check aimed at that host and port.
func (f *Finder) service(dev, host string, port int) *store.Service {
	// A container is asked at its own port by its neighbours; the check is at the one its host publishes.
	for _, h := range f.st.Services {
		if dev == "" || h.DeviceID != dev || h.Inner != port || port == 0 {
			continue
		}
		for i := range f.svcs {
			if v := &f.svcs[i]; v.OnPort(dev, h.Port) {
				return v
			}
		}
	}
	for i := range f.svcs {
		if v := &f.svcs[i]; dev != "" && v.OnPort(dev, port) {
			return v
		}
	}
	for i := range f.svcs {
		v := &f.svcs[i]
		if t := targetHostPort(v.Check.Target); t != "" && t == net.JoinHostPort(host, strconv.Itoa(port)) {
			return v
		}
	}
	// "localhost" or a name: a container that publishes the port on the machine's own address.
	var found *store.Service
	for i := range f.svcs {
		v := &f.svcs[i]
		x := f.devices[v.DeviceID]
		if dev == "" || v.Port != port || x == nil || x.ParentID != dev || x.GuestKind != model.GuestContainer {
			continue
		}
		h, _, err := net.SplitHostPort(targetHostPort(v.Check.Target))
		if err != nil || !slices.Contains(f.byIP[h], dev) {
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
