// Widget "lldap" (decision 0155): Rackward's own. Homepage v2.9.1 has none.

package widgets

import (
	"context"
	"errors"
	"net/http"

	"github.com/Bestbow35/rackward/internal/collector/httpx"
)

func init() {
	const query = `{ users { id } groups { id } }`
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, _ []string) (Docs, error) {
		read := func() (Docs, error) {
			if c.Session["token"] == "" {
				tok, err := loginToken(ctx, c, "/auth/simple/login", map[string]string{"username": conf.In("username"), "password": conf.In("password")}, "token")
				if err != nil {
					return nil, err
				}
				c.Session["token"] = tok
			}
			v, _, err := c.PostJSON(ctx, "/api/graphql", map[string]string{"query": query}, map[string]string{"Authorization": "Bearer " + c.Session["token"]})
			if err != nil {
				return nil, err
			}
			docs := Docs{"q": v}
			if msg, _ := get(docs, "q", "errors.0.message").(string); msg != "" {
				return nil, errorText("LLDAP: " + msg)
			}
			return docs, nil
		}
		docs, err := read()
		var se *httpx.StatusError
		if errors.As(err, &se) && se.Code == http.StatusUnauthorized { // the token ran out
			c.Session["token"] = ""
			docs, err = read()
		}
		return docs, err
	})
	from := []string{"q"}
	register(&Def{
		Slug: "lldap", Name: "LLDAP", Own: true, Apps: []string{"lldap"}, Upstream: "Rackward",
		Auth:       Auth{Kind: AuthSession},
		Inputs:     []Input{required(userInput), required(passInput)},
		Adapter:    adapter,
		AllowWrite: []string{"POST /auth/simple/login"},
		AllowRPC:   []string{"POST /api/graphql query"},
		Fields: []Field{
			{Key: "users", Label: "Users", Format: FNumber, Default: true, From: from, Value: countOf("q", "data.users", nil)},
			{Key: "groups", Label: "Groups", Format: FNumber, Default: true, From: from, Value: countOf("q", "data.groups", nil)},
		},
		Guide: Guide{
			Needs: "The address of LLDAP's web page (port 17170, not the LDAP port) and a user.",
			Steps: []string{"In LLDAP create a user (rackward) and add it to the group lldap_strict_readonly."},
			ReadOnly: "Users in lldap_strict_readonly can't change anything. Rackward signs in and sends one query for the IDs of users and groups; " +
				"httpx refuses a GraphQL mutation before it leaves.",
			Failures: []string{"The login was refused: wrong user name or password.", "Users is 1: the user isn't in lldap_strict_readonly and sees only itself."},
		},
	})
}
