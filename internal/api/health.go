package api

import (
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/health"
	"github.com/Bestbow35/rackward/internal/model"
)

// HealthDTO is one disk / pool / storage / backup (M7).
type HealthDTO struct {
	DeviceID    string             `json:"device_id"`
	DeviceName  string             `json:"device_name"`
	Kind        model.HealthKind   `json:"kind"`
	Name        string             `json:"name"`
	Status      model.HealthStatus `json:"status"`
	Summary     string             `json:"summary"`
	Reasons     []string           `json:"reasons"`
	UsedPct     *float64           `json:"used_pct,omitempty"`
	LifeLeftPct *float64           `json:"life_left_pct,omitempty"`
	TempC       *float64           `json:"temp_c,omitempty"`
	LastScrub   *time.Time         `json:"last_scrub,omitempty"`
	LastSuccess *time.Time         `json:"last_success,omitempty"`
	NotAfter    *time.Time         `json:"not_after,omitempty"` // cert (M11)
	// When it will be full at the rate it has been growing (decision 0133): the date, "full in about 3 weeks", and what
	// that rests on. Absent when it isn't growing or not known yet.
	FullAt  *time.Time     `json:"full_at,omitempty"`
	FullIn  string         `json:"full_in,omitempty"`
	FullWhy string         `json:"full_why,omitempty"`
	Detail  map[string]any `json:"detail,omitempty"`
	Source  string         `json:"source"`
	Since   time.Time      `json:"since"`
	ReadAt  time.Time      `json:"read_at"`
	// Accepted: the user said that it is fine as it is (decision 0190). Was is then how bad it is; status says ok. Lapsed:
	// something else is wrong with it now, or it got worse, and it counts again. Neither: it is well at the moment.
	Accepted *AcceptedDTO       `json:"accepted,omitempty"`
	Was      model.HealthStatus `json:"was,omitempty"`
}

// HealthBadge sums a device's health items for the map: the worst status
// and how many items are in each.
type HealthBadge struct {
	Status   model.HealthStatus `json:"status"`
	OK       int                `json:"ok"`
	Warning  int                `json:"warning"`
	Degraded int                `json:"degraded"`
	Unknown  int                `json:"unknown"`
}

func healthDTO(ix *index, h *diff.HealthItem) HealthDTO {
	name := h.DeviceID
	if d := ix.devices[h.DeviceID]; d != nil {
		name = displayName(d)
	}
	out := HealthDTO{DeviceID: h.DeviceID, DeviceName: name, Kind: h.Kind, Name: h.Name, Status: h.Status,
		Summary: health.Summary(&h.Health), Reasons: nonNil(h.Reasons), UsedPct: h.UsedPct, LifeLeftPct: h.LifeLeftPct,
		TempC: h.TempC, LastScrub: h.LastScrub, Detail: h.Detail, Source: h.Source, Since: h.Since, ReadAt: h.ReadAt}
	if h.LastSuccess != nil && !h.LastSuccess.IsZero() {
		out.LastSuccess = h.LastSuccess
	}
	out.NotAfter = h.NotAfter
	out.Was = h.Was
	if a, ok := ix.st.AcceptedHealth[diff.HealthSubject(h.DeviceID, &h.Health)]; ok {
		out.Accepted = &AcceptedDTO{Note: a.Note, By: a.By, At: a.At,
			Lapsed: h.Was == "" && (h.Status == model.HealthWarning || h.Status == model.HealthDegraded)}
	}
	if now := time.Now(); h.Full != nil && forecastHolds(h, now) {
		out.FullAt, out.FullIn, out.FullWhy = &h.Full.FullAt, health.FullIn(h.Full.FullAt.Sub(now)), health.FullWhy(h.Full)
	}
	return out
}

// forecastHolds: a date that has passed says nothing any more once its source stopped being read.
func forecastHolds(h *diff.HealthItem, now time.Time) bool {
	return h.Full.FullAt.After(now) || now.Sub(h.ReadAt) < 24*time.Hour
}

// healthBadges sums each device's items.
func healthBadges(st *diff.State) map[string]*HealthBadge {
	out := map[string]*HealthBadge{}
	for i := range st.Health {
		h := &st.Health[i]
		b := out[h.DeviceID]
		if b == nil {
			b = &HealthBadge{Status: model.HealthUnknown}
			out[h.DeviceID] = b
		}
		switch h.Status {
		case model.HealthOK:
			b.OK++
		case model.HealthWarning:
			b.Warning++
		case model.HealthDegraded:
			b.Degraded++
		default:
			b.Unknown++
		}
		b.Status = b.Status.Worse(h.Status)
	}
	return out
}

var healthKindOrder = map[model.HealthKind]int{model.HealthPool: 0, model.HealthDisk: 1, model.HealthStorage: 2, model.HealthFilesystem: 2, model.HealthBackup: 3,
	model.HealthGateway: -2, model.HealthVPN: -1} // a WAN gateway (M13), then VPNs: what's behind depends on them

// sortHealth: worst first, then pools, disks, storage, backups, by name.
func sortHealth(list []HealthDTO) {
	slices.SortStableFunc(list, func(a, b HealthDTO) int {
		if a.Status.Rank() != b.Status.Rank() {
			return b.Status.Rank() - a.Status.Rank()
		}
		if a.DeviceName != b.DeviceName {
			return strings.Compare(a.DeviceName, b.DeviceName)
		}
		if a.Kind != b.Kind {
			return healthKindOrder[a.Kind] - healthKindOrder[b.Kind]
		}
		if a.Kind == model.HealthDisk {
			return strings.Compare(natural(a.Name), natural(b.Name))
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
}

// natural pads disk names so sda, sdb … sdz, sdaa sort as people expect.
func natural(s string) string { return strings.Repeat(" ", max(0, 8-len(s))) + s }

// HealthList is GET /api/health.
type HealthList struct {
	Items  []HealthDTO `json:"items"`
	Counts HealthBadge `json:"counts"`
}

// health: GET /api/health?status=degraded,warning&device=&kind=
func (s *server) health(w http.ResponseWriter, r *http.Request) {
	ix, _, cancel, ok := s.load(w, r)
	if !ok {
		return
	}
	defer cancel()
	q := r.URL.Query()
	statuses, kinds := splitList(q.Get("status")), splitList(q.Get("kind"))
	dev := q.Get("device")
	out := HealthList{Items: []HealthDTO{}, Counts: HealthBadge{Status: model.HealthUnknown}}
	for i := range ix.st.Health {
		h := &ix.st.Health[i]
		if dev != "" && h.DeviceID != dev {
			continue
		}
		if len(kinds) > 0 && !slices.Contains(kinds, string(h.Kind)) {
			continue
		}
		switch h.Status {
		case model.HealthOK:
			out.Counts.OK++
		case model.HealthWarning:
			out.Counts.Warning++
		case model.HealthDegraded:
			out.Counts.Degraded++
		default:
			out.Counts.Unknown++
		}
		out.Counts.Status = out.Counts.Status.Worse(h.Status)
		if len(statuses) > 0 && !slices.Contains(statuses, string(h.Status)) {
			continue
		}
		out.Items = append(out.Items, healthDTO(ix, h))
	}
	sortHealth(out.Items)
	writeJSON(w, http.StatusOK, out)
}
