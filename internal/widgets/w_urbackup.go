// Widget "urbackup", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/urbackup/widget.js, proxy.js and component.jsx, and the calls
// it makes through the urbackup-server-api package (salt, login, status,
// usage). Homepage is licensed under the GNU GPL v3.0; this is a changed
// version: rewritten in Go for Rackward's server-side engine; the session is
// kept between reads.

package widgets

import (
	"context"
	"crypto/md5" //nolint:gosec // UrBackup's own login hash, not ours to choose
	"crypto/pbkdf2"
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"strconv"
	"time"
)

// maxUrBackupRounds: UrBackup itself uses 10,000.
const maxUrBackupRounds = 1_000_000

// urbackupHash is UrBackup's web login answer: md5(rnd + pbkdf2?(md5(salt + password))).
func urbackupHash(salt, rnd, password string, rounds int) (string, error) {
	sum := md5.Sum([]byte(salt + password)) //nolint:gosec // see above
	pw := hex.EncodeToString(sum[:])
	if rounds > 0 {
		k, err := pbkdf2.Key(sha256.New, string(sum[:]), []byte(salt), rounds, 32)
		if err != nil {
			return "", err
		}
		pw = hex.EncodeToString(k)
	}
	out := md5.Sum([]byte(rnd + pw)) //nolint:gosec // see above
	return hex.EncodeToString(out[:]), nil
}

func init() {
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, need []string) (Docs, error) {
		call := func(action string, form url.Values) (map[string]any, error) {
			if s := c.Session["ses"]; s != "" {
				form.Set("ses", s)
			}
			b, _, err := c.Do(ctx, "POST", "/x?a="+action, []byte(form.Encode()),
				map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, true)
			if err != nil {
				return nil, redact(err, c.Session["ses"])
			}
			v, err := decode(b, "/x")
			if err != nil {
				return nil, err
			}
			m, _ := v.(map[string]any)
			return m, nil
		}
		login := func() error {
			c.Session["ses"] = ""
			if conf.In("username") == "" {
				m, err := call("login", url.Values{})
				if err != nil {
					return err
				}
				if m["success"] != true {
					return errorText("UrBackup refused an anonymous login: set a username and password")
				}
				c.Session["ses"] = toString(m["session"])
				return nil
			}
			s, err := call("salt", url.Values{"username": {conf.In("username")}})
			if err != nil {
				return err
			}
			if ses, ok := s["ses"].(string); ok {
				c.Session["ses"] = ses
			}
			if _, ok := s["salt"]; !ok {
				return errorText("UrBackup doesn't know that user")
			}
			rounds, _ := num(s["pbkdf2_rounds"])
			if rounds > maxUrBackupRounds { // it is the server's number, and it's our CPU (decision 0131)
				return errorText("UrBackup asked for an impossible login calculation: is that address really UrBackup?")
			}
			h, err := urbackupHash(toString(s["salt"]), toString(s["rnd"]), conf.In("password"), int(rounds))
			if err != nil {
				return err
			}
			m, err := call("login", url.Values{"username": {conf.In("username")}, "password": {h}})
			if err != nil {
				return err
			}
			if m["success"] != true {
				return errorText("the login was refused: check the username and password")
			}
			if ses, ok := m["session"].(string); ok && ses != "" {
				c.Session["ses"] = ses
			}
			return nil
		}
		docs := Docs{}
		for _, n := range need {
			for attempt := 0; ; attempt++ {
				if c.Session["ses"] == "" {
					if err := login(); err != nil {
						return nil, err
					}
				}
				m, err := call(n, url.Values{})
				if err != nil {
					return nil, err
				}
				if _, bad := m["error"]; bad && attempt == 0 {
					c.Session["ses"] = "" // the session expired
					continue
				}
				docs[n] = m[n]
				break
			}
		}
		return docs, nil
	})
	from := []string{"status"}
	tally := func(which string) func(Docs, *Conf) (any, error) {
		return func(d Docs, c *Conf) (any, error) {
			a, err := list(d, "status", "")
			if err != nil {
				return nil, errorText("UrBackup sent no clients")
			}
			days, err := strconv.ParseFloat(defaultStr(c.In("maxDays"), "3"), 64)
			if err != nil || days <= 0 {
				days = 3
			}
			cutoff := float64(nowFunc().Add(-time.Duration(days * 24 * float64(time.Hour))).Unix())
			var n float64
			for _, cl := range objs(a) {
				if toString(cl["delete_pending"]) == "1" {
					continue
				}
				noImage := truthy(cl["image_not_supported"]) || truthy(cl["image_disabled"])
				file, _ := num(cl["lastbackup"])
				img, _ := num(cl["lastbackup_image"])
				st := "norecent"
				if file > cutoff && (noImage || img > cutoff) {
					st = "errored"
					if truthy(cl["file_ok"]) && (truthy(cl["image_ok"]) || noImage) {
						st = "ok"
					}
				}
				if st == which {
					n++
				}
			}
			return n, nil
		}
	}
	register(&Def{
		Slug: "urbackup", Name: "UrBackup", Apps: []string{"urbackup"},
		Upstream: up("urbackup", "widget.js", "proxy.js", "component.jsx") + "; urbackup-server-api",
		Auth:     Auth{Kind: AuthSession},
		Inputs: []Input{userInput, passInput,
			{Name: "maxDays", Label: "Recent within (days)", Type: "number", Default: "3", Help: "A client without a backup this recent counts as not recent."}},
		Adapter: adapter,
		AllowForm: []string{"POST /x?a=salt username ses", "POST /x?a=login username password ses", "POST /x?a=status ses",
			"POST /x?a=usage ses"},
		Fields: []Field{
			{Key: "ok", Label: "OK", Format: FNumber, Default: true, From: from, Value: tally("ok")},
			{Key: "errored", Label: "Errors", Format: FNumber, Default: true, From: from, Value: tally("errored")},
			{Key: "noRecent", Label: "Not recent", Format: FNumber, Default: true, From: from, Value: tally("norecent")},
			{Key: "totalUsed", Label: "Used", Format: FBytes, From: []string{"usage"}, Value: func(d Docs, _ *Conf) (any, error) {
				a, err := list(d, "usage", "")
				if err != nil {
					return nil, err
				}
				return sumOf(a, "used"), nil
			}},
		},
		Guide: Guide{
			Needs:    "The UrBackup server's web address (port 55414), and a user's name and password unless anonymous access is allowed.",
			Steps:    []string{"In UrBackup open Settings → Users → Create user: a user with only the status and progress rights (not admin)."},
			ReadOnly: "Rackward sends UrBackup's salt and login calls, then status and usage, each with only a session field; any other call is refused before it leaves (httpx's AllowForm).",
			Failures: []string{"\"doesn't know that user\": the username is wrong.", "The login was refused: wrong password."},
		},
	})
}
