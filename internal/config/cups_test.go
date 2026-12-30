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
