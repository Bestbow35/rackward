package store

import (
	"context"
	"errors"
	"maps"
	"strings"
	"testing"
	"time"
)

func TestSubnetNames(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	for _, bad := range [][2]string{{"", "x"}, {"10.0.20.0", "x"}, {"10.0.20.5/24", "x"}, {"10.0.20.0/33", "x"}, {"lan", "x"},
		{"10.0.20.0/24", "a\nb"}, {"10.0.20.0/24", "\xff"}, {"10.0.20.0/24", strings.Repeat("ü", MaxSubnetName+1)}} {
		if err := s.NameSubnet(ctx, bad[0], bad[1], "", now); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	for _, c := range []struct {
		cidr, name string
		want       map[string]string
	}{
		{"10.0.20.0/24", " Clients ", map[string]string{"10.0.20.0/24": "Clients"}},
		{"10.0.20.0/24", strings.Repeat("ü", MaxSubnetName), map[string]string{"10.0.20.0/24": strings.Repeat("ü", MaxSubnetName)}},
		{"FD00:0:0:20::/64", "Clients v6", map[string]string{"10.0.20.0/24": strings.Repeat("ü", MaxSubnetName), "fd00:0:0:20::/64": "Clients v6"}},
		{"10.0.20.0/24", " ", map[string]string{"fd00:0:0:20::/64": "Clients v6"}},
		{"10.0.20.0/24", "", map[string]string{"fd00:0:0:20::/64": "Clients v6"}}, // it has none
	} {
		if err := s.NameSubnet(ctx, c.cidr, c.name, "admin", now); err != nil {
			t.Fatalf("%s %q: %v", c.cidr, c.name, err)
		}
		if got, err := s.SubnetNames(ctx); err != nil || !maps.Equal(got, c.want) {
			t.Errorf("after %s %q: %v, %v", c.cidr, c.name, got, err)
		}
	}
}
