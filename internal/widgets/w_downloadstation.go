// Widget "downloadstation", ported from gethomepage/homepage v2.9.1
// (HOMEPAGE_REF): src/widgets/downloadstation/widget.js and component.jsx, and
// the Synology sign-in of src/utils/proxy/handlers/synology.js. Homepage is
// licensed under the GNU GPL v3.0; this is a changed version: rewritten in Go
// for Rackward's server-side engine (the login is a POST, so the password
// isn't in a URL), with the downloading list added.

package widgets

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
)

// synoCGI is what a DSM API path may look like (it comes from DSM's answer).
var synoCGI = regexp.MustCompile(`^[A-Za-z0-9_./-]+\.cgi$`)

func init() {
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, _ []string) (Docs, error) {
		info, err := c.GetJSON(ctx, "/webapi/query.cgi?api=SYNO.API.Info&version=1&method=query&query=SYNO.DownloadStation.Task", nil)
		if err != nil {
			return nil, err
		}
		cgi, ver := "", 1.0
		if m, ok := get(Docs{"v": info}, "v", "data").(map[string]any); ok {
			if t, ok := m["SYNO.DownloadStation.Task"].(map[string]any); ok {
				cgi = str(t, "path")
				if v, ok := num(t["maxVersion"]); ok && v >= 1 {
					ver = v
				}
			}
		}
		if cgi == "" {
			return nil, errorText("Download Station isn't installed or running on this DSM")
		}
		if !synoCGI.MatchString(cgi) || len(cgi) > 80 {
			return nil, errorText("DSM named an unexpected path for Download Station")
		}
		sid, err := synoLoginAs(ctx, c, conf, "DownloadStation")
		if err != nil {
			return nil, err
		}
		defer func() {
			_, _, _ = c.Do(context.WithoutCancel(ctx), http.MethodGet, "/webapi/auth.cgi?api=SYNO.API.Auth&version=6&method=logout&session=DownloadStation&_sid="+url.QueryEscape(sid), nil, nil, true)
		}()
		v, err := c.GetJSON(ctx, "/webapi/"+cgi+"?api=SYNO.DownloadStation.Task&version="+strconv.Itoa(int(ver))+
			"&method=list&additional=transfer&_sid="+url.QueryEscape(sid), nil)
		if err != nil {
			return nil, err
		}
		if ok, _ := get(Docs{"v": v}, "v", "success").(bool); !ok {
			code, _ := num(get(Docs{"v": v}, "v", "error.code"))
			return nil, errorText("Download Station refused the list (error " + itoa(int(code)) + ")")
		}
		return Docs{"tasks": v}, nil
	})
	torrents := func(d Docs) ([]torrent, error) {
		a, err := list(d, "tasks", "data.tasks")
		if err != nil {
			return nil, err
		}
		var out []torrent
		for _, m := range objs(a) {
			tr := Docs{"t": m}
			size, _ := num(m["size"])
			got, _ := num(get(tr, "t", "additional.transfer.size_downloaded"))
			dl, _ := num(get(tr, "t", "additional.transfer.speed_download"))
			ul, _ := num(get(tr, "t", "additional.transfer.speed_upload"))
			done := got == size
			out = append(out, torrent{name: str(m, "title"), state: str(m, "status"), progress: pct(got, size),
				down: dl, up: ul, done: done, leeching: !done && str(m, "status") == "downloading"})
		}
		return out, nil
	}
	register(&Def{
		Slug: "downloadstation", Name: "Synology Download Station", Apps: []string{"synology"},
		Upstream:   up("downloadstation", "widget.js", "component.jsx") + "; src/utils/proxy/handlers/synology.js",
		Auth:       Auth{Kind: AuthSession},
		Inputs:     []Input{required(userInput), required(passInput)},
		Adapter:    adapter,
		AllowWrite: []string{"POST /webapi/auth.cgi"},
		Fields:     torrentFields([]string{"tasks"}, torrents, false),
		Borrow:     []Borrow{{From: "source", Kind: "synology", Inputs: map[string]string{"username": "username", "password": "password"}}},
		Guide: Guide{
			Needs: "DSM's address and a DSM user that may use Download Station. If the Synology source is set up, pick *Use the source* and type nothing.",
			Steps: []string{"Control Panel → User & Group: make a user for Rackward (or use the source's).",
				"Control Panel → Application Privileges → Download Station: allow that user."},
			ReadOnly: sessionReadOnly("DSM", "the login") + " Download Station is only asked for its task list.",
			Failures: []string{"DSM refused the login (error 400–403): the password is wrong, the account is disabled, or it needs a 2-step code (use an account without it).",
				"Download Station refused the list (error 105): the user isn't allowed to use Download Station."},
		},
	})
}
