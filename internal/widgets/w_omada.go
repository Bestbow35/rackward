// Widget "omada", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/omada/widget.js, proxy.js and component.jsx. Homepage is
// licensed under the GNU GPL v3.0; this is a changed version: rewritten in Go
// for Rackward's server-side engine. Controllers 4 to 6 only: version 3 needs
// a "switchSite" call that changes the session's state, so it isn't ported.

package widgets

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

func init() {
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, _ []string) (Docs, error) {
		info, err := c.GetJSON(ctx, "/api/info", nil)
		if err != nil {
			return nil, err
		}
		cid := toString(get(Docs{"i": info}, "i", "result.omadacId"))
		ver := toString(get(Docs{"i": info}, "i", "result.controllerVer"))
		major, minor := omadaVersion(ver)
		if major < 4 || major > 6 {
			return nil, fmt.Errorf("the Omada controller %s isn't supported (4 to 6 are)", ver)
		}
		prefix := ""
		if major >= 5 {
			prefix = "/" + url.PathEscape(cid)
		}
		login := func() error {
			v, _, err := c.PostJSON(ctx, prefix+"/api/v2/login", map[string]string{"username": conf.In("username"),
				"password": conf.In("password")}, nil)
			if err != nil {
				return err
			}
			if code, _ := num(get(Docs{"v": v}, "v", "errorCode")); code != 0 {
				return errorText("the login was refused: " + toString(get(Docs{"v": v}, "v", "msg")))
			}
			c.Session["token"] = toString(get(Docs{"v": v}, "v", "result.token"))
			return nil
		}
		read := func(p string) (any, error) {
			tok := c.Session["token"]
			q := "?token=" + url.QueryEscape(tok) + "&currentPage=1&currentPageSize=1000"
			if p == omadaUserSites {
				q = "?currentPage=1&currentPageSize=100"
			}
			v, err := c.GetJSON(ctx, prefix+p+q, map[string]string{"Csrf-Token": tok})
			if err != nil {
				return nil, redact(err, tok)
			}
			if code, _ := num(get(Docs{"v": v}, "v", "errorCode")); code != 0 {
				return nil, errStale
			}
			return v, nil
		}
		var docs Docs
		for attempt := 0; attempt < 2; attempt++ {
			if c.Session["token"] == "" {
				if err := login(); err != nil {
					return nil, err
				}
			}
			docs, err = omadaSite(conf, read, major, minor)
			if errors.Is(err, errStale) && attempt == 0 {
				c.Session["token"] = ""
				continue
			}
			break
		}
		return docs, err
	})
	n := func(doc, path string) func(Docs, *Conf) (any, error) { return pathNum(doc, path) }
	ov, al := []string{"overview"}, []string{"alerts"}
	register(&Def{
		Slug: "omada", Name: "TP-Link Omada", Apps: []string{"omada"}, Upstream: up("omada", "widget.js", "proxy.js", "component.jsx"),
		Auth: Auth{Kind: AuthSession},
		Inputs: []Input{required(userInput), required(passInput),
			{Name: "site", Label: "Site", Type: "text", Default: "Default", Required: true}},
		Adapter:    adapter,
		AllowWrite: []string{"POST /api/v2/login", "POST /*/api/v2/login"},
		Fields: []Field{
			{Key: "connectedAp", Label: "APs", Format: FNumber, Default: true, From: ov, Value: n("overview", "result.connectedApNum")},
			{Key: "activeUser", Label: "Clients", Format: FNumber, Default: true, From: ov, Value: n("overview", "result.totalClientNum")},
			{Key: "alerts", Label: "Alerts", Format: FNumber, Default: true, From: al, Value: n("alerts", "result.alertNum")},
			{Key: "connectedGateways", Label: "Gateways", Format: FNumber, Default: true, From: ov, Value: n("overview", "result.connectedGatewayNum")},
			{Key: "connectedSwitches", Label: "Switches", Format: FNumber, From: ov, Value: n("overview", "result.connectedSwitchNum")},
		},
		Guide: Guide{
			Needs: "The Omada controller's address (port 8043), and a user's name and password.",
			Steps: []string{"In the controller open Settings → Admin → Add: a local user with the Viewer role on the site to show.",
				"Set the site's name as the controller shows it (Default unless renamed)."},
			ReadOnly: sessionReadOnly("the Omada controller", "the login") + " A Viewer can't change the network.",
			Failures: []string{"The login was refused: wrong username or password, or the account is a cloud (TP-Link ID) user.",
				"Site not found: the site's name is wrong.", "Controller 3.x isn't supported."},
		},
	})
}

// errStale: the controller dropped the session (read again after a login).
var errStale = errors.New("omada: the session expired")

// omadaUserSites lists the sites since controller 6.4; older ones have them at /api/v2/sites.
const omadaUserSites = "/api/v2/user/sites"

// omadaVersion reads "6.4.0" as 6 and 4.
func omadaVersion(s string) (major, minor int) {
	parts := strings.SplitN(s, ".", 3)
	major, _ = strconv.Atoi(parts[0])
	if len(parts) > 1 {
		minor, _ = strconv.Atoi(parts[1])
	}
	return major, minor
}

// omadaSite finds the site and reads its overview and alert count.
func omadaSite(conf *Conf, read func(string) (any, error), major, minor int) (Docs, error) {
	at := "/api/v2/sites"
	if major == 6 && minor >= 4 {
		at = omadaUserSites
	}
	sites, err := read(at)
	if err != nil {
		return nil, err
	}
	a, _ := get(Docs{"s": sites}, "s", "result.data").([]any)
	want := defaultStr(conf.In("site"), "Default")
	for _, s := range objs(a) {
		if str(s, "name") != want {
			continue
		}
		id := str(s, "id")
		if major == 4 {
			id = str(s, "key")
		}
		base := "/api/v2/sites/" + url.PathEscape(id)
		ov, err := read(base + "/dashboard/overviewDiagram")
		if err != nil {
			return nil, err
		}
		al, err := read(base + "/alerts/num")
		if err != nil {
			return nil, err
		}
		return Docs{"overview": ov, "alerts": al}, nil
	}
	return nil, fmt.Errorf("site %s not found", want)
}
