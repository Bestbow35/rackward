package proxmox

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
)

func points(from time.Time, every time.Duration, n int, used func(i int) any) []byte {
	var data []map[string]any
	for i := range n {
		p := map[string]any{"time": from.Add(time.Duration(i) * every).Unix()}
		if u := used(i); u != nil {
			p["used"], p["total"] = u, 1000.0
		}
		data = append(data, p)
	}
	b, _ := json.Marshal(map[string]any{"data": data})
	return b
}

// TestStorageHistory: Proxmox 9 gives a point every 30 minutes, 8 one every 12
// hours, both without numbers for the time a storage wasn't there.
func TestStorageHistory(t *testing.T) {
	from := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	half, err := shortenHistory(points(from, 30*time.Minute, 3*48, func(i int) any {
		if i >= 48 && i < 96 || i == 143 { // the second day, and the very last point
			return nil
		}
		return float64(i)
	}))
	if err != nil {
		t.Fatal(err)
	}
	twelve := points(from, 12*time.Hour, 4, func(i int) any { return 100.5 * float64(i) })
	snap := collector.NewSnapshot("pve", Kind)
	raw := collector.Raw{HistoryFile("n", "a"): half, HistoryFile("n", "b"): twelve}
	if err := parseHistory(snap, "node:n", "n", raw, map[string]wireStorage{"a": {}, "b": {}, "c": {}}); err != nil {
		t.Fatal(err)
	}
	type row struct {
		name, day string
		used      int64
	}
	var got []row
	for _, d := range snap.StorageDays {
		if d.DeviceKey != "node:n" || d.Total != 1000 {
			t.Errorf("%+v", d)
		}
		got = append(got, row{d.Name, d.Day.Format(time.DateOnly), d.Used})
	}
	want := []row{{"a", "2026-11-01", 47}, {"a", "2026-11-03", 142}, {"b", "2026-11-01", 100}, {"b", "2026-11-02", 301}}
	if len(got) != len(want) {
		t.Fatalf("%+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%d: %+v, want %+v", i, got[i], want[i])
		}
	}
}

// TestHistoryOnceADay: asked for every storage that has a size, once a day; a
// refused one is left out.
func TestHistoryOnceADay(t *testing.T) {
	var asked atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		if r.Method != http.MethodGet || r.URL.Query().Get("timeframe") != "month" || r.URL.Query().Get("cf") != "AVERAGE" ||
			!strings.HasPrefix(r.URL.Path, "/api2/json/nodes/pve-01/storage/") {
			t.Errorf("%s %s", r.Method, r.URL)
		}
		if strings.Contains(r.URL.Path, "/refused/") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"time":1793491200,"used":10,"total":100}]}`))
	}))
	defer srv.Close()
	c, err := New(config.Proxmox{Common: config.Common{Name: "pve", URL: srv.URL}, TokenID: "a@pve!b", TokenSecret: "s"}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	read := func(at time.Time) collector.Raw {
		raw := collector.Raw{StorageFile("pve-01"): []byte(`{"data":[{"storage":"local","enabled":1,"total":100,"used":10},
			{"storage":"refused","enabled":1,"total":100},{"storage":"off","enabled":0,"total":100},{"storage":"unmounted","enabled":1}]}`)}
		c.fetchHistory(context.Background(), raw, []string{"pve-01", "pve-02"}, at)
		return raw
	}
	now := time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)
	if raw := read(now); raw[HistoryFile("pve-01", "local")] == nil || raw[HistoryFile("pve-01", "refused")] != nil || asked.Load() != 2 {
		t.Errorf("%d asked, %v", asked.Load(), raw)
	}
	if read(now.Add(23 * time.Hour)); asked.Load() != 2 {
		t.Errorf("asked again within a day: %d", asked.Load())
	}
	if read(now.Add(25 * time.Hour)); asked.Load() != 4 {
		t.Errorf("not asked the next day: %d", asked.Load())
	}
}
