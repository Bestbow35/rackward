package diff

import (
	"fmt"
	"maps"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
)

// A tunnel can stay up with the far end gone (OpenVPN's persist-tun keeps the
// device). It is stalled when, since the last time anything was received, at
// least vpnQuiet has passed and vpnMinSent bytes went in. A quiet tunnel isn't:
// its baseline starts over after vpnForget, so stray packets don't add up.
const (
	vpnQuiet   = 4 * time.Minute // under the 5 min cycle; "Scan now" twice in a row can't trigger it
	vpnForget  = 30 * time.Minute
	vpnMinSent = 50_000
)

// vpnTraffic grades an up VPN tunnel by its counters (decision 0040). The
// baseline (the counters when something last came back) travels in Detail.
// A stalled tunnel stays degraded until bytes arrive or its counters restart.
func (d *differ) vpnTraffic(p, n *HealthItem) {
	rx, ok1 := count(n.Detail["rx_bytes"])
	tx, ok2 := count(n.Detail["tx_bytes"])
	if n.Status != model.HealthOK || !ok1 || !ok2 {
		return
	}
	n.Detail = maps.Clone(n.Detail) // the input is not ours to change
	var brx, btx float64
	var at time.Time
	based := false
	if p != nil {
		var okR, okT bool
		brx, okR = count(p.Detail["rx_base"])
		btx, okT = count(p.Detail["tx_base"])
		s, _ := p.Detail["base_at"].(string)
		t, err := time.Parse(time.RFC3339, s)
		at, based = t, okR && okT && err == nil
	}
	rebase := func() {
		n.Detail["rx_base"], n.Detail["tx_base"], n.Detail["base_at"] = rx, tx, d.o.Now.UTC().Format(time.RFC3339)
	}
	if !based || rx != brx || tx < btx { // something came back, or the counters restarted
		rebase()
		return
	}
	age, sent := d.o.Now.Sub(at), tx-btx
	stalled := p.Detail["stalled"] == true
	switch {
	case stalled || (age >= vpnQuiet && sent >= vpnMinSent):
		n.Status = model.HealthDegraded
		n.Detail["stalled"] = true
		n.Reasons = []string{fmt.Sprintf("up, but nothing has come back for %d min", int(age.Minutes()))}
	case age >= vpnForget:
		rebase()
		return
	}
	n.Detail["rx_base"], n.Detail["tx_base"], n.Detail["base_at"] = brx, btx, at.UTC().Format(time.RFC3339)
}

// count reads a counter from Detail: an integer from a collector, a float64
// after the store.
func count(v any) (float64, bool) {
	switch x := v.(type) {
	case uint64:
		return float64(x), true
	case int64:
		return float64(x), true
	case int:
		return float64(x), true
	case float64:
		return x, true
	}
	return 0, false
}
