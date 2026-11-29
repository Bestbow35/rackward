package diff

import (
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
)

// A tunnel that stays up but gets nothing back: degraded after the next read,
// until bytes arrive. Quiet and stray traffic don't raise it.
func TestVPNTraffic(t *testing.T) {
	d := &differ{}
	at := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	var prev *HealthItem
	read := func(after time.Duration, rx, tx uint64) *HealthItem {
		at = at.Add(after)
		d.o.Now = at
		in := map[string]any{"rx_bytes": rx, "tx_bytes": tx}
		n := &HealthItem{Health: model.Health{Kind: model.HealthVPN, Name: "tun0", Status: model.HealthOK, Detail: in}}
		d.vpnTraffic(prev, n)
		if len(in) != 2 {
			t.Fatal("the input was changed")
		}
		// As the store gives it back: numbers are float64.
		for k, v := range n.Detail {
			if x, ok := count(v); ok {
				n.Detail[k] = x
			}
		}
		prev = n
		return n
	}
	want := func(n *HealthItem, s model.HealthStatus) {
		t.Helper()
		if n.Status != s {
			t.Errorf("at %s: %s %v, want %s", at.Format("15:04:05"), n.Status, n.Reasons, s)
		}
	}
	m := time.Minute
	want(read(0, 1000, 1000), model.HealthOK)
	want(read(5*m, 9000, 2_000_000), model.HealthOK)         // replies arrive
	want(read(time.Second, 9000, 2_900_000), model.HealthOK) // a second read at once says nothing
	n := read(5*m, 9000, 3_000_000)
	want(n, model.HealthDegraded)
	if !strings.Contains(strings.Join(n.Reasons, ""), "nothing has come back for 5 min") {
		t.Errorf("reasons %v", n.Reasons)
	}
	want(read(5*m, 9000, 3_000_100), model.HealthDegraded) // still, though little is sent now
	want(read(5*m, 9500, 3_100_000), model.HealthOK)       // recovered
	// Quiet, with stray packets: never adds up to a stall.
	for i := range 40 {
		want(read(5*m, 9500, 3_100_000+uint64(i)*4000), model.HealthOK)
	}
	// Restarted tunnel: counters start over.
	want(read(5*m, 0, 0), model.HealthOK)
	want(read(5*m, 0, 100), model.HealthOK)
}
