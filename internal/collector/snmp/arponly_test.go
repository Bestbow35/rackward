package snmp

import (
	"context"
	"testing"

	"github.com/Bestbow35/rackward/internal/config"
)

func TestARPOnly(t *testing.T) {
	addr := (&agent{walks: map[string]Walk{"public": fixtureWalk(t, "edgeos-3.0.1", WalkFile)}}).start(t)
	seen, err := ARP(context.Background(), config.SNMP{Target: addr, Community: "public"})
	if err != nil || len(seen) != 7 { // the provider's router too: the caller leaves it out
		t.Errorf("%d hosts, %v", len(seen), err)
	}
	if _, err := ARP(context.Background(), config.SNMP{Target: addr, Community: "wrong"}); err == nil {
		t.Error("a wrong community gave no error")
	}
}
