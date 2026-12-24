package truenas

import (
	"encoding/json"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// FileApps is app.query: the apps installed on the NAS.
const FileApps = "app.query.json"

// fileAppsNone says that an empty app list is the whole truth: the app
// service runs and has no apps (decision 0124).
const fileAppsNone = "_apps_none.txt"

func emptyList(b []byte) bool {
	var list []json.RawMessage
	return json.Unmarshal(b, &list) == nil && len(list) == 0
}

// appsQuery: never ask for an app's configuration, which holds its passwords.
var appsQuery = []any{[]any{}, map[string]any{"extra": map[string]any{"retrieve_config": false}}}

// Apps is app.query, reduced to what's read: no configuration, environment,
// volumes or networks are decoded, so a recording never holds them.
type Apps []wireApp

type wireApp struct {
	Name                  string  `json:"name" scrub:"name"`
	State                 string  `json:"state"` // RUNNING | DEPLOYING | STOPPING | STOPPED | CRASHED
	Version               string  `json:"version"`
	LatestVersion         *string `json:"latest_version"`
	UpgradeAvailable      bool    `json:"upgrade_available"`
	ImageUpdatesAvailable bool    `json:"image_updates_available"`
	CustomApp             bool    `json:"custom_app"`
	Metadata              struct {
		Title      string `json:"title,omitempty" scrub:"label"`
		AppVersion string `json:"app_version,omitempty"`
	} `json:"metadata"`
	Portals   portals `json:"portals,omitempty"`
	Workloads struct {
		UsedPorts []struct {
			Protocol  string `json:"protocol"`
			HostPorts []struct {
				Port int    `json:"host_port"`
				IP   string `json:"host_ip"`
			} `json:"host_ports"`
		} `json:"used_ports"`
		Containers []struct {
			State string `json:"state"` // running | starting | created | exited | crashed
		} `json:"container_details"`
	} `json:"active_workloads"`
}

// portals are an app's web pages ("Web UI": "http://0.0.0.0:30013/"), cut to
// scheme, host and port on decoding. A host name is replaced: all that counts
// is whether the address is the NAS's own, and a recording keeps no domain.
type portals map[string]string

const elsewhere = "elsewhere.invalid"

// UnmarshalJSON implements json.Unmarshaler.
func (p *portals) UnmarshalJSON(b []byte) error {
	var all map[string]any
	if err := json.Unmarshal(b, &all); err != nil {
		return err
	}
	out := portals{}
	for name, v := range all {
		s, _ := v.(string)
		u, err := url.Parse(s)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
			continue
		}
		host := u.Hostname()
		if _, err := netip.ParseAddr(host); err != nil {
			host = elsewhere
		}
		port := u.Port()
		if port == "" {
			port = map[string]string{"http": "80", "https": "443"}[u.Scheme]
		}
		if strings.Contains(host, ":") {
			host = "[" + host + "]"
		}
		out[name] = u.Scheme + "://" + host + ":" + port + "/"
	}
	*p = out
	return nil
}

// parseApps reports each app as a guest of the NAS: running or not, the TCP
// ports it publishes on the NAS (probed there), whether it crashed, and (with
// the NAS's own update status) its version and whether a newer one is offered.
func parseApps(snap *collector.Snapshot, raw collector.Raw, host string, updates bool) {
	var apps Apps
	// An answer in a shape not understood costs the apps, never the NAS.
	if ok, err := decode(raw, FileApps, &apps); err != nil {
		snap.Warnf("apps not read: %v", err)
		return
	} else if !ok {
		return
	}
	if _, none := raw[fileAppsNone]; none && len(apps) == 0 {
		snap.GuestsComplete = true
	}
	own := map[string]bool{host: true} // addresses that are the NAS
	for _, a := range snap.Addresses {
		if a.DeviceKey == devKey {
			own[a.IP] = true
		}
	}
	for i := range apps {
		a := &apps[i]
		if a.Name == "" {
			continue
		}
		key := "app:" + a.Name
		title := a.Metadata.Title
		if title == "" || a.CustomApp {
			title = a.Name
		}
		g := model.Device{Key: key, Kind: model.KindOther, Name: a.Name, ParentKey: devKey, GuestKind: model.GuestApp,
			GuestID: a.Name, OS: title, OSVersion: a.Version, Status: appStatus(a.State), Source: Kind}
		snap.Guests = append(snap.Guests, g)
		for _, s := range appServices(a, own) {
			s.DeviceKey = key
			snap.Services = append(snap.Services, s)
		}

		crashed := strings.EqualFold(a.State, "CRASHED")
		var reasons []string
		if crashed {
			reasons = append(reasons, "the app crashed")
		}
		for _, c := range a.Workloads.Containers {
			if strings.EqualFold(c.State, "crashed") && !crashed {
				reasons = append(reasons, "one of its containers crashed")
				break
			}
		}
		snap.HealthRead = append(snap.HealthRead, key)
		if len(reasons) > 0 || g.Status == model.StatusUp {
			h := model.Health{DeviceKey: key, Kind: model.HealthContainer, Name: a.Name, Status: model.HealthOK, Source: Kind}
			if len(reasons) > 0 {
				h.Status, h.Reasons = model.HealthDegraded, reasons
			}
			snap.Health = append(snap.Health, h)
		}

		if !updates || a.Version == "" {
			continue
		}
		u := model.UpdateInfo{DeviceKey: key, Source: snap.Collector, Product: title, Current: a.Version}
		switch {
		case a.UpgradeAvailable && a.LatestVersion != nil:
			u.Latest = *a.LatestVersion
		case a.ImageUpdatesAvailable:
			u.Latest = a.Version + " (newer image)"
		}
		if v := a.Metadata.AppVersion; v != "" && !a.CustomApp {
			u.Notes = "runs " + title + " " + v
		}
		snap.Updates = append(snap.Updates, u)
	}
}

// appStatus: an app being deployed or stopped is neither up nor down yet.
func appStatus(s string) model.Status {
	switch strings.ToUpper(s) {
	case "RUNNING":
		return model.StatusUp
	case "STOPPED", "CRASHED":
		return model.StatusDown
	}
	return model.StatusUnknown
}

// appServices are the app's TCP ports on the NAS, by port: what it publishes,
// and its web pages' (an app on the host's network publishes none). A port
// bound to loopback can't be reached, and a page at another address says
// nothing about the NAS's ports.
func appServices(a *wireApp, own map[string]bool) []model.Service {
	scheme := map[int]string{}
	for _, p := range a.Workloads.UsedPorts {
		if p.Protocol != "" && !strings.EqualFold(p.Protocol, "tcp") {
			continue
		}
		for _, h := range p.HostPorts {
			if ip, err := netip.ParseAddr(h.IP); err == nil && ip.IsLoopback() {
				continue
			}
			if h.Port > 0 && h.Port < 65536 {
				scheme[h.Port] = ""
			}
		}
	}
	names := make([]string, 0, len(a.Portals))
	for n := range a.Portals {
		names = append(names, n)
	}
	slices.Sort(names)
	for _, n := range names {
		u, err := url.Parse(a.Portals[n])
		if err != nil {
			continue
		}
		port, err := strconv.Atoi(u.Port())
		if err != nil || port <= 0 || port > 65535 {
			continue
		}
		_, published := scheme[port]
		ip, err := netip.ParseAddr(u.Hostname())
		nas := err == nil && (ip.IsUnspecified() || own[ip.String()])
		if (published || nas) && scheme[port] == "" {
			scheme[port] = u.Scheme
		}
	}
	ports := make([]int, 0, len(scheme))
	for p := range scheme {
		ports = append(ports, p)
	}
	slices.Sort(ports)
	var out []model.Service
	for _, p := range ports {
		out = append(out, model.Service{Port: p, Protocol: scheme[p], Source: Kind})
	}
	return out
}
