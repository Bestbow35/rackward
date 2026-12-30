package kubernetes

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/proxy"
	"github.com/Bestbow35/rackward/internal/model"
)

// clusterKey is the cluster itself in the snapshot: its apps are its guests, whichever node they are on now.
const clusterKey = "cluster"

// Parse is the kubernetes kind's registered parser. Pure: no I/O.
func Parse(name string, raw collector.Raw) (*collector.Snapshot, error) {
	return parseWithFilter(name, raw, nil)
}

func parseWithFilter(name string, raw collector.Raw, namespaces map[string]bool) (*collector.Snapshot, error) {
	snap := collector.NewSnapshot(name, Kind)
	for _, l := range strings.Split(string(raw[FileMissing]), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			snap.Warnf("%s", l)
		}
	}

	var nodes NodeList
	if err := unmarshal(raw, FileNodes, &nodes, true); err != nil {
		return nil, err
	}
	var pods PodList
	if err := unmarshal(raw, FilePods, &pods, true); err != nil {
		return nil, err
	}
	var svcs ServiceList
	if err := unmarshal(raw, FileServices, &svcs, false); err != nil {
		return nil, err
	}
	var ingresses IngressList
	if err := unmarshal(raw, FileIngresses, &ingresses, false); err != nil {
		return nil, err
	}
	var gateways GatewayList
	if err := unmarshal(raw, FileGateways, &gateways, false); err != nil {
		return nil, err
	}
	var listenerSets ListenerSetList
	if err := unmarshal(raw, FileListenerSets, &listenerSets, false); err != nil {
		return nil, err
	}
	var httpRoutes HTTPRouteList
	if err := unmarshal(raw, FileHTTPRoutes, &httpRoutes, false); err != nil {
		return nil, err
	}
	var domains DomainMappingList
	if err := unmarshal(raw, FileDomains, &domains, false); err != nil {
		return nil, err
	}
	var traffic Traffic
	if err := unmarshal(raw, FileTraffic, &traffic, false); err != nil {
		return nil, err
	}
	own := map[string][]Workload{}
	whole := true // everything the cluster runs is listed: an app that is missing was deleted (decision 0162)
	for kind, file := range map[string]string{"Deployment": FileDeployments, "StatefulSet": FileStatefulSets, "DaemonSet": FileDaemonSets} {
		var l WorkloadList
		if err := unmarshal(raw, file, &l, false); err != nil {
			return nil, err
		}
		own[kind] = l.Items
		whole = whole && len(raw[file]) > 0
	}
	in := func(ns string) bool { return len(namespaces) == 0 || namespaces[ns] }

	sort.Slice(nodes.Items, func(i, j int) bool { return nodes.Items[i].Metadata.Name < nodes.Items[j].Metadata.Name })

	// Names lead to a cluster through any of its nodes. One stands for them, always the same one: the first by name.
	entry, entryIP := "", ""
	nodeIP := map[string]string{} // address → node
	for _, n := range nodes.Items {
		nName := strings.TrimSpace(n.Metadata.Name)
		if nName == "" {
			continue
		}
		key := "node:" + nName
		entry = cmp.Or(entry, key)

		ready, nodeReasons := nodeHealth(n.Status.Conditions)
		st := model.StatusUp
		if !ready {
			st = model.StatusDown
		}

		osLabel := strings.TrimSpace(n.Status.NodeInfo.OSImage)
		if kv := strings.TrimSpace(n.Status.NodeInfo.KubeletVersion); kv != "" {
			if osLabel != "" {
				osLabel += " (" + kv + ")"
			} else {
				osLabel = kv
			}
		}

		dev := model.Device{
			Key:      key,
			Kind:     model.KindServer,
			Name:     nName,
			Hostname: nName,
			OS:       osLabel,
			Observed: true,
			Status:   st,
			Source:   Kind,
		}

		seenIP := map[string]bool{}
		for _, addr := range n.Status.Addresses {
			if addr.Type == "Hostname" && addr.Address != "" {
				dev.Hostname = addr.Address
				continue
			}
			a, err := netip.ParseAddr(strings.TrimSpace(addr.Address))
			if err != nil || a.IsLoopback() || a.IsUnspecified() {
				continue
			}
			ip := a.Unmap().String()
			if seenIP[ip] {
				continue
			}
			seenIP[ip], nodeIP[ip] = true, key
			if key == entry && entryIP == "" && a.Unmap().Is4() {
				entryIP = ip
			}
			if dev.MgmtIP == "" {
				dev.MgmtIP = ip
			}
			snap.Addresses = append(snap.Addresses, model.Address{
				DeviceKey: key,
				IP:        ip,
				Source:    Kind,
			})
		}

		snap.Devices = append(snap.Devices, dev)
		snap.HealthRead = append(snap.HealthRead, key)
		if !ready || len(nodeReasons) > 0 {
			hst := model.HealthWarning
			if !ready {
				hst = model.HealthDegraded
			}
			snap.Health = append(snap.Health, model.Health{
				DeviceKey: key,
				Kind:      model.HealthContainer,
				Name:      "node:" + nName,
				Status:    hst,
				Reasons:   nodeReasons,
				Source:    Kind,
			})
		}
	}
	// The cluster and its apps.
	version := ""
	for _, n := range nodes.Items {
		version = cmp.Or(version, strings.TrimSpace(n.Status.NodeInfo.KubeletVersion))
	}
	snap.Devices = append(snap.Devices, model.Device{Key: clusterKey, Kind: model.KindOther, Name: name, Model: "Kubernetes cluster",
		OS: "Kubernetes", OSVersion: version, Status: model.StatusUp, Source: Kind})
	ws := readWorkloads(pods.Items, own, in)
	k3s := strings.Contains(version, "+k3s")
	for _, w := range ws.sorted() {
		if w.install != nil {
			w.install.K3s = k3s
			if !k3s && w.install.By == model.InstallK3s { // RKE2 and Rancher leave the same marks
				w.install.By = model.InstallKubectl
			}
		}
		snap.Guests = append(snap.Guests, model.Device{Key: w.DeviceKey, Kind: model.KindOther, Name: w.ID, ParentKey: clusterKey,
			GuestKind: model.GuestContainer, GuestID: w.ID, Image: w.Image, ImageDigest: w.digest, Status: w.Status,
			PortNote: model.PortNoteCluster, Install: w.install, Source: Kind})
		snap.HealthRead = append(snap.HealthRead, w.DeviceKey)
		if w.Want > 0 {
			snap.Health = append(snap.Health, model.Health{DeviceKey: w.DeviceKey, Kind: model.HealthContainer, Name: w.ID,
				Status: w.health(), Reasons: w.Reasons, Source: Kind})
		}
	}
	snap.GuestsComplete = true

	byName := map[string]*Service{}
	for i := range svcs.Items {
		s := &svcs.Items[i]
		byName[s.Metadata.Namespace+"/"+s.Metadata.Name] = s
		if in(s.Metadata.Namespace) {
			hints(snap, s, ws.behind(byName, s.Metadata.Namespace, s.Metadata.Name), entry, entryIP, nodeIP)
		}
	}

	links := &linker{ws: ws, svcs: byName, seen: map[string]int{}}
	for _, ing := range ingresses.Items {
		if in(ing.Metadata.Namespace) {
			snap.Routes = append(snap.Routes, links.ingress(name, entry, &ing)...)
		}
	}
	attached := parentsOf(gateways.Items, listenerSets.Items)
	var byGateway []model.Route
	for i := range httpRoutes.Items {
		if r := &httpRoutes.Items[i]; in(r.Metadata.Namespace) {
			byGateway = append(byGateway, links.httpRoute(name, entry, r, attached)...)
		}
	}
	snap.Routes = append(snap.Routes, oneByName(byGateway)...)
	for _, d := range domains.Items {
		if to := d.Metadata.Namespace + "/" + d.Spec.Ref.Name; ws.byID[to] != nil {
			host := strings.ToLower(d.Metadata.Name)
			links.add(model.ClusterLink{Host: host, To: to, Via: model.ViaIngress, TLS: true})
			snap.Routes = append(snap.Routes, model.Route{DeviceKey: entry, Proxy: Kind, Name: d.Metadata.Name, Host: host,
				Backend: to + " (Knative)", TLS: true, Enabled: true, Source: name})
		}
	}
	links.env()
	links.traffic(&traffic)
	c := model.Cluster{DeviceKey: clusterKey, Source: name, Workloads: []model.ClusterWorkload{}, Links: links.out,
		Entrances: entrances(ingresses.Items, gateways.Items, nodeIP), Nodes: slices.Sorted(maps.Keys(nodeIP))}
	if b, ok := raw[FileCerts]; ok {
		var certs []proxy.Cert
		if err := json.Unmarshal(b, &certs); err != nil {
			return nil, fmt.Errorf("kubernetes certificates: %w", err)
		}
		// With the cluster, not with the node they were read at: that one may be another tomorrow.
		snap.HealthRead = append(snap.HealthRead, clusterKey)
		// A Gateway that didn't answer: what was read there last still counts.
		if slices.ContainsFunc(snap.Routes, func(r model.Route) bool {
			h := proxy.CertHost(r.Host)
			return r.TLS && h != "" && !slices.ContainsFunc(certs, func(c proxy.Cert) bool { return c.Host == h })
		}) {
			snap.HealthPartly = append(snap.HealthPartly, clusterKey)
		}
		snap.Health = append(snap.Health, proxy.CertHealth(clusterKey, Kind, certs)...)
	}
	for _, w := range ws.sorted() {
		c.Workloads = append(c.Workloads, w.ClusterWorkload)
	}
	snap.Clusters = append(snap.Clusters, c)

	snap.Sort()
	if whole && len(snap.Guests) > 0 {
		snap.GuestLists = append(snap.GuestLists, "app:")
	}
	return snap, nil
}

// hints names the ports a service can be reached at from outside the cluster. They belong to the one app behind it (apps), and
// are asked at the cluster's address for them (decision 0143): the service's own port on a node that a load balancer like
// K3s's puts it on, or at the private address a load balancer like MetalLB gave it; else its node port. A service with no app
// or several stays with the node.
func hints(snap *collector.Snapshot, s *Service, apps []string, entry, entryIP string, nodeIP map[string]string) {
	kind := strings.ToLower(s.Spec.Type)
	if entry == "" || kind != "nodeport" && kind != "loadbalancer" {
		return
	}
	on, addr, balanced, own := entry, entryIP, false, ""
	for _, x := range s.Status.LoadBalancer.Ingress {
		a, err := netip.ParseAddr(strings.TrimSpace(x.IP))
		if err != nil || !a.Unmap().Is4() {
			continue
		}
		ip := a.Unmap().String()
		if key := nodeIP[ip]; key == "" {
			if a.Unmap().IsPrivate() && (own == "" || ip < own) {
				own = ip
			}
		} else if !balanced || key < on {
			on, addr, balanced = key, ip, true
		}
	}
	if !balanced && own != "" && len(apps) == 1 {
		addr, balanced = own, true
	}
	for _, p := range s.Spec.Ports {
		if p.Protocol != "" && !strings.EqualFold(p.Protocol, "tcp") {
			continue
		}
		port := p.NodePort
		if balanced {
			port = p.Port
		}
		if port <= 0 || port > 65535 {
			continue
		}
		v := model.Service{DeviceKey: on, Name: s.Metadata.Namespace + "/" + s.Metadata.Name, Port: port, Source: Kind}
		if len(apps) == 1 && addr != "" {
			v.DeviceKey, v.Addr = "app:"+apps[0], addr
		}
		snap.Services = append(snap.Services, v)
	}
}

// entrances are the addresses the cluster's names are answered at: what its Ingresses and Gateways say, else every node.
func entrances(ingresses []Ingress, gateways []Gateway, nodeIP map[string]string) []string {
	at := map[string]bool{}
	for i := range ingresses {
		for _, x := range ingresses[i].Status.LoadBalancer.Ingress {
			if a, err := netip.ParseAddr(strings.TrimSpace(x.IP)); err == nil {
				at[a.Unmap().String()] = true
			}
		}
	}
	said := len(at) > 0
	for i := range gateways {
		for _, ip := range addresses(&gateways[i]) {
			at[ip] = true
		}
	}
	// Ingresses that name no address are answered on every node, whatever the Gateways say.
	if len(at) == 0 || !said && len(ingresses) > 0 {
		for ip := range nodeIP {
			at[ip] = true
		}
	}
	return slices.Sorted(maps.Keys(at))
}

// linker collects what leads to what: one link per pair, with everything known about it.
type linker struct {
	ws   *workloads
	svcs map[string]*Service
	seen map[string]int
	out  []model.ClusterLink
}

func (l *linker) add(x model.ClusterLink) {
	if x.From == x.To {
		return
	}
	key := x.From + "|" + x.Host + "|" + x.To
	i, ok := l.seen[key]
	if !ok {
		l.seen[key] = len(l.out)
		l.out = append(l.out, x)
		return
	}
	o := &l.out[i]
	o.TLS = o.TLS || x.TLS
	o.Requests += x.Requests
	o.Errors += x.Errors
	if x.Via == model.ViaTraffic {
		o.Via = x.Via // counted is better than configured
	}
}

// ingress are the routes of an Ingress; its links are added.
func (l *linker) ingress(source, entry string, ing *Ingress) []model.Route {
	ns := ing.Metadata.Namespace
	tls := map[string]bool{}
	for _, t := range ing.Spec.TLS {
		for _, h := range t.Hosts {
			tls[strings.ToLower(strings.TrimSpace(h))] = true
		}
	}
	var out []model.Route
	for _, rule := range ing.Spec.Rules {
		host := strings.ToLower(strings.TrimSpace(rule.Host))
		if host == "" || rule.HTTP == nil {
			continue
		}
		for _, p := range rule.HTTP.Paths {
			b := p.Backend.Service
			if b == nil || b.Name == "" {
				continue
			}
			port := b.Port.Name
			if b.Port.Number > 0 {
				port = strconv.Itoa(b.Port.Number)
			}
			out = append(out, model.Route{DeviceKey: entry, Proxy: Kind, Name: ns + "/" + ing.Metadata.Name, Host: host,
				Path: strings.TrimSuffix(p.Path, "/"), Backend: strings.TrimSuffix(b.Name+"."+ns+".svc:"+port, ":"), TLS: tls[host], Enabled: true, Source: source})
			for _, to := range l.ws.behind(l.svcs, ns, b.Name) {
				l.add(model.ClusterLink{Host: host, To: to, Via: model.ViaIngress, TLS: tls[host], Service: b.Name})
			}
		}
	}
	return out
}

// env links each workload to the services its environment names.
func (l *linker) env() {
	for _, w := range l.ws.sorted() {
		for _, e := range w.uses {
			for _, h := range e.Services {
				if part := strings.Split(h, "."); len(part) == 3 {
					for _, to := range l.ws.behind(l.svcs, part[1], part[0]) {
						l.add(model.ClusterLink{From: w.ID, To: to, Via: model.ViaEnv, Service: part[0], Env: e.Name})
					}
				}
			}
		}
	}
}

// traffic adds the requests Istio counted.
func (l *linker) traffic(t *Traffic) {
	id := func(ns, name string) string {
		x := cmp.Or(l.ws.alias[ns+"/"+name], ns+"/"+name)
		if l.ws.byID[x] == nil {
			return ""
		}
		return x
	}
	for _, r := range t.Data.Result {
		m := r.Metric
		from, to := id(m.FromNamespace, m.From), id(m.ToNamespace, m.To)
		if from == "" || to == "" || len(r.Value) != 2 {
			continue
		}
		text, _ := r.Value[1].(string)
		n, err := strconv.ParseFloat(text, 64)
		if err != nil || n < 0.5 || n > 1e12 {
			continue
		}
		x := model.ClusterLink{From: from, To: to, Via: model.ViaTraffic, Requests: int(n + 0.5)}
		if strings.HasPrefix(m.Code, "5") {
			x.Errors = x.Requests
		}
		l.add(x)
	}
}

func nodeHealth(conds []NodeCondition) (ready bool, reasons []string) {
	for _, c := range conds {
		switch c.Type {
		case "Ready":
			if strings.EqualFold(c.Status, "True") {
				ready = true
			} else {
				reasons = append(reasons, fmt.Sprintf("NotReady (%s)", c.Reason))
			}
		case "MemoryPressure", "DiskPressure", "PIDPressure":
			if strings.EqualFold(c.Status, "True") {
				reasons = append(reasons, c.Type)
			}
		}
	}
	return ready, reasons
}

func unmarshal(raw collector.Raw, file string, dst any, required bool) error {
	b, ok := raw[file]
	if !ok {
		if required {
			return fmt.Errorf("%s missing", file)
		}
		return nil
	}
	if err := json.Unmarshal(b, dst); err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	return nil
}
