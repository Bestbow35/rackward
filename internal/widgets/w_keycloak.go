// Widget "keycloak" (decision 0155): Rackward's own. Homepage v2.9.1 has none.

package widgets

import (
	"context"
	"errors"
	"net/http"
	"net/url"

	"github.com/Bestbow35/rackward/internal/collector/httpx"
)

func init() {
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, need []string) (Docs, error) {
		const login = "/realms/{realm}/protocol/openid-connect/token"
		paths := map[string]string{}
		for _, n := range need {
			paths[n] = map[string]string{"users": "/admin/realms/{realm}/users/count", "sessions": "/admin/realms/{realm}/client-session-stats"}[n]
		}
		docs, err := bearerSession(ctx, c, func() (string, error) {
			form := url.Values{"grant_type": {"client_credentials"}, "client_id": {conf.In("client_id")}, "client_secret": {conf.In("key")}}
			b, _, err := c.Do(ctx, http.MethodPost, login, []byte(form.Encode()), map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, true)
			if err != nil {
				return "", loginRefused(err)
			}
			v, err := decode(b, "the login")
			tok, _ := get(Docs{"v": v}, "v", "access_token").(string)
			return tok, err
		}, paths)
		var se *httpx.StatusError
		if errors.As(err, &se) && se.Code == http.StatusUnauthorized { // the login worked, its token isn't taken
			return nil, errorText("Keycloak took the login but not the question: add the client scope kc-admin-api to the client, as Default")
		}
		return docs, err
	})
	sessions := func(key string) func(Docs, *Conf) (any, error) {
		return func(d Docs, _ *Conf) (any, error) {
			a, err := listOrNone(d, "sessions", "")
			n := 0.0
			for _, m := range objs(a) {
				x, _ := num(m[key]) // the numbers are sent as text
				n += x
			}
			return n, err
		}
	}
	s := []string{"sessions"}
	register(&Def{
		Slug: "keycloak", Name: "Keycloak", Own: true, Apps: []string{"keycloak"}, Upstream: "Rackward",
		Auth: Auth{Kind: AuthSession},
		Inputs: []Input{required(Input{Name: "realm", Label: "Realm", Type: "text", Help: "The realm to count, like home."}),
			required(Input{Name: "client_id", Label: "Client ID", Type: "text"}), keyInput("Client secret", "Clients → the client → Credentials.")},
		Adapter:    adapter,
		AllowWrite: []string{"POST /realms/*/protocol/openid-connect/token"},
		Fields: []Field{
			{Key: "users", Label: "Users", Format: FNumber, Default: true, From: []string{"users"}, Value: func(d Docs, _ *Conf) (any, error) {
				n, _ := num(d["users"]) // the answer is the number itself
				return n, nil
			}},
			{Key: "sessions", Label: "Sessions", Format: FNumber, Default: true, From: s, Value: sessions("active")},
			{Key: "offline", Label: "Offline sessions", Format: FNumber, From: s, Value: sessions("offline")},
			{Key: "clients", Label: "Apps in use", Format: FNumber, From: s, Value: countOf("sessions", "", nil)},
		},
		Guide: Guide{
			Needs: "Keycloak's address, the realm, and a client in that realm that may only look.",
			Steps: []string{"In the realm open Clients → Create client (rackward). Turn Client authentication on, and leave only Service accounts roles ticked.",
				"Open its Service accounts roles tab → Assign role → Filter by clients, and add view-users, view-realm and view-clients of realm-management.",
				"Newer versions (26.8 for one) also want the client's Client scopes tab → Add client scope → kc-admin-api, as Default. Older ones don't have that scope.",
				"Copy the secret from the Credentials tab."},
			ReadOnly: "The view roles can't change anything. " + sessionReadOnly("Keycloak", "its login"),
			Failures: []string{"The login was refused: wrong client ID or secret, or Service accounts roles is off.",
				"HTTP 403: one of the three view roles is missing.", "HTTP 404: the realm's name is wrong, or an old Keycloak needs /auth at the end of the address, which isn't read."},
		},
	})
}
