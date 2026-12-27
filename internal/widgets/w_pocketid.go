// Widget "pocketid" (decision 0155): Rackward's own. Homepage v2.9.1 has none.

package widgets

import (
	"context"
	"errors"
	"net/http"

	"github.com/Bestbow35/rackward/internal/collector/httpx"
)

// pocketIDPaths: the lists moved under /api/admin; older versions have them at the second path.
var pocketIDPaths = map[string][2]string{
	"users":  {"/api/admin/users", "/api/users"},
	"groups": {"/api/admin/user-groups", "/api/user-groups"},
}

func init() {
	adapter := AdapterFunc(func(ctx context.Context, c *Client, _ *Conf, need []string) (Docs, error) {
		docs := Docs{}
		for _, n := range need {
			v, err := c.GetJSON(ctx, pocketIDPaths[n][0], nil)
			var se *httpx.StatusError
			if errors.As(err, &se) && se.Code == http.StatusNotFound {
				v, err = c.GetJSON(ctx, pocketIDPaths[n][1], nil)
			}
			if err != nil {
				return nil, err
			}
			docs[n] = v
		}
		return docs, nil
	})
	register(&Def{
		Slug: "pocketid", Name: "Pocket ID", Own: true, Apps: []string{"pocket-id"}, Upstream: "Rackward",
		Auth:    Auth{Kind: AuthHeader, Name: "X-API-KEY"},
		Inputs:  []Input{keyInput("API key", "Settings → API Keys, read only.")},
		Adapter: adapter,
		Fields: []Field{
			{Key: "users", Label: "Users", Format: FNumber, Default: true, From: []string{"users"}, Path: "pagination.totalItems"},
			{Key: "groups", Label: "Groups", Format: FNumber, Default: true, From: []string{"groups"}, Path: "pagination.totalItems"},
		},
		Guide: simpleGuide("Pocket ID", "Pocket ID's address and an API key made by an admin.",
			[]string{"In Pocket ID open Settings → API Keys and add one.",
				"If it asks what the key may do, choose Read only. An older version has no such choice: its key can do what the admin can."},
			"It worked and stopped: every key in Pocket ID has an end date."),
	})
}
