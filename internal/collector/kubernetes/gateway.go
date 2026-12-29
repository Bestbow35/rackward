package kubernetes

import (
	"cmp"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// The Gateway API (decision 0191): an HTTPRoute hangs on the listeners of a Gateway, or of a
// ListenerSet that adds some to a Gateway, and leads its names to services.

// parents are what a route can hang on, by namespace/name.
type parents struct {
	gateways map[string]*Gateway
	sets     map[string]*ListenerSet
}

func parentsOf(gateways []Gateway, sets []ListenerSet) parents {
	p := parents{map[string]*Gateway{}, map[string]*ListenerSet{}}
	for i := range gateways {
		p.gateways[gateways[i].Metadata.Namespace+"/"+gateways[i].Metadata.Name] = &gateways[i]
	}
	for i := range sets {
		p.sets[sets[i].Metadata.Namespace+"/"+sets[i].Metadata.Name] = &sets[i]
	}
	return p
}

// find gives the listeners a route in ns hangs on by ref, the Gateway they are on (namespace/name, "" when not known) and
// the addresses it answers at. A ListenerSet's are its Gateway's.
func (p parents) find(ns string, ref ParentRef) (on []Listener, gateway string, ips []string) {
	key := cmp.Or(ref.Namespace, ns) + "/" + ref.Name
	var all []Listener
	var g *Gateway
	if ref.Kind == "ListenerSet" {
		if set := p.sets[key]; set != nil {
			all = set.Spec.Listeners
			gateway = cmp.Or(set.Spec.ParentRef.Namespace, set.Metadata.Namespace) + "/" + set.Spec.ParentRef.Name
			g = p.gateways[gateway]
		}
	} else {
		gateway = key
		if g = p.gateways[key]; g != nil {
			all = g.Spec.Listeners
		}
	}
	for _, l := range all {
		if (ref.SectionName == "" || ref.SectionName == l.Name) && (ref.Port == 0 || ref.Port == l.Port) {
			on = append(on, l)
		}
	}
	if g != nil {
		ips = addresses(g)
	}
	return on, gateway, ips
}

// attachment is what a route's parents say of a route: the names it answers, those served over HTTPS, and where.
type attachment struct {
	hosts []string
	tls   map[string]bool
	at    map[string][]string // name → the Gateways' addresses
	via   map[string][]string // name → the Gateways, namespace/name
}

// attach follows a route to its parents. A route that hangs on no Gateway or ListenerSet (a service mesh's, or one every Gateway refused) answers
// no name from outside.
func attach(r *HTTPRoute, from parents) attachment {
	a := attachment{tls: map[string]bool{}, at: map[string][]string{}, via: map[string][]string{}}
	for _, ref := range r.Spec.ParentRefs {
		if ref.Kind != "" && ref.Kind != "Gateway" && ref.Kind != "ListenerSet" || refused(r, ref) {
			continue
		}
		on, gateway, ips := from.find(r.Metadata.Namespace, ref)
		names := r.Spec.Hostnames
		if len(names) == 0 { // then the listeners' names are the route's
			for _, l := range on {
				names = append(names, l.Hostname)
			}
		}
		for _, h := range names {
			h = strings.ToLower(strings.TrimSpace(h))
			if h == "" {
				continue
			}
			if !slices.Contains(a.hosts, h) {
				a.hosts = append(a.hosts, h)
			}
			if gateway != "" && !slices.Contains(a.via[h], gateway) {
				a.via[h] = append(a.via[h], gateway)
			}
			for _, l := range on {
				if strings.EqualFold(l.Protocol, "HTTPS") && covers(l.Hostname, h) {
					a.tls[h] = true
				}
			}
			for _, ip := range ips {
				if !slices.Contains(a.at[h], ip) {
					a.at[h] = append(a.at[h], ip)
				}
			}
		}
	}
	return a
}

// covers: a listener for this name (or, "*.", for names under it; none, for every name) takes host.
func covers(listener, host string) bool {
	l := strings.ToLower(listener)
	if rest, ok := strings.CutPrefix(l, "*"); ok {
		return strings.HasSuffix(host, rest)
	}
	return l == "" || l == host
}

// refused: the Gateway said it doesn't take the route.
func refused(r *HTTPRoute, ref ParentRef) bool {
	for _, p := range r.Status.Parents {
		if p.ParentRef.Name != ref.Name || cmp.Or(p.ParentRef.Namespace, r.Metadata.Namespace) != cmp.Or(ref.Namespace, r.Metadata.Namespace) ||
			p.ParentRef.SectionName != ref.SectionName {
			continue
		}
		for _, c := range p.Conditions {
			if c.Type == "Accepted" && c.Status == "False" {
				return true
			}
		}
	}
	return false
}

func addresses(g *Gateway) []string {
	var out []string
	for _, x := range g.Status.Addresses {
		if a, err := netip.ParseAddr(strings.TrimSpace(x.Value)); err == nil {
			out = append(out, a.Unmap().String())
		}
	}
	return out
}

// gatewayAddresses says where each name of an HTTPRoute is answered.
func gatewayAddresses(raw collector.Raw) (map[string][]string, error) {
	var gateways GatewayList
	if err := unmarshal(raw, FileGateways, &gateways, false); err != nil {
		return nil, err
	}
	var sets ListenerSetList
	if err := unmarshal(raw, FileListenerSets, &sets, false); err != nil {
		return nil, err
	}
	var routes HTTPRouteList
	if err := unmarshal(raw, FileHTTPRoutes, &routes, false); err != nil {
		return nil, err
	}
	all, out := parentsOf(gateways.Items, sets.Items), map[string][]string{}
	for i := range routes.Items {
		for h, ips := range attach(&routes.Items[i], all).at {
			out[h] = ips
		}
	}
	return out, nil
}

// httpRoute are the routes of an HTTPRoute; its links are added.
func (l *linker) httpRoute(source, entry string, r *HTTPRoute, from parents) []model.Route {
	ns := r.Metadata.Namespace
	a := attach(r, from)
	var out []model.Route
	seen := map[string]bool{}
	for _, host := range a.hosts {
		for _, rule := range r.Spec.Rules {
			paths := []string{""}
			if len(rule.Matches) > 0 {
				paths = paths[:0]
				for _, m := range rule.Matches {
					path := ""
					if m.Path != nil {
						path = strings.TrimSuffix(m.Path.Value, "/")
					}
					paths = append(paths, path)
				}
			}
			for _, b := range rule.BackendRefs { // none: a redirect
				if b.Kind != "" && b.Kind != "Service" || b.Group != "" || b.Name == "" || b.Weight != nil && *b.Weight == 0 {
					continue
				}
				in := cmp.Or(b.Namespace, ns)
				backend := b.Name + "." + in + ".svc"
				if b.Port > 0 {
					backend += ":" + strconv.Itoa(b.Port)
				}
				for _, path := range paths {
					if key := host + "|" + path + "|" + backend; !seen[key] {
						seen[key] = true
						out = append(out, model.Route{DeviceKey: entry, Proxy: model.ProxyGateway + strings.Join(a.via[host], ","), Name: ns + "/" + r.Metadata.Name, Host: host,
							Path: path, Backend: backend, TLS: a.tls[host], Enabled: true, Source: source})
					}
				}
				for _, to := range l.ws.behind(l.svcs, in, b.Name) {
					l.add(model.ClusterLink{Host: host, To: to, Via: model.ViaIngress, TLS: a.tls[host], Service: b.Name})
				}
			}
		}
	}
	return out
}

// oneByName makes one route of those a name has through several HTTPRoutes to the same place, say one per Gateway: it
// names all the Gateways.
func oneByName(routes []model.Route) []model.Route {
	at := map[string]int{}
	var out []model.Route
	for _, r := range routes {
		i, ok := at[r.Key()]
		if !ok {
			at[r.Key()] = len(out)
			out = append(out, r)
			continue
		}
		via := append(strings.Split(strings.TrimPrefix(out[i].Proxy, model.ProxyGateway), ","),
			strings.Split(strings.TrimPrefix(r.Proxy, model.ProxyGateway), ",")...)
		slices.Sort(via)
		out[i].Proxy = model.ProxyGateway + strings.Join(slices.DeleteFunc(slices.Compact(via), func(g string) bool { return g == "" }), ",")
		out[i].TLS = out[i].TLS || r.TLS
	}
	return out
}
