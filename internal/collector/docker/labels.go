package docker

import (
	"encoding/json"
	"strings"
)

// HomeLabels are a container's Homepage labels (homepage.group, homepage.name,
// homepage.widget.type…; decision 0065, M36), and the few that say which
// compose project it belongs to (installLabels, decision 0183; Split parts
// them). Decoding keeps only those, and drops every label that names a credential (KeepHomeLabel), so a key never
// leaves the Docker host's answer: the key is asked for in the UI instead.
type HomeLabels map[string]string

// Limits on what is kept.
const (
	maxHomeLabels     = 64
	maxHomeLabelKey   = 200
	maxHomeLabelValue = 1000
)

// credentialWords: a label whose name has a part containing one of these is
// dropped (homepage.widget.key, homepage.widget.password, …).
var credentialWords = []string{"key", "password", "passwd", "pass", "token", "secret", "username", "user", "auth",
	"cookie", "session", "credential", "bearer", "jwt", "salt", "cert"}

// KeepHomeLabel says whether a label is a Homepage label Rackward may keep:
// it starts with "homepage.", and no part of its name names a credential.
func KeepHomeLabel(name string) bool {
	if !strings.HasPrefix(name, "homepage.") || len(name) > maxHomeLabelKey {
		return false
	}
	for _, part := range strings.FieldsFunc(strings.ToLower(name), func(r rune) bool {
		return r == '.' || r == '[' || r == ']' || r == '_' || r == '-'
	}) {
		for _, w := range credentialWords {
			if strings.Contains(part, w) {
				return false
			}
		}
	}
	return true
}

// UnmarshalJSON keeps only the labels KeepHomeLabel allows.
func (h *HomeLabels) UnmarshalJSON(b []byte) error {
	var all map[string]string
	if err := json.Unmarshal(b, &all); err != nil {
		*h = nil
		return nil //nolint:nilerr // labels that aren't strings are simply not kept
	}
	out := HomeLabels{}
	for _, k := range installLabels {
		if v := all[k]; v != "" && len(v) <= maxHomeLabelValue {
			out[k] = v
		}
	}
	for k, v := range all {
		if len(out) >= maxHomeLabels+len(installLabels) {
			break
		}
		if KeepHomeLabel(k) && len(v) <= maxHomeLabelValue {
			out[k] = v
		}
	}
	if len(out) == 0 {
		out = nil
	}
	*h = out
	return nil
}
