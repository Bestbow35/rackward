package api

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/checks"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// UncheckedDTO is a running container (or host app) that has no service, and
// why (decision 0125). The page's words are in web/src/unchecked.ts.
type UncheckedDTO struct {
	DeviceID string `json:"device_id"`
	Name     string `json:"name"`
	HostID   string `json:"host_id,omitempty"`
	HostName string `json:"host_name,omitempty"`
	// Reason: host_network | shares | loopback | udp | no_ports (what its
	// source says, model.PortNote…), no_answer (tried, nothing there), looking
	// (a port was added by hand just now), no_address (nowhere to try) or
	// unknown (its source says nothing).
	Reason string `json:"reason"`
	With   string `json:"with,omitempty"`  // shares: the container whose network it uses
	Ports  []int  `json:"ports,omitempty"` // no_answer: the ports that were tried by name
	// Added are the ports of it that were added by hand.
	Added []AddedPortDTO `json:"added,omitempty"`
}

// uncheckedAfter is how long a new container has to be found by discovery
// before "nothing answered" is said about it.
const uncheckedAfter = 5 * time.Minute

// unchecked lists the present, running containers without a service of their
// own, by host and name. discover: discovery is on, so what has a port and
// no service was tried. A host's own app (a Synology package) is listed only
// when it names a port: most of them have none and nothing is missing.
// One whose service was removed by hand is under Removed instead. A cluster's app is listed only when it opens a port:
// most are meant to be reached from inside the cluster alone, and nothing is missing (decision 0143).
func unchecked(st *diff.State, svcs []store.Service, byHand []store.ServicePort, removed []store.RemovedService, discover bool, now time.Time) []UncheckedDTO {
	st = store.WithServicePorts(st, byHand)
	has := map[string]bool{}
	for _, v := range svcs {
		has[v.DeviceID] = true
	}
	for _, r := range removed {
		has[r.DeviceID] = true
	}
	hints := map[string][]int{}
	for _, v := range st.Services {
		if v.Port > 0 && !slices.Contains(hints[v.DeviceID], v.Port) {
			hints[v.DeviceID] = append(hints[v.DeviceID], v.Port)
		}
	}
	tried := map[string]bool{}
	for _, t := range checks.Targets(st) {
		tried[t.DeviceID] = true
	}
	byID := map[string]*diff.Device{}
	for i := range st.Devices {
		byID[st.Devices[i].ID] = &st.Devices[i]
	}
	var out []UncheckedDTO
	for i := range st.Devices {
		d := &st.Devices[i]
		ports := hints[d.ID]
		if !d.Present || d.Status != model.StatusUp || has[d.ID] || (d.PortNote == model.PortNoteCluster && len(ports) == 0) ||
			(d.GuestKind != model.GuestContainer && (d.GuestKind != model.GuestApp || len(ports) == 0)) {
			continue
		}
		u := UncheckedDTO{DeviceID: d.ID, Name: displayName(d), HostID: d.ParentID, Added: addedPorts(d.ID, byHand, svcs, now)}
		if h := byID[d.ParentID]; h != nil {
			u.HostName = displayName(h)
		}
		switch {
		case len(ports) > 0 && !tried[d.ID]:
			u.Reason = "no_address"
		case discover && slices.ContainsFunc(u.Added, func(p AddedPortDTO) bool { return p.Looking }):
			u.Reason = "looking"
		case len(ports) > 0, tried[d.ID] && d.PortNote != model.PortNoteUDP:
			// It has a port, or an address of its own where the usual ones are tried.
			if !discover || (len(u.Added) == 0 && now.Sub(d.FirstSeen) < uncheckedAfter) {
				continue
			}
			slices.Sort(ports)
			u.Reason, u.Ports = "no_answer", ports
		case strings.HasPrefix(d.PortNote, model.PortNoteShares):
			u.Reason = strings.TrimSuffix(model.PortNoteShares, ":")
			u.With = strings.TrimPrefix(d.PortNote, model.PortNoteShares)
		case d.PortNote != "":
			u.Reason = d.PortNote
		default:
			u.Reason = "unknown"
		}
		out = append(out, u)
	}
	slices.SortFunc(out, func(a, b UncheckedDTO) int {
		if c := strings.Compare(strings.ToLower(a.HostName), strings.ToLower(b.HostName)); c != 0 {
			return c
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return out
}

// uncheckedNow is unchecked over the stored state, and device's own ports
// added by hand; nothing with checks off (the page says that instead).
func (s *server) uncheckedNow(ctx context.Context, sd ServiceData, st *diff.State, device string) ([]UncheckedDTO, []AddedPortDTO, error) {
	if s.checksOff {
		return nil, nil, nil
	}
	svcs, err := sd.Services(ctx)
	if err != nil {
		return nil, nil, err
	}
	ports, err := sd.ServicePorts(ctx)
	if err != nil {
		return nil, nil, err
	}
	removed, err := sd.RemovedServices(ctx)
	if err != nil {
		return nil, nil, err
	}
	if st == nil {
		if st, err = s.data.LoadState(ctx); err != nil {
			return nil, nil, err
		}
	}
	now := time.Now()
	return unchecked(st, svcs, ports, removed, !s.discoverOff, now), addedPorts(device, ports, svcs, now), nil
}
