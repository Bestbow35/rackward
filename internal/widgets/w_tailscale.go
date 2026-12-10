// Widget "tailscale", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/tailscale/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

import "strings"

func init() {
	from := []string{"device"}
	yesNo := func(key string) func(Docs, *Conf) (any, error) {
		return func(d Docs, _ *Conf) (any, error) {
			if truthy(get(d, "device", key)) {
				return "Yes", nil
			}
			return "No", nil
		}
	}
	text := func(key string) Field {
		return Field{Key: strings.ToLower(key), Label: capitalise(key), Format: FText, From: from, Path: key}
	}
	register(&Def{
		Slug: "tailscale", Name: "Tailscale", Upstream: up("tailscale"),
		Internet: true, Calls: []string{"api.tailscale.com"}, NoURL: true,
		Auth: Auth{Kind: AuthBearer},
		Inputs: []Input{keyInput("API access token", "Admin console → Settings → Keys → Generate access token."),
			required(Input{Name: "deviceid", Label: "Device ID", Type: "text", Help: "Machines → the device → its ID (nodeId)."})},
		Endpoints: []Endpoint{{Name: "device", Path: "https://api.tailscale.com/api/v2/device/{deviceid}"}},
		Fields: []Field{
			{Key: "address", Label: "Address", Format: FText, Default: true, From: from, Path: "addresses.0"},
			{Key: "last_seen", Label: "Last seen", Format: FDate, Default: true, From: from, Path: "lastSeen"},
			{Key: "expires", Label: "Key expires", Format: FDate, Default: true, From: from, Value: func(d Docs, _ *Conf) (any, error) {
				if truthy(get(d, "device", "keyExpiryDisabled")) {
					return "Never", nil
				}
				return get(d, "device", "expires"), nil
			}},
			text("user"), text("hostname"), text("name"), text("os"),
			{Key: "client_version", Label: "Version", Format: FText, From: from, Path: "clientVersion"},
			{Key: "created", Label: "Created", Format: FDate, From: from, Path: "created"},
			{Key: "authorized", Label: "Authorized", Format: FText, From: from, Value: yesNo("authorized")},
			{Key: "is_external", Label: "External", Format: FText, From: from, Value: yesNo("isExternal")},
			{Key: "update_available", Label: "Update", Format: FText, From: from, Value: yesNo("updateAvailable")},
			{Key: "tags", Label: "Tags", Format: FText, From: from, Value: func(d Docs, _ *Conf) (any, error) {
				a, _ := get(d, "device", "tags").([]any)
				var out []string
				for _, t := range a {
					out = append(out, toString(t))
				}
				if len(out) == 0 {
					return "-", nil
				}
				return strings.Join(out, ", "), nil
			}},
		},
		Guide: Guide{
			Needs: "Widgets that call internet services switched on (Settings → Home), a Tailscale API access token and the device's ID.",
			Steps: []string{"Admin console → Settings → Keys → Generate access token (it lasts up to 90 days); or an OAuth client with only devices:core:read.",
				"Machines → pick the device → copy its ID."},
			ReadOnly: "Rackward only sends GET /api/v2/device/<id> to api.tailscale.com. An OAuth client with devices:core:read can't change anything.",
			Failures: []string{"HTTP 401: the token expired (access tokens last at most 90 days).", "HTTP 404: wrong device ID.",
				"\"Widgets that call internet services are off\": turn them on in Settings → Home."},
		},
	})
}
