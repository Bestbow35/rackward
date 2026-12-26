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
