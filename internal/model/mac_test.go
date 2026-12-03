package model

import "testing"

func TestNormalizeMAC(t *testing.T) {
	for in, want := range map[string]string{
		"02:00:00:AA:bb:01": "02:00:00:aa:bb:01",
		"02-00-00-AA-BB-01": "02:00:00:aa:bb:01",
		"0200.00aa.bb01":    "02:00:00:aa:bb:01",
		"020000aabb01":      "02:00:00:aa:bb:01",
		"2:0:0:aa:bb:1":     "02:00:00:aa:bb:01", // BSD / macOS arp drops leading zeros
		"2-0-0-AA-BB-1":     "02:00:00:aa:bb:01",
		"2:0:0:aa:bb":       "",
		"2:0:0:aa:bb:1:3":   "",
		"2:0:0:aa:bbb:1":    "",
		"2:0:0:aa::1":       "",
		"2:0-0:aa:bb:1":     "",
		"2:0:0:aa:bb:g":     "",
		"Port 1":            "",
		"02:00:00:aa:bb":    "",
		"02:00:00:aa:bb:zz": "",
		"":                  "",
	} {
		if got := MustMAC(in); got != want {
			t.Errorf("MustMAC(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestUsableMAC(t *testing.T) {
	for mac, want := range map[string]bool{
		"02:00:00:00:00:01": true,
		"00:00:00:00:00:00": false,
		"ff:ff:ff:ff:ff:ff": false,
		"01:80:c2:00:00:0e": false, // LLDP multicast
		"00:00:5e:00:01:01": false, // VRRP
		"00:0b:ca:fe:00:00": false, // Junos internal bme0, the same on every EX switch
		"bad":               false,
	} {
		if got := UsableMAC(mac); got != want {
			t.Errorf("UsableMAC(%q) = %v", mac, got)
		}
	}
}
