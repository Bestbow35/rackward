package kubernetes

import (
	"encoding/json"
	"fmt"
	"net/netip"
	"sort"
	"strings"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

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

	sort.Slice(nodes.Items, func(i, j int) bool { return nodes.Items[i].Metadata.Name < nodes.Items[j].Metadata.Name })

	nodeKeyByName := map[string]string{}
	var primaryNodeKey string
	for _, n := range nodes.Items {
		nName := strings.TrimSpace(n.Metadata.Name)
		if nName == "" {
			continue
		}
		key := "node:" + nName
		nodeKeyByName[nName] = key

		ready, nodeReasons := nodeHealth(n.Status.Conditions)
		st := model.StatusUp
		if !ready {
			st = model.StatusDown
		} else if primaryNodeKey == "" {
			primaryNodeKey = key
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
			seenIP[ip] = true
			if dev.MgmtIP == "" || addr.Type == "InternalIP" {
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
	if primaryNodeKey == "" && len(snap.Devices) > 0 {
		primaryNodeKey = snap.Devices[0].Key
	}

	// Pods as container guests attached to their scheduled node.
	for _, p := range pods.Items {
		ns := p.Metadata.Namespace
		if len(namespaces) > 0 && !namespaces[ns] {
			continue
		}
		if strings.EqualFold(p.Status.Phase, "Succeeded") {
			continue // completed Job pods don't clutter the live topology
		}
		pName := p.Metadata.Name
		if pName == "" {
			continue
		}
		parentKey := nodeKeyByName[p.Spec.NodeName]
		if parentKey == "" {
			parentKey = primaryNodeKey
		}

		fullName := pName
		if ns != "" {
			fullName = ns + "/" + pName
		}
		key := "pod:" + fullName

		up, hst, reasons := podHealth(&p)
		st := model.StatusDown
		if up {
			st = model.StatusUp
		}

		img, digest := primaryImage(&p)
		snap.Guests = append(snap.Guests, model.Device{
			Key:         key,
			Kind:        model.KindOther,
			Name:        fullName,
			ParentKey:   parentKey,
			GuestKind:   model.GuestContainer,
			GuestID:     fullName,
			Image:       img,
			ImageDigest: digest,
			Status:      st,
			Source:      Kind,
		})
		snap.HealthRead = append(snap.HealthRead, key)
		if hst != model.HealthOK {
			snap.Health = append(snap.Health, model.Health{
				DeviceKey: key,
				Kind:      model.HealthContainer,
				Name:      fullName,
				Status:    hst,
				Reasons:   reasons,
				Source:    Kind,
			})
		}
	}
	snap.GuestsComplete = true

	// NodePort and LoadBalancer Services as service hints on the primary node.
	if primaryNodeKey != "" {
		seenPort := map[int]bool{}
		for _, svc := range svcs.Items {
			ns := svc.Metadata.Namespace
			if len(namespaces) > 0 && !namespaces[ns] {
				continue
			}
			svcType := strings.ToLower(svc.Spec.Type)
			if svcType != "nodeport" && svcType != "loadbalancer" {
				continue
			}
			svcName := svc.Metadata.Name
			if ns != "" {
				svcName = ns + "/" + svcName
			}
			for _, sp := range svc.Spec.Ports {
				if sp.Protocol != "" && !strings.EqualFold(sp.Protocol, "tcp") {
					continue
				}
				port := sp.NodePort
				if port == 0 && svcType == "loadbalancer" {
					port = sp.Port
				}
				if port <= 0 || port > 65535 || seenPort[port] {
					continue
				}
				seenPort[port] = true
				snap.Services = append(snap.Services, model.Service{
					DeviceKey: primaryNodeKey,
					Name:      svcName,
					Port:      port,
					Source:    Kind,
				})
			}
		}
	}

	// networking.k8s.io/v1 Ingresses as routes.
	for _, ing := range ingresses.Items {
		ns := ing.Metadata.Namespace
		if len(namespaces) > 0 && !namespaces[ns] {
			continue
		}
		tlsHosts := map[string]bool{}
		for _, t := range ing.Spec.TLS {
			for _, h := range t.Hosts {
				tlsHosts[strings.ToLower(strings.TrimSpace(h))] = true
			}
		}
		for _, rule := range ing.Spec.Rules {
			host := strings.ToLower(strings.TrimSpace(rule.Host))
			if host == "" || rule.HTTP == nil {
				continue
			}
			for _, p := range rule.HTTP.Paths {
				backend := ""
				if p.Backend.Service != nil && p.Backend.Service.Name != "" {
					backend = p.Backend.Service.Name
					if ns != "" {
						backend = ns + "/" + backend
					}
					if p.Backend.Service.Port.Number > 0 {
						backend = fmt.Sprintf("http://%s:%d", backend, p.Backend.Service.Port.Number)
					}
				}
				snap.Routes = append(snap.Routes, model.Route{
					DeviceKey: primaryNodeKey,
					Proxy:     Kind,
					Name:      ns + "/" + ing.Metadata.Name,
					Host:      host,
					Path:      p.Path,
					Backend:   backend,
					TLS:       tlsHosts[host],
					Enabled:   true,
					Source:    name,
				})
			}
		}
	}

	snap.Sort()
	return snap, nil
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

func podHealth(p *Pod) (up bool, hst model.HealthStatus, reasons []string) {
	phase := strings.ToLower(p.Status.Phase)
	up = phase == "running"
	hst = model.HealthOK

	if !up && phase != "" {
		hst = model.HealthDegraded
		reasons = append(reasons, "phase="+p.Status.Phase)
	}
	for _, cs := range p.Status.ContainerStatuses {
		if cs.State != nil && cs.State.Waiting != nil && cs.State.Waiting.Reason != "" {
			r := cs.State.Waiting.Reason
			if r == "CrashLoopBackOff" || r == "ImagePullBackOff" || r == "ErrImagePull" || r == "CreateContainerConfigError" {
				up = false
				hst = model.HealthDegraded
				reasons = append(reasons, fmt.Sprintf("%s: %s", cs.Name, r))
			}
		}
		if up && !cs.Ready {
			if hst == model.HealthOK {
				hst = model.HealthWarning
			}
			reasons = append(reasons, fmt.Sprintf("%s: not ready", cs.Name))
		}
	}
	return up, hst, reasons
}

func primaryImage(p *Pod) (image, digest string) {
	if len(p.Status.ContainerStatuses) > 0 {
		cs := p.Status.ContainerStatuses[0]
		image = cs.Image
		if _, after, ok := strings.Cut(cs.ImageID, "sha256:"); ok {
			digest = "sha256:" + after
		}
	}
	if image == "" && len(p.Spec.Containers) > 0 {
		image = p.Spec.Containers[0].Image
	}
	return image, digest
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
