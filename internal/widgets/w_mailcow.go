// Widget "mailcow", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/mailcow/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

func init() {
	from := []string{"domains"}
	sum := func(key string) func(Docs, *Conf) (any, error) {
		return func(d Docs, _ *Conf) (any, error) {
			a, err := list(d, "domains", "")
			if err != nil {
				return nil, err
			}
			if len(a) == 0 {
				return nil, errorText("no domains found")
			}
			return sumOf(a, key), nil
		}
	}
	register(&Def{
		Slug: "mailcow", Name: "mailcow", Apps: []string{"mailcow"}, Upstream: up("mailcow"),
		Auth:      Auth{Kind: AuthHeader, Name: "X-API-Key"},
		Inputs:    []Input{keyInput("Read-only API key", "System → Configuration → Access → API: the read-only key.")},
		Endpoints: []Endpoint{{Name: "domains", Path: "/api/v1/get/domain/all"}},
		Fields: []Field{
			{Key: "domains", Label: "Domains", Format: FNumber, Default: true, From: from, Value: lenOf("domains", "")},
			{Key: "mailboxes", Label: "Mailboxes", Format: FNumber, Default: true, From: from, Value: sum("mboxes_in_domain")},
			{Key: "mails", Label: "Mails", Format: FNumber, Default: true, From: from, Value: sum("msgs_total")},
			{Key: "storage", Label: "Storage", Format: FBytes, Default: true, From: from, Value: sum("bytes_total")},
		},
		Guide: Guide{
			Needs: "mailcow's address and its read-only API key.",
			Steps: []string{"In mailcow open System → Configuration → Access → API, expand Read-Only Access, tick Activate API and allow Rackward's address.",
				"Copy the read-only key (not the read-write one)."},
			ReadOnly: "mailcow's read-only key can't change anything; Rackward sends only GET requests.",
			Failures: []string{"HTTP 401 or 403: the key is wrong, or Rackward's address isn't in the allowed list.",
				"\"No domains found\": the key works but mailcow has no domains yet."},
		},
	})
}
