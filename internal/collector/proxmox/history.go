package proxmox

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"path"
	"slices"
	"sync"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/safe"
)

// Proxmox keeps a month of every storage's fill level (the graph on its
// Summary page). It is read once a day, so that a forecast is there on the
// first day instead of after a week of our own readings (decision 0133).
const (
	historyEvery = 24 * time.Hour
	historyMax   = 40 // storages asked per read
)

// HistoryFile is one storage's fill level over the last month on a node.
func HistoryFile(node, storage string) string {
	return path.Join("nodes", node, "rrd", storage+".json")
}

// fetchHistory adds the storages' history to raw, once a day. One that isn't
// answered is left out: its forecast then waits for our own readings.
func (c *Collector) fetchHistory(ctx context.Context, raw collector.Raw, nodes []string, now time.Time) {
	if !c.historyAt.IsZero() && now.Sub(c.historyAt) < historyEvery {
		return
	}
	type job struct{ node, storage string }
	var jobs []job
	for _, node := range nodes {
		var st Storage
		if json.Unmarshal(raw[StorageFile(node)], &st) != nil {
			continue // its health wasn't read
		}
		for _, s := range st.Data {
			if s.Enabled != 0 && s.Total > 0 && len(jobs) < historyMax {
				jobs = append(jobs, job{node, s.Storage})
			}
		}
	}
	if len(jobs) == 0 {
		return
	}
	var mu sync.Mutex
	var wg safe.Group
	sem := make(chan struct{}, 4)
	for _, j := range jobs {
		wg.Go(func() {
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-sem }()
			b, err := c.getSlow(ctx, "/nodes/"+url.PathEscape(j.node)+"/storage/"+url.PathEscape(j.storage)+"/rrddata?timeframe=month&cf=AVERAGE")
			if err == nil {
				b, err = shortenHistory(b)
			}
			if err != nil {
				c.log.Debug("proxmox: storage history not read", "collector", c.name, "node", j.node, "storage", j.storage, "err", err)
				return
			}
			mu.Lock()
			raw[HistoryFile(j.node, j.storage)] = b
			mu.Unlock()
		})
	}
	wg.Wait()
	if ctx.Err() == nil {
		c.historyAt = now // whatever answered: the rest is asked again tomorrow
	}
}

// shortenHistory keeps the last point of each day: Proxmox 9 gives one every 30 minutes.
func shortenHistory(b []byte) ([]byte, error) {
	var h History
	if err := json.Unmarshal(b, &h); err != nil {
		return nil, err
	}
	h.Data = lastOfDay(h.Data)
	return json.Marshal(h)
}

// lastOfDay is the last point of each day (UTC) that has both numbers, in
// order. Proxmox leaves them out for the time a storage wasn't reachable.
func lastOfDay(points []wireHistory) []wireHistory {
	last := map[int64]wireHistory{}
	for _, p := range points {
		if p.Used == nil || p.Total == nil || *p.Total <= 0 || *p.Used < 0 || *p.Used > *p.Total {
			continue
		}
		day := p.Time / 86400
		if q, ok := last[day]; !ok || p.Time >= q.Time {
			last[day] = p
		}
	}
	out := make([]wireHistory, 0, len(last))
	for _, day := range slices.Sorted(maps.Keys(last)) {
		out = append(out, last[day])
	}
	return out
}

// parseHistory adds a node's storages' earlier days to the snapshot.
func parseHistory(snap *collector.Snapshot, key, node string, raw collector.Raw, stores map[string]wireStorage) error {
	for _, name := range slices.Sorted(maps.Keys(stores)) {
		b, ok := raw[HistoryFile(node, name)]
		if !ok {
			continue
		}
		var h History
		if err := json.Unmarshal(b, &h); err != nil {
			return fmt.Errorf("proxmox %s: %w", HistoryFile(node, name), err)
		}
		for _, p := range lastOfDay(h.Data) {
			snap.StorageDays = append(snap.StorageDays, model.StorageDay{DeviceKey: key, Kind: model.HealthStorage, Name: name,
				Day: time.Unix(p.Time, 0).UTC().Truncate(24 * time.Hour), UsedPct: *p.Used / *p.Total * 100,
				Used: int64(*p.Used), Total: int64(*p.Total)})
		}
	}
	return nil
}
