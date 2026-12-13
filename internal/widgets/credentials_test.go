package widgets

import (
	"slices"
	"testing"
)

// Every widget says whether it needs credentials, and names them when it does.
func TestCredentials(t *testing.T) {
	for slug, want := range map[string]struct {
		need string
		what []string
	}{
		"homeassistant": {CredsRequired, []string{"Long-lived access token"}},
		"sonarr":        {CredsRequired, []string{"API key"}},
		"booklore":      {CredsRequired, []string{"Username", "Password"}},
		"whatsupdocker": {CredsOptional, []string{"Username", "Password"}},
		"spoolman":      {CredsNone, nil},
		"mastodon":      {CredsNone, nil},
	} {
		d, ok := Get(slug)
		if !ok {
			t.Fatalf("no widget %s", slug)
		}
		need, what := d.Credentials()
		if need != want.need || !slices.Equal(what, want.what) {
			t.Errorf("%s: %s %q, want %s %q", slug, need, what, want.need, want.what)
		}
	}
	for _, d := range All() {
		if need, what := d.Credentials(); need == CredsRequired && len(what) == 0 {
			t.Errorf("%s: needs credentials but names none", d.Slug)
		}
	}
}
