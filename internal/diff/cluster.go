package diff

import (
	"slices"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
)

// ClusterState is a Kubernetes cluster's apps as stored (decision 0139).
type ClusterState struct {
	model.Cluster           // DeviceID = stable device ID (the cluster's and each app's)
	ReadAt        time.Time `json:"read_at"`
}

// ClusterApp is the app of a Kubernetes cluster a route leads to (decision 0139), "" when it leads to none.
func (st *State) ClusterApp(rt model.Route) string {
	for i := range st.Clusters {
		cl := &st.Clusters[i]
		if cl.Source != rt.Source {
			continue
		}
		svc, _, _ := strings.Cut(rt.Backend, ".")
		for _, l := range cl.Links {
			if l.Host != rt.Host || l.Service != "" && l.Service != svc {
				continue
			}
			for _, w := range cl.Workloads {
				if w.ID == l.To {
					return w.DeviceID
				}
			}
		}
	}
	return ""
}

// ClusterPort is the app of a cluster that answers at an address and port (decision 0143), "" for none. A port a cluster opens
// is open on all its machines, while its app is asked at one of them.
func (st *State) ClusterPort(ip string, port int) string {
	at := ""
	for _, v := range st.Services {
		if v.Addr == "" || v.Port != port {
			continue
		}
		if v.Addr == ip {
			return v.DeviceID
		}
		if at == "" && slices.ContainsFunc(st.Clusters, func(c ClusterState) bool {
			return slices.Contains(c.Nodes, ip) && slices.Contains(c.Nodes, v.Addr)
		}) {
			at = v.DeviceID
		}
	}
	return at
}

// Entrances are the addresses a source's names are answered at besides its proxy's own device (decision 0143).
func (st *State) Entrances(source string) []string {
	for i := range st.Clusters {
		if st.Clusters[i].Source == source {
			return st.Clusters[i].Entrances
		}
	}
	return nil
}

// clusters carries them like routes: a source that answered replaces its own, one that failed keeps its last (marked by
// ReadAt), one no longer configured loses them. No events: its apps are guests, and those have theirs.
func (d *differ) clusters(next *State) {
	for _, c := range d.res.Clusters {
		c.DeviceID = d.stable(c.DeviceID)
		c.Workloads = slices.Clone(c.Workloads)
		for i := range c.Workloads {
			w := &c.Workloads[i]
			if w.DeviceID = d.stable(w.DeviceID); d.next[w.DeviceID] == nil {
				w.DeviceID = ""
			}
		}
		next.Clusters = append(next.Clusters, ClusterState{Cluster: c, ReadAt: d.o.Now})
	}
	next.Clusters = carry(next.Clusters, d.prev.Clusters, func(c *ClusterState) string { return c.Source }, d.failedKeeps)
	slices.SortStableFunc(next.Clusters, func(a, b ClusterState) int { return strings.Compare(a.Source, b.Source) })
}
