package config

import "testing"

// TestCheckCustomMediaApp: a custom app needs only a name (decision 0134), and
// what only it has is refused on the others.
func TestCheckCustomMediaApp(t *testing.T) {
	for name, c := range map[string]struct {
		app  MediaApp
		want string // the field with a problem, "" for none
	}{
		"name only":          {MediaApp{Name: "Discord bot", Kind: MediaCustom}, ""},
		"all it can have":    {MediaApp{Name: "Discord bot", Kind: MediaCustom, URL: "http://10.0.0.9:8080", RunsOn: "bot-01", SendsTo: "seerr", Icon: "discord"}, ""},
		"an unknown icon":    {MediaApp{Name: "Discord bot", Kind: MediaCustom, Icon: "no-such-icon"}, "icon"},
		"an icon for Seerr":  {MediaApp{Name: "seerr", Kind: MediaSeerr, URL: "http://10.0.0.8", APIKey: "x", Icon: "discord"}, "icon"},
		"not a web address":  {MediaApp{Name: "Discord bot", Kind: MediaCustom, URL: "ftp://10.0.0.9"}, "url"},
		"a login in the URL": {MediaApp{Name: "Discord bot", Kind: MediaCustom, URL: "http://a:b@10.0.0.9"}, "url"},
		"a key":              {MediaApp{Name: "Discord bot", Kind: MediaCustom, APIKey: "x"}, "api_key"},
		"sends to itself":    {MediaApp{Name: "Discord bot", Kind: MediaCustom, SendsTo: "discord bot"}, "sends_to"},
		"Seerr without URL":  {MediaApp{Name: "seerr", Kind: MediaSeerr, APIKey: "x"}, "url"},
		"Seerr on a machine": {MediaApp{Name: "seerr", Kind: MediaSeerr, URL: "http://10.0.0.8", APIKey: "x", RunsOn: "bot-01"}, "runs_on"},
		"Seerr sending on":   {MediaApp{Name: "seerr", Kind: MediaSeerr, URL: "http://10.0.0.8", APIKey: "x", SendsTo: "tofa"}, "sends_to"},
	} {
		probs, _ := CheckMediaApp(c.app)
		switch {
		case c.want == "" && len(probs) > 0:
			t.Errorf("%s: refused: %v", name, probs)
		case c.want != "" && (len(probs) != 1 || probs[0].Field != c.want):
			t.Errorf("%s: problems %v, want one on %s", name, probs, c.want)
		}
	}
}
