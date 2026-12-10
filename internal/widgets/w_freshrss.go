// Widget "freshrss", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/freshrss/widget.js, proxy.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine; the session is kept between reads.

package widgets

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/Bestbow35/rackward/internal/collector/httpx"
)

const freshAPI = "/api/greader.php/"

func init() {
	login := func(ctx context.Context, c *Client, conf *Conf) error {
		form := url.Values{"Email": {conf.In("username")}, "Passwd": {conf.In("password")}}
		b, _, err := c.Do(ctx, http.MethodPost, freshAPI+"accounts/ClientLogin", []byte(form.Encode()),
			map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, true)
		if err != nil {
			var se *httpx.StatusError
			if errors.As(err, &se) && (se.Code == http.StatusUnauthorized || se.Code == http.StatusForbidden) {
				return errorText("the login was refused: check the user name and API password")
			}
			return err
		}
		for _, line := range strings.Split(string(b), "\n") {
			if tok, ok := strings.CutPrefix(strings.TrimSpace(line), "Auth="); ok && tok != "" {
				c.Session["token"] = tok
				return nil
			}
		}
		return errorText("the login gave no token: is the API on (Settings → Authentication)?")
	}
	paths := map[string]string{"subs": freshAPI + "reader/api/0/subscription/list?output=json",
		"unread": freshAPI + "reader/api/0/unread-count?output=json"}
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, need []string) (Docs, error) {
		read := func() (Docs, error) {
			docs := Docs{}
			for _, n := range need {
				v, err := c.GetJSON(ctx, paths[n], map[string]string{"Authorization": "GoogleLogin auth=" + c.Session["token"]})
				if err != nil {
					return nil, err
				}
				docs[n] = v
			}
			return docs, nil
		}
		if c.Session["token"] == "" {
			if err := login(ctx, c, conf); err != nil {
				return nil, err
			}
		}
		docs, err := read()
		var se *httpx.StatusError
		if errors.As(err, &se) && se.Code == http.StatusUnauthorized {
			if err := login(ctx, c, conf); err != nil {
				return nil, err
			}
			docs, err = read()
		}
		return docs, redact(err, c.Session["token"])
	})
	register(&Def{
		Slug: "freshrss", Name: "FreshRSS", Apps: []string{"freshrss"}, Upstream: up("freshrss", "widget.js, proxy.js, component.jsx"),
		Auth:       Auth{Kind: AuthSession},
		Inputs:     []Input{required(userInput), required(Input{Name: "password", Label: "API password", Type: "password", Secret: true, Help: "Profile → API management."})},
		Adapter:    adapter,
		AllowWrite: []string{"POST " + freshAPI + "accounts/ClientLogin"},
		Fields: []Field{
			{Key: "unread", Label: "Unread", Format: FNumber, Default: true, From: []string{"unread"}, Value: numOr0("unread", "max")},
			{Key: "subscriptions", Label: "Feeds", Format: FNumber, Default: true, From: []string{"subs"}, Value: lenOf("subs", "subscriptions")},
		},
		Guide: Guide{
			Needs: "FreshRSS's address, with its API on, and a user name and API password.",
			Steps: []string{"As an admin open Settings → Authentication and tick Allow API access.",
				"In Profile → API management set an API password for the user (not the login password)."},
			ReadOnly: sessionReadOnly("FreshRSS", "the Google Reader API's ClientLogin"),
			Failures: []string{"The login was refused: wrong user name or API password.",
				"The login gave no token: the API is off."},
		},
	})
}
