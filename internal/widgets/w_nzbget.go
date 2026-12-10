// Widget "nzbget", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/nzbget/widget.js and component.jsx, and
// src/utils/proxy/handlers/jsonrpc.js. Homepage is licensed under the GNU GPL
// v3.0; this is a changed version: rewritten in Go for Rackward's server-side
// engine, with the queue (listgroups) as a list.

package widgets

func init() {
	from := []string{"status"}
	mb := func(path string) func(Docs, *Conf) (any, error) {
		return func(d Docs, _ *Conf) (any, error) {
			f, err := getNum(d, "status", "result."+path)
			return f * 1024 * 1024, err
		}
	}
	register(&Def{
		Slug: "nzbget", Name: "NZBGet", Apps: []string{"nzbget"},
		Upstream: up("nzbget") + "; src/utils/proxy/handlers/jsonrpc.js",
		Auth:     Auth{Kind: AuthBasic},
		Inputs:   []Input{userInput, passInput},
		Endpoints: []Endpoint{
			{Name: "status", Path: "/jsonrpc", Method: "POST", Body: `{"method":"status","params":[],"id":1}`},
			{Name: "listgroups", Path: "/jsonrpc", Method: "POST", Body: `{"method":"listgroups","params":[],"id":2}`},
		},
		AllowRPC: []string{"POST /jsonrpc status", "POST /jsonrpc listgroups"},
		Fields: []Field{
			{Key: "rate", Label: "Rate", Format: FBitRate, Default: true, From: from, Value: byteRate("status", "result.DownloadRate")},
			{Key: "remaining", Label: "Remaining", Format: FBytes, Default: true, From: from, Value: mb("RemainingSizeMB")},
			{Key: "downloaded", Label: "Downloaded", Format: FBytes, Default: true, From: from, Value: mb("DownloadedSizeMB")},
			{Key: "queue", Label: "Queue", Format: FList, From: []string{"listgroups"},
				Value: func(d Docs, _ *Conf) (any, error) {
					a, err := list(d, "listgroups", "result")
					if err != nil {
						return nil, err
					}
					items := []Item{}
					for _, m := range objs(a) {
						size, _ := num(m["FileSizeMB"])
						left, _ := num(m["RemainingSizeMB"])
						p := 100 - pct(left, size)
						items = append(items, Item{Title: str(m, "NZBName"), Sub: lower(str(m, "Status")), Progress: &p})
					}
					return items, nil
				}},
		},
		Guide: Guide{
			Needs: "NZBGet's address, and the restricted user's name and password.",
			Steps: []string{"In NZBGet open Settings → Security and set *RestrictedUsername* and *RestrictedPassword*.",
				"The restricted user can read the status and queue but not change settings. Type it here."},
			ReadOnly: "Rackward sends two JSON-RPC calls only: status and listgroups. Any other method is refused before it leaves.",
			Failures: []string{"HTTP 401: the username or password is wrong.",
				"Not a JSON answer: the address isn't NZBGet's (port 6789)."},
		},
	})
}
