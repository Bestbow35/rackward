// Widget "qnap", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/qnap/widget.js, proxy.js and component.jsx. Homepage is
// licensed under the GNU GPL v3.0; this is a changed version: rewritten in Go
// for Rackward's server-side engine; the session ID is kept between reads.

package widgets

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"io"
	"net/url"
	"strings"
)

// xmlMap turns an XML document into maps: an element with children is a
// map, one with only text is its text, a repeated element a list.
func xmlMap(b []byte) (map[string]any, error) {
	dec := xml.NewDecoder(bytes.NewReader(b))
	type frame struct {
		name string
		m    map[string]any
		text strings.Builder
	}
	root := &frame{m: map[string]any{}}
	stack := []*frame{root}
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, errors.New("not an XML answer: " + err.Error())
		}
		switch t := tok.(type) {
		case xml.StartElement:
			stack = append(stack, &frame{name: t.Name.Local, m: map[string]any{}})
		case xml.CharData:
			stack[len(stack)-1].text.Write(t)
		case xml.EndElement:
			f := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			var v any = f.m
			if len(f.m) == 0 {
				v = strings.TrimSpace(f.text.String())
			}
			parent := stack[len(stack)-1].m
			switch old := parent[f.name].(type) {
			case nil:
				parent[f.name] = v
			case []any:
				parent[f.name] = append(old, v)
			default:
				parent[f.name] = []any{old, v}
			}
		}
	}
	return root.m, nil
}

func init() {
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, _ []string) (Docs, error) {
		login := func() error {
			form := url.Values{"user": {conf.In("username")}, "pwd": {base64.StdEncoding.EncodeToString([]byte(conf.In("password")))}}
			b, _, err := c.Do(ctx, "POST", "/cgi-bin/authLogin.cgi", []byte(form.Encode()),
				map[string]string{"Content-Type": "application/x-www-form-urlencoded", "Accept": "text/xml"}, true)
			if err != nil {
				return err
			}
			m, err := xmlMap(b)
			if err != nil {
				return err
			}
			sid := toString(get(Docs{"m": m}, "m", "QDocRoot.authSid"))
			if sid == "" || sid == "<nil>" {
				return errorText("the login was refused: check the username and password (2-step verification must be off for this user)")
			}
			c.Session["sid"] = sid
			return nil
		}
		read := func(p string) (map[string]any, bool, error) {
			sid := c.Session["sid"]
			b, _, err := c.Do(ctx, "GET", p+"&sid="+url.QueryEscape(sid), nil, map[string]string{"Accept": "text/xml"}, true)
			if err != nil {
				return nil, false, redact(err, sid)
			}
			m, err := xmlMap(b)
			if err != nil {
				return nil, false, err
			}
			return m, toString(get(Docs{"m": m}, "m", "QDocRoot.authPassed")) == "0", nil
		}
		docs := Docs{}
		for name, p := range map[string]string{
			"system": "/cgi-bin/management/manaRequest.cgi?subfunc=sysinfo&hd=no&multicpu=1",
			"volume": "/cgi-bin/management/chartReq.cgi?chart_func=disk_usage&disk_select=all&include=all",
		} {
			if c.Session["sid"] == "" {
				if err := login(); err != nil {
					return nil, err
				}
			}
			m, expired, err := read(p)
			if err == nil && expired {
				if err := login(); err != nil {
					return nil, err
				}
				m, _, err = read(p)
			}
			if err != nil {
				return nil, err
			}
			docs[name] = m
		}
		return docs, nil
	})
	sysNum := func(path string) func(Docs, *Conf) (any, error) {
		return func(d Docs, _ *Conf) (any, error) {
			s := strings.TrimSpace(strings.TrimSuffix(toString(get(d, "system", "QDocRoot.func.ownContent.root."+path)), "%"))
			f, ok := num(s)
			if !ok {
				return nil, errorText("QNAP sent no " + path)
			}
			return f, nil
		}
	}
	from := []string{"system", "volume"}
	register(&Def{
		Slug: "qnap", Name: "QNAP", Apps: []string{"qnap"}, Upstream: up("qnap", "widget.js", "proxy.js", "component.jsx"),
		Auth: Auth{Kind: AuthSession},
		Inputs: []Input{required(userInput), required(passInput),
			{Name: "volume", Label: "Volume", Type: "text", Help: "Optional: one volume's label; empty = all pools together."}},
		Adapter:    adapter,
		AllowWrite: []string{"POST /cgi-bin/authLogin.cgi"},
		Fields: []Field{
			{Key: "cpuUsage", Label: "CPU", Format: FPercent, Default: true, From: from, Value: sysNum("cpu_usage")},
			{Key: "memUsage", Label: "Memory", Format: FPercent, Default: true, From: from, Value: func(d Docs, c *Conf) (any, error) {
				t, err := sysNum("total_memory")(d, c)
				if err != nil {
					return nil, err
				}
				f, err := sysNum("free_memory")(d, c)
				if err != nil {
					return nil, err
				}
				return pct(t.(float64)-f.(float64), t.(float64)), nil
			}},
			{Key: "systemTempC", Label: "Temperature", Format: FTemp, Default: true, From: from, Value: sysNum("sys_tempc")},
			{Key: "volumeUsage", Label: "Storage used", Format: FPercent, Default: true, From: from, Value: func(d Docs, c *Conf) (any, error) {
				uses := get(d, "volume", "QDocRoot.volumeUseList.volumeUse")
				list, ok := uses.([]any)
				if !ok {
					list = []any{uses}
				}
				want := ""
				if label := c.In("volume"); label != "" {
					vols := get(d, "volume", "QDocRoot.volumeList.volume")
					vl, ok := vols.([]any)
					if !ok {
						vl = []any{vols}
					}
					for _, v := range objs(vl) {
						if toString(v["volumeLabel"]) == label {
							want = toString(v["volumeValue"])
						}
					}
					if want == "" {
						return nil, errorText("volume " + label + " not found")
					}
				}
				var total, free float64
				for _, u := range objs(list) {
					if want != "" && toString(u["volumeValue"]) != want {
						continue
					}
					t, _ := num(u["total_size"])
					f, _ := num(u["free_size"])
					total += t
					free += f
				}
				return pct(total-free, total), nil
			}},
		},
		Guide: Guide{
			Needs: "The QNAP's address (port 8080 or 443) and a user's name and password.",
			Steps: []string{"In Control Panel → Users, make a user (rackward) in the everyone group, without admin rights; 2-step verification must be off for it.",
				"Some readings (temperature, all volumes) are only shown to administrators; if blocks stay empty, the user needs more rights."},
			ReadOnly: sessionReadOnly("the QNAP", "the login (authLogin.cgi)") + " The session ID is never shown in errors.",
			Failures: []string{"The login was refused: wrong password, or 2-step verification is on.", "Volume not found: the label doesn't match Storage & Snapshots."},
		},
	})
}
