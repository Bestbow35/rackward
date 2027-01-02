package catalog

import (
	"reflect"
	"testing"
)

// Since December 2026 the library lists the cages of some switches as
// transceiver bays. They are still ports.
func TestParseTypeTransceiverBays(t *testing.T) {
	got, err := ParseType([]byte(`
manufacturer: Example
model: SW-2
slug: example-sw-2
interfaces:
  - {name: "1", type: 1000base-t}
  - {name: "2", type: 10gbase-x-sfpp}
  - {name: Management, type: 1000base-t, mgmt_only: true}
module-bays:
  - {name: PSU1, position: "1", module_bay_types: [PSU-800W]}
  - {name: Transceiver bay 2, position: "2", module_bay_types: [SFP, SFP+]}
  - {name: Transceiver bay 3, position: "3", module_bay_types: [SFP, SFP+, SFP28]}
  - {name: Transceiver bay 4, position: "4", module_bay_types: [QSFP28, QSFP+]}
  - {name: Transceiver bay, module_bay_types: [SFP]}
`))
	if err != nil {
		t.Fatal(err)
	}
	want := []Port{{Name: "1", Type: "1000base-t"}, {Name: "2", Type: "10gbase-x-sfpp"},
		{Name: "Management", Type: "1000base-t", MgmtOnly: true}, {Name: "3", Type: "25gbase-x-sfp28"}, {Name: "4", Type: "100gbase-x-qsfp28"}}
	if !reflect.DeepEqual(got.Interfaces, want) {
		t.Errorf("ports %+v", got.Interfaces)
	}
}
