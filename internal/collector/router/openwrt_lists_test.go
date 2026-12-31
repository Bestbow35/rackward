package router

import "testing"

// Any uci option can be written as a list (seen on iStoreOS, issue 88). None of
// them may cost the port forwards or the address pools.
func TestOpenWrtOptionsAsLists(t *testing.T) {
	raw := load(t, "openwrt/synthetic-24.10")
	raw[OwFirewall] = []byte(`{"values": {
 "a": {".type": "zone", ".index": 1, "name": ["lan"], "network": ["lan", "iot"]},
 "b": {".type": "redirect", ".index": 2, "name": "radarr", "src": ["wan"], "proto": ["tcp"], "src_dport": ["7878"], "dest_ip": ["10.0.50.12"], "dest_port": "7878", "target": "DNAT"},
 "c": {".type": "redirect", ".index": 3, "name": "games", "src": "wan", "src_dport": "27015", "dest_ip": "10.0.50.30", "src_ip": ["10.0.0.0/24", "10.0.1.0/24"]}
}}`)
	raw[OwDHCP] = []byte(`{"values": {
 "a": {".type": "dhcp", ".index": 1, "interface": ["lan", "iot"], "start": ["100"], "limit": "50"}
}}`)
	snap, err := ParseOpenWrt("gw", raw)
	if err != nil {
		t.Fatal(err)
	}
	in := snap.Routers[0]
	if len(in.Forwards) != 2 {
		t.Fatalf("forwards %+v, want 2", in.Forwards)
	}
	if f := in.Forwards[1]; f.Name != "radarr" || f.IntIP != "10.0.50.12" || f.ExtPort != "7878" || f.Interface != "wan" {
		t.Errorf("forward %+v", f)
	}
	if f := in.Forwards[0]; f.IntIP != "10.0.50.30" || f.FromNet != "10.0.0.0/24 10.0.1.0/24" {
		t.Errorf("forward %+v", f)
	}
	pools := map[string]string{}
	for _, n := range in.Networks {
		pools[n.Name] = n.DHCPStart
	}
	if pools["lan"] == "" || pools["iot"] == "" {
		t.Errorf("pools %v, want one on lan and iot", pools)
	}
}
