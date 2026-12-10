// Widget "nextdns", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/nextdns/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine (one block per status).

package widgets

func init() {
	from := []string{"status"}
	status := func(name string) func(Docs, *Conf) (any, error) {
		return func(d Docs, _ *Conf) (any, error) {
			a, err := list(d, "status", "data")
			if err != nil {
				return nil, err
			}
			for _, m := range objs(a) {
				if str(m, "status") == name {
					f, _ := num(m["queries"])
					return f, nil
				}
			}
			return 0.0, nil
		}
	}
	register(&Def{
		Slug: "nextdns", Name: "NextDNS", Upstream: up("nextdns"),
		Internet: true, Calls: []string{"api.nextdns.io"}, NoURL: true,
		Auth: Auth{Kind: AuthHeader, Name: "X-Api-Key"},
		Inputs: []Input{keyInput("API key", "my.nextdns.io → Account → API."),
			required(Input{Name: "profile", Label: "Profile ID", Type: "text", Help: "The ID in the profile's address (my.nextdns.io/<id>/setup)."})},
		Endpoints: []Endpoint{{Name: "status", Path: "https://api.nextdns.io/profiles/{profile}/analytics/status"}},
		Fields: []Field{
			{Key: "default", Label: "Resolved", Format: FNumber, Default: true, From: from, Value: status("default")},
			{Key: "blocked", Label: "Blocked", Format: FNumber, Default: true, From: from, Value: status("blocked")},
			{Key: "allowed", Label: "Allowed", Format: FNumber, Default: true, From: from, Value: status("allowed")},
			{Key: "relayed", Label: "Relayed", Format: FNumber, From: from, Value: status("relayed")},
		},
		Guide: Guide{
			Needs: "Widgets that call internet services switched on (Settings → Home), a NextDNS API key and the profile ID.",
			Steps: []string{"On my.nextdns.io open Account, scroll to API and copy the key.",
				"The profile ID is the short code in the profile's address."},
			ReadOnly: "NextDNS API keys can change a profile, so Rackward only ever sends GET …/analytics/status with it, to api.nextdns.io and nowhere else.",
			Failures: []string{"HTTP 403: wrong key.", "HTTP 404: wrong profile ID.",
				"\"Widgets that call internet services are off\": turn them on in Settings → Home."},
		},
	})
}
