package diff

import (
	"slices"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/health"
	"github.com/Bestbow35/rackward/internal/model"
)

// HealthItem is a stored health item (M7) with its tracking state.
type HealthItem struct {
	model.Health // DeviceID = stable device ID
	// Was is how bad it is when the user said that is fine (decision 0190): Status is then ok, Reasons stay. "" = no such word.
	Was    model.HealthStatus `json:"was,omitempty"`
	Since  time.Time          `json:"since"`   // when Status last changed
	ReadAt time.Time          `json:"read_at"` // last fresh read
}

// unseenKeep: how long a VM's disks stay as last read when its guest agent stops answering (decision 0091), and a
// drive in trouble when its SMART values can't be read.
const unseenKeep = 24 * time.Hour

// HealthSubject is the event subject of a health item.
func HealthSubject(deviceID string, h *model.Health) string {
	return "health:" + deviceID + "/" + h.Key()
}

// health merges the cycle's fresh health reads into the stored items:
//   - a device + source with a fresh read gets exactly the items read now
//     (an item missing from the read is dropped, but after unseenKeep only when
//     another source of that kind has the device too and wasn't due);
//   - every other stored item is kept as it was (health is read every
//     schedule.health, and a failed collector reads nothing);
//   - status changes are events: → degraded = health_degraded, ok/unknown →
//     warning = health_warning, degraded/warning → better = health_ok.
//     a guest that can't be seen into for a while (it restarts) keeps what was
//     last read inside it for unseenKeep, so the same warning isn't sent twice;
//     a drive in trouble that can't be judged for a while (it sleeps) stays as it was the same way;
//     A new item that's already warning/degraded raises its event too;
//     unknown never does. Backup items raise none: backup_failed and
//     backup_missing cover them (M18).
func (d *differ) health(next *State) {
	fresh := map[string]bool{}
	for _, k := range d.res.HealthRead {
		cid, src, _ := strings.Cut(k, "|")
		if id, ok := d.mapping[cid]; ok {
			fresh[id+"|"+src] = true
		}
	}
	partly := map[string]bool{}
	for _, k := range d.res.HealthPartly {
		cid, src, _ := strings.Cut(k, "|")
		if id, ok := d.mapping[cid]; ok {
			partly[id+"|"+src] = true
		}
	}
	prev := map[string]*HealthItem{}
	for i := range d.prev.Health {
		p := &d.prev.Health[i]
		prev[p.DeviceID+"|"+p.Key()] = p
	}
	seenInside := map[string]bool{} // device + source whose filesystems were read not long ago
	for _, p := range d.prev.Health {
		if p.Kind == model.HealthFilesystem && p.Status != model.HealthUnknown && d.o.Now.Sub(p.ReadAt) < unseenKeep {
			seenInside[p.DeviceID+"|"+p.Source] = true
		}
	}
	seen := map[string]bool{}
	for _, h := range d.res.Health {
		id, ok := d.mapping[h.DeviceID]
		if !ok || !fresh[id+"|"+h.Source] || d.next[id] == nil {
			continue
		}
		if at := id + "|" + h.Source; h.Kind == model.HealthFilesystem && h.Status == model.HealthUnknown && seenInside[at] {
			delete(fresh, at)
			continue
		}
		h.DeviceID = id
		k := id + "|" + h.Key()
		if p := prev[k]; !seen[k] && d.unjudged(p, &h) {
			seen[k] = true
			next.Health = append(next.Health, *p)
			continue
		}
		if seen[k] || h.Yields && d.better(prev[k], &h) && !fresh[id+"|"+prev[k].Source] {
			continue // another source says it, now or when its health was last due
		}
		seen[k] = true
		n := HealthItem{Health: h, Since: d.o.Now, ReadAt: d.o.Now}
		p := prev[k]
		if n.Kind == model.HealthVPN {
			d.vpnTraffic(p, &n)
		}
		d.fill(p, &n)
		n.accept(d.prev.AcceptedHealth)
		if p != nil && p.Status == n.Status { // as judged here, not as the source said it
			n.Since = p.Since
		}
		d.healthEvent(p, &n)
		next.Health = append(next.Health, n)
	}
	for _, p := range d.prev.Health {
		k, at := p.DeviceID+"|"+p.Key(), p.DeviceID+"|"+p.Source
		if seen[k] || d.next[p.DeviceID] == nil {
			continue
		}
		if fresh[at] && (!partly[at] || d.o.Now.Sub(p.ReadAt) >= unseenKeep) {
			continue
		}
		next.Health = append(next.Health, p)
	}
	next.Health = seenAfterAll(next.Health)
	slices.SortStableFunc(next.Health, func(a, b HealthItem) int {
		if c := strings.Compare(a.DeviceID, b.DeviceID); c != 0 {
			return c
		}
		return strings.Compare(a.Key(), b.Key())
	})
}

// unjudged reports whether a drive that was in trouble not long ago can't be told to be better now: its source has no
// verdict this time, or didn't get the values the warning came from.
func (d *differ) unjudged(p *HealthItem, h *model.Health) bool {
	if p == nil || h.Kind != model.HealthDisk || p.Source != h.Source || d.o.Now.Sub(p.ReadAt) >= unseenKeep {
		return false
	}
	return h.Status == model.HealthUnknown && p.Status.Rank() >= model.HealthWarning.Rank() ||
		h.Partial && p.Status == model.HealthWarning && h.Status.Rank() < p.Status.Rank()
}

// better reports whether the stored item p is another kind of source's own,
// and one of that kind is still set up: then the yielding h, read now, leaves
// it alone. A source that failed says only its name, so any of them counts.
func (d *differ) better(p *HealthItem, h *model.Health) bool {
	if p == nil || p.Yields || p.Source == h.Source {
		return false
	}
	for _, kind := range d.res.Collectors {
		if kind == p.Source {
			return true
		}
	}
	return len(d.o.Failed) > 0
}

// seenAfterAll drops "can't tell how full" (a VM without its guest agent) for
// a machine whose disks another source does read.
func seenAfterAll(items []HealthItem) []HealthItem {
	known := map[string]bool{}
	for i := range items {
		if h := &items[i]; h.Kind == model.HealthFilesystem && h.Status != model.HealthUnknown {
			known[h.DeviceID] = true
		}
	}
	return slices.DeleteFunc(items, func(h HealthItem) bool {
		return h.Kind == model.HealthFilesystem && h.Status == model.HealthUnknown && known[h.DeviceID]
	})
}

func (d *differ) healthEvent(p, n *HealthItem) {
	from := model.HealthUnknown
	if p != nil {
		from = p.Status
	}
	to := n.Status
	if from == to || to == model.HealthUnknown {
		return
	}
	if n.Kind == model.HealthBackup {
		return // backup_failed / backup_missing say it (M18, decision 0033)
	}
	var kind model.EventKind
	var what string
	if k, w, ok := upsEvent(p, n); ok {
		kind, what = k, w
		if len(n.Reasons) > 0 && (k == model.EventUPSOnBattery || k == model.EventUPSLowBattery) {
			what = health.Summary(&n.Health) // "on battery, 38 min left", "low (12%, 2 min left)"
		}
	}
	switch {
	case kind != "":
	case to == model.HealthDegraded:
		kind, what = model.EventHealthDegraded, "degraded: "+health.Summary(&n.Health)
	case to == model.HealthWarning && from.Rank() < model.HealthWarning.Rank():
		kind, what = model.EventHealthWarning, "needs a look: "+health.Summary(&n.Health)
	case p != nil && to.Rank() < from.Rank():
		kind, what = model.EventHealthOK, "no longer "+string(from)
		if to == model.HealthWarning {
			what += " (still: " + health.Summary(&n.Health) + ")"
		}
	default:
		return
	}
	dev := n.DeviceID
	if x := d.next[dev]; x != nil {
		dev = label(&x.Device)
	}
	e := model.Event{Kind: kind, DeviceID: n.DeviceID, Subject: HealthSubject(n.DeviceID, &n.Health),
		Summary: dev + " · " + health.Label(&n.Health) + " " + what,
		After:   map[string]any{"status": to, "reasons": n.Reasons}}
	if p != nil {
		e.Before = map[string]any{"status": from, "reasons": p.Reasons}
	}
	d.emit(e)
}
