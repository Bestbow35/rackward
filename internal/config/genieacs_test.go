package config

import (
	"strings"
	"testing"
)

func TestGenieACSValidation(t *testing.T) {
	ok := "collectors:\n  genieacs:\n    - { name: tr069, enabled: true, url: \"http://10.0.0.5:7557\", device_id: \"02-RT1-SN0001\" }\n"
	r := mustParse(t, ok, nil)
	if g := r.Config.Collectors.GenieACS; len(g) != 1 || g[0].DeviceID != "02-RT1-SN0001" {
		t.Fatalf("genieacs = %+v", g)
	}
	// The ID is optional, and so is the login; both parts of it or neither.
	mustParse(t, "collectors:\n  genieacs:\n    - { name: tr069, enabled: true, url: \"http://10.0.0.5:7557\" }\n", nil)
	mustParse(t, "collectors:\n  genieacs:\n    - { name: tr069, enabled: true, url: \"https://10.0.0.5\", username: u, password: \"${P}\" }\n", map[string]string{"P": "pw"})
	for name, yml := range map[string]string{
		"collectors.genieacs[0]: needs both username and password": "collectors:\n  genieacs:\n    - { name: tr069, enabled: true, url: \"http://10.0.0.5:7557\", username: u }\n",
		"collectors.genieacs[0].url":                               "collectors:\n  genieacs:\n    - { name: tr069, enabled: true }\n",
	} {
		if _, err := Parse([]byte(yml), env(nil)); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("want %q, got %v", name, err)
		}
	}
	// A disabled one needs nothing.
	mustParse(t, "collectors:\n  genieacs:\n    - { name: tr069, enabled: false, username: u }\n", nil)
}
