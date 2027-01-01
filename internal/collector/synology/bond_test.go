package synology

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/model"
)

// Issue 147: two ports in a bond, two with nothing plugged in. DSM lists the
// bond as its own type and a link-local address on the empty ports.
func TestBond(t *testing.T) {
	const network = `{"success":true,"data":{"hostname":"nas-02","interfaces":[
		{"id":"bond0","type":"bond","mac":"02:00:00:00:22:01","ip":[{"address":"10.0.0.22","netmask":"255.255.255.0"}]},
		{"id":"tun0","type":"vpn","ip":[{"address":"10.8.0.1","netmask":"255.255.255.0"}]},
		{"id":"eth2","type":"lan","mac":"02:00:00:00:22:03","ip":[{"address":"169.254.1.3","netmask":"255.255.0.0"}]},
		{"id":"eth3","type":"lan","mac":"02:00:00:00:22:04","ip":[{"address":"169.254.1.4","netmask":"255.255.0.0"}]}]}}`
	const system = `{"success":true,"data":{"nif":[
		{"id":"eth0","mac":"02:00:00:00:22:01","addr":"10.0.0.22","status":"connected"},
		{"id":"eth1","mac":"%s","addr":"10.0.0.22","status":"connected"},
		{"id":"eth2","mac":"02:00:00:00:22:03","status":"disconnected"},
		{"id":"eth3","mac":"02:00:00:00:22:04","status":"disconnected"}]}}`
	for name, tc := range map[string]struct{ system, bonds, want string }{
		"own MACs":               {fmt.Sprintf(system, "02:00:00:00:22:02"), "", "bond0 bond up|eth0 ethernet up 01|eth1 ethernet up 02|eth2 ethernet down 03|eth3 ethernet down 04"},
		"the bond's MAC":         {fmt.Sprintf(system, "02:00:00:00:22:01"), "", "bond0 bond up|eth0 ethernet up|eth1 ethernet up|eth2 ethernet down 03|eth3 ethernet down 04"},
		"no system view":         {"", "", "bond0 bond up|eth2 ethernet down 03|eth3 ethernet down 04"},
		"members from bond list": {bondOnlySystem, bondList, "bond0 bond up|eth0 ethernet up|eth1 ethernet up|eth2 ethernet down 03|eth3 ethernet down 04"},
	} {
		t.Run(name, func(t *testing.T) {
			raw := load(t)
			raw[FileNetwork] = []byte(network)
			if tc.system != "" {
				raw[FileSystemNetwork] = []byte(tc.system)
			}
			if tc.bonds != "" {
				raw[FileBonds] = []byte(tc.bonds)
			}
			s, err := Parse("nas-02", raw)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, x := range s.Interfaces {
				line := x.Name + " " + string(x.Kind) + map[bool]string{true: " up", false: " down"}[x.OperUp]
				if x.MAC != "" {
					line += " " + x.MAC[len(x.MAC)-2:]
				}
				if (x.Kind == model.IfEthernet) != (x.PortIndex > 0) {
					t.Errorf("%s has port %d", x.Name, x.PortIndex)
				}
				got = append(got, line)
			}
			if strings.Join(got, "|") != tc.want {
				t.Errorf("got  %s\nwant %s", strings.Join(got, "|"), tc.want)
			}
			if len(s.Addresses) != 1 || s.Addresses[0].Interface != "bond0" || s.Addresses[0].IP != "10.0.0.22" {
				t.Errorf("addresses %+v", s.Addresses)
			}
		})
	}
}
