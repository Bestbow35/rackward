// Widget "holyarrs" (decision 0145): Rackward's own. Homepage v2.9.1 has none.

package widgets

import "fmt"

func init() {
	register(&Def{
		Slug: "holyarrs", Name: "HolyArrs", Own: true, Apps: []string{"holyarrs"}, Upstream: "Rackward",
		Auth:   Auth{Kind: AuthHeader, Name: "X-Api-Key"},
		Inputs: []Input{keyInput("API key", "Settings → API keys. A read-only key is enough.")},
		Endpoints: []Endpoint{
			{Name: "asks", Path: "/api/v1/asks?limit=1"},
			{Name: "decisions", Path: "/api/v1/needs-decision"},
		},
		Fields: []Field{
			{Key: "pending", Label: "Waiting for approval", Format: FNumber, Default: true, From: []string{"asks"}, Path: "counts.pending"},
			{Key: "decisions", Label: "Needs a decision", Format: FNumber, Default: true, From: []string{"decisions"},
				Value: func(d Docs, _ *Conf) (any, error) {
					a, err := list(d, "decisions", "items")
					titles := map[string]bool{} // each title and album once: a pack has an item for each episode
					for _, x := range objs(a) {
						id, _ := num(x["title_id"])
						album, _ := x["album"].(string)
						titles[fmt.Sprint(id, " ", album)] = true
					}
					return float64(len(titles)), err
				}},
			{Key: "requests", Label: "Requests", Format: FNumber, From: []string{"asks"}, Path: "total"},
		},
		Borrow: []Borrow{{From: "media", Kind: "holyarrs", Inputs: map[string]string{"key": "api_key"}}},
		Guide: Guide{
			Needs: "HolyArrs' address and an API key.",
			Steps: []string{"In HolyArrs, sign in with the owner's account, or one that may change settings and manage the library, and open Settings → API keys.",
				"Create a key named Rackward and copy it: it is shown once. A read-only key is enough; the setup guide shows how to make one.",
				"If HolyArrs is on the Media page already, pick Use the media app and type nothing."},
			ReadOnly: "Rackward sends only GET requests with it (httpx refuses anything else before it leaves), whatever the key itself may do.",
			Failures: []string{"HTTP 401: the key is wrong or was removed.",
				"HTTP 403 for Needs a decision: the account the key was made with doesn't manage the library."},
		},
	})
}
