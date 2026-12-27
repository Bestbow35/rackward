package tailscale

import (
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
)

func TestParseLocalStatusAndSnapshot(t *testing.T) {
	raw := []byte(`{
		"BackendState": "Running",
		"MagicDNSSuffix": "tail1234.ts.net",
		"CurrentTailnet": {"Name": "homelab.example", "MagicDNSSuffix": "tail1234.ts.net"},
		"User": {"1": {"ID": 1, "LoginName": "alice@example.com"}},
		"Self": {
			"ID": "n1",
			"HostName": "server-a",
			"DNSName": "server-a.tail1234.ts.net.",
			"OS": "linux",
			"UserID": 1,
			"TailscaleIPs": ["100.64.0.10", "fd7a:115c:a1e0::10"],
			"Online": true
		},
		"Peer": {
			"k2": {
				"ID": "n2",
				"HostName": "laptop-1",
				"DNSName": "laptop-1.tail1234.ts.net.",
				"OS": "macOS",
				"UserID": 1,
				"TailscaleIPs": ["100.64.0.20"],
				"Online": true,
				"Active": true,
				"CurAddr": "198.51.100.5:41641"
			},
			"k3": {
				"ID": "n3",
				"HostName": "phone-1",
				"DNSName": "phone-1.tail1234.ts.net.",
				"OS": "iOS",
				"UserID": 1,
				"TailscaleIPs": ["100.64.0.30"],
				"Online": false
			}
		}
	}`)

	tn, peers, err := parseLocalStatus(raw)
	if err != nil {
		t.Fatalf("parseLocalStatus: %v", err)
	}
	if tn != "homelab.example" {
		t.Fatalf("tailnet = %q, want homelab.example", tn)
	}
	if len(peers) != 3 {
		t.Fatalf("peers = %d, want 3", len(peers))
	}
	snap := buildSnapshot("ts", tn, peers, time.Now().UTC())
	if len(snap.Devices) != 4 {
		t.Fatalf("devices = %d, want 4 (1 hub + 3 peers)", len(snap.Devices))
	}
	if len(snap.Neighbors) != 3 {
		t.Fatalf("neighbors = %d, want 3", len(snap.Neighbors))
	}
	if snap.Devices[1].Kind != model.KindServer || snap.Devices[2].Kind != model.KindClient {
		t.Fatalf("kinds = %s, %s; want server, client", snap.Devices[1].Kind, snap.Devices[2].Kind)
	}
	if snap.Interfaces[1].Label != "server-a.tail1234.ts.net" {
		t.Fatalf("dns label = %q", snap.Interfaces[1].Label)
	}
}

func TestParseCloudDevices(t *testing.T) {
	now := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	raw := []byte(`{"devices":[
		{"id":"1","nodeId":"n1","hostname":"srv-1","name":"srv-1.tail1234.ts.net","os":"linux","addresses":["100.64.0.1"],"connectedToControl":true},
		{"id":"2","nodeId":"n2","hostname":"phone","name":"phone.tail1234.ts.net","os":"android","addresses":["100.64.0.2"],"connectedToControl":false,"lastSeen":"2026-12-20T00:00:00Z"}
	]}`)
	peers, err := parseCloudDevices(raw, now)
	if err != nil {
		t.Fatalf("parseCloudDevices: %v", err)
	}
	if len(peers) != 2 || !peers[0].Online || peers[1].Online {
		t.Fatalf("unexpected peers: %+v", peers)
	}
}
