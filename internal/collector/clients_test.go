package collector

import "testing"

func TestHostName(t *testing.T) {
	for in, want := range map[string]string{
		"phone-01": "phone-01", " phone-01\n": "phone-01", "Küche": "Küche", "书房": "书房",
		"": "", "*": "", "?": "", "-": "", "unknown": "",
		// A device that sends bytes of its memory after its name, as read over SSH and
		// as JSON decoding leaves them. The 8 among them isn't part of the name.
		"humidifier-01\xb0\xc4\x02\x108\xa8\x02\x10":       "humidifier-01",
		"humidifier-01\ufffd\ufffd\x02\x108\ufffd\x02\x10": "humidifier-01",
		"phone-01\x00": "phone-01", "phone-01\x00\x00old-name": "phone-01",
		"\x00\x01": "", "\xff\xfe": "", "-\x00": "",
		// A letter in another encoding isn't left out silently.
		"k\xfcche": "k\ufffdche",
	} {
		if got := HostName(in); got != want {
			t.Errorf("HostName(%q) = %q, want %q", in, got, want)
		}
	}
}
