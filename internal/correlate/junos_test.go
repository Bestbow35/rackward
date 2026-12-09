package correlate

import (
	"slices"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// recordedSNMP parses a recorded walk as the snmp collector named name would.
func recordedSNMP(t *testing.T, name, dir string) *sb {
	t.Helper()
	raw, err := collector.ReadRaw("../../testdata/snmp/" + dir)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := collector.ParserFor("snmp")
	s, err := p(name, raw)
	if err != nil {
		t.Fatal(err)
	}
	return &sb{s}
}

// Two recorded Junos EX2200-C switches cabled to each other (a two-link ae0,
// and each me0 to the other's ge-0/0/11). Junos reports LLDP on logical units
// (ge-0/0/11.0) and advertises their ifIndex as the port ID, yet the two stay
// two devices and every cable lands on a physical port on both ends.
func TestJunosSwitchesRecorded(t *testing.T) {
	r := run(t, recordedSNMP(t, "ex1", "ex2200c-12.3-01"), recordedSNMP(t, "ex2", "ex2200c-12.3-02"))

	var switches []string
	for _, d := range r.Devices {
		if d.Kind == model.KindSwitch {
			switches = append(switches, d.Name)
		}
	}
	slices.Sort(switches)
	if !slices.Equal(switches, []string{"dev-02", "dev-03"}) {
		t.Errorf("switches = %q, want the two, unmerged", switches)
	}

	got := linkStr(r)
	slices.Sort(got)
	want := []string{
		"dev-02:ge-0/0/11-dev-03:me0 lldp 100",
		"dev-02:ge-0/1/0-dev-03:ge-0/1/0 lldp 100",
		"dev-02:ge-0/1/1-dev-03:ge-0/1/1 lldp 100",
		"dev-02:me0-dev-03:ge-0/0/11 lldp 100",
	}
	if !slices.Equal(got, want) {
		t.Errorf("links:\n got %q\nwant %q\nnotes %v", got, want, r.Notes)
	}
}
