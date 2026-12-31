package config

import (
	"strings"
	"testing"
)

func TestCUPSAddress(t *testing.T) {
	yml := "collectors:\n  cups:\n    - { name: print, enabled: true, url: \"%s\" }\n"
	for in, want := range map[string]string{
		"http://10.0.0.5":       "http://10.0.0.5:631",
		"https://10.0.0.5:8631": "https://10.0.0.5:8631",
		"http://[fd00::5]":      "http://[fd00::5]:631",
	} {
		c := mustParse(t, strings.Replace(yml, "%s", in, 1), nil).Config
		if got := c.Collectors.CUPS[0].URL; got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
	_, err := Parse([]byte(strings.Replace(yml, "%s", "ipp://10.0.0.5", 1)), env(nil))
	if err == nil || !strings.Contains(err.Error(), "collectors.cups[0].url") {
		t.Errorf("ipp address: %v", err)
	}
}

// A login in the address is refused, and no message repeats the password.
func TestCUPSNoLoginInAddress(t *testing.T) {
	for _, in := range []string{"http://rackward:hunter2@10.0.0.5", "rackward:hunter2@10.0.0.5:631", "ipp://rackward:hunter2@10.0.0.5", "http://rackward:hunter2@10.0.0.5:bad"} {
		_, err := Parse([]byte("collectors:\n  cups:\n    - { name: print, enabled: true, url: \""+in+"\" }\n"), env(nil))
		if err == nil || !strings.Contains(err.Error(), "collectors.cups[0].url") || !strings.Contains(err.Error(), "username and password") {
			t.Errorf("%s: %v", in, err)
		}
		if err != nil && strings.Contains(err.Error(), "hunter2") {
			t.Errorf("the password is in the message: %v", err)
		}
	}
}
