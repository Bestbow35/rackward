// Widget "opencloud" (decision 0155): Rackward's own. Homepage v2.9.1 has none.

package widgets

func init() {
	from := []string{"drives"}
	// The user's own files and the project spaces they are in; not what others share.
	mine := func(m map[string]any) bool { t := str(m, "driveType"); return t == "personal" || t == "project" }
	sum := func(d Docs, key string) (float64, error) {
		a, err := listOrNone(d, "drives", "value")
		n := 0.0
		for _, m := range objs(a) {
			if mine(m) {
				x, _ := num(get(Docs{"d": m}, "d", "quota."+key))
				n += x
			}
		}
		return n, err
	}
	register(&Def{
		Slug: "opencloud", Name: "OpenCloud", Own: true, Apps: []string{"opencloud"}, Upstream: "Rackward",
		Auth: Auth{Kind: AuthBasic},
		Inputs: []Input{required(userInput),
			required(Input{Name: "password", Label: "App token", Type: "password", Secret: true, Help: "Your account → App Tokens. Not your password."})},
		Endpoints: []Endpoint{{Name: "drives", Path: "/graph/v1.0/me/drives"}},
		Fields: []Field{
			{Key: "used", Label: "Used", Format: FBytes, Default: true, From: from, Value: func(d Docs, _ *Conf) (any, error) { return sum(d, "used") }},
			{Key: "total", Label: "Quota", Format: FBytes, Default: true, From: from, Optional: true, Value: func(d Docs, _ *Conf) (any, error) {
				a, err := listOrNone(d, "drives", "value")
				if err != nil {
					return nil, err
				}
				for _, m := range objs(a) {
					if x, _ := num(get(Docs{"d": m}, "d", "quota.total")); mine(m) && x == 0 {
						return nil, errAbsent // one without a limit: the others' limits aren't the whole
					}
				}
				return sum(d, "total")
			}},
			{Key: "spaces", Label: "Spaces", Format: FNumber, Default: true, From: from,
				Value: countOf("drives", "value", func(m map[string]any) bool { return str(m, "driveType") == "project" })},
		},
		Guide: simpleGuide("OpenCloud", "OpenCloud's address, your user name and an app token.",
			[]string{"In OpenCloud open your account → App Tokens and create one with an end date. It is shown once.",
				"An app token can do what you can: Rackward only ever sends GET with it."},
			"It worked and stopped: app tokens have an end date.", "It counts your own files and the spaces you are in, not the whole server."),
	})
}
