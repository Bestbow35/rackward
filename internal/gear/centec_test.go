package gear

import (
	"context"
	"testing"

	files "github.com/Bestbow35/rackward/gear"
	"github.com/Bestbow35/rackward/internal/collector"
	_ "github.com/Bestbow35/rackward/internal/collector/snmp"
	"github.com/Bestbow35/rackward/internal/faceplate"
)

// The recorded V530-24T8X is found in the library by what it reports, and every port is in the
// socket with its number. The places come from no photo, so the drawing says it is approximate.
func TestCentecPorts(t *testing.T) {
	l, err := Load(files.FS)
	if err != nil {
		t.Fatal(err)
	}
	r, err := faceplate.New(faceplate.Options{Gear: l})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := collector.ReadRaw("../../testdata/snmp/centec-v530-24t8x-6.0.1")
	if err != nil {
		t.Fatal(err)
	}
	p, _ := collector.ParserFor("snmp")
	s, err := p("t", raw)
	if err != nil {
		t.Fatal(err)
	}
	d := s.Devices[0]
	fp := r.Resolve(context.Background(), faceplate.Device{ID: "d1", Vendor: d.Vendor, Model: d.Model, OS: d.OS}, s.Interfaces, false)
	if fp.Source != faceplate.SourceGear || fp.Gear != "centec-v530-24t8x" || !fp.Approximate || len(fp.Extra) != 0 {
		t.Fatalf("source %q gear %q approximate %v extra %v", fp.Source, fp.Gear, fp.Approximate, fp.Extra)
	}
	kinds, seen := map[string]int{}, map[string]bool{}
	for _, b := range fp.Groups {
		for _, x := range b.Ports {
			if x.Interface == "" { // the console and the management port: SNMP reports neither
				if x.Number > 0 && x.Label != "Mgmt" && x.Kind != faceplate.Console {
					t.Errorf("nothing in %+v", x)
				}
				continue
			}
			if seen[x.Interface] || x.Interface != "eth-0-"+x.Label {
				t.Errorf("%s in socket %q", x.Interface, x.Label)
			}
			seen[x.Interface] = true
			kinds[x.Kind]++
			if x.Row != (x.Number+1)%2 {
				t.Errorf("%s in row %d: odd numbers are on top", x.Interface, x.Row)
			}
		}
	}
	if kinds["rj45"] != 24 || kinds["sfp+"] != 8 || len(seen) != 32 {
		t.Errorf("placed: %v", kinds)
	}
}
