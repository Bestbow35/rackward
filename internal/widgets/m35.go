package widgets

import (
	"context"
	"encoding/base64"
	"fmt"
	"math"
	"net/url"
	"strings"
	"time"
)

// Helpers the M35 widgets (everything else: code, notes, finance, feeds,
// calendars, games, cameras) share.

// gets reads each needed doc with a GET at paths[doc](conf), with the headers
// hdr(conf) on top of the Def's own sign-in (nil = none).
func gets(paths map[string]func(*Conf) string, hdr func(*Conf) map[string]string) Adapter {
	return AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, need []string) (Docs, error) {
		var h map[string]string
		if hdr != nil {
			h = hdr(conf)
		}
		docs := Docs{}
		for _, n := range need {
			p, ok := paths[n]
			if !ok {
				return nil, fmt.Errorf("no read %q", n)
			}
			v, err := c.GetJSON(ctx, p(conf), h)
			if err != nil {
				return nil, err
			}
			docs[n] = v
		}
		return docs, nil
	})
}

// keyOrBasic signs in with the key in header name (after prefix), or else
// with the username and password (Nextcloud, Paperless, ntfy).
func keyOrBasic(name, prefix string) func(*Conf) map[string]string {
	return func(c *Conf) map[string]string {
		if k := c.In("key"); k != "" {
			return map[string]string{name: prefix + k}
		}
		if c.In("username") != "" || c.In("password") != "" {
			return map[string]string{"Authorization": basicAuth(c.In("username"), c.In("password"))}
		}
		return nil
	}
}

func basicAuth(user, pass string) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+pass))
}

// optKey is a key input that may be left empty (a username and password do instead).
func optKey(label, help string) Input {
	return Input{Name: "key", Label: label, Type: "password", Secret: true, Help: help}
}

// safeLink keeps an http(s) address (resolved against base when relative);
// anything else (javascript:, data:) is "".
func safeLink(s string, base *url.URL) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	u, err := url.Parse(s)
	if err != nil {
		return ""
	}
	if base != nil {
		u = base.ResolveReference(u)
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	return u.String()
}

// monthStart is the first day of the month offset months from now, local time.
func monthStart(offset int) time.Time {
	n := nowFunc()
	return time.Date(n.Year(), n.Month()+time.Month(offset), 1, 0, 0, 0, 0, n.Location())
}

// signedPct shows a percentage with its sign ("+1.25 %").
func signedPct(p float64) string {
	p = math.Round(p*100) / 100
	s := fmt.Sprintf("%.2f %%", p)
	if p > 0 {
		s = "+" + s
	}
	return s
}

// money shows an amount: two decimals, more for amounts under 1 (a coin's price).
func money(v float64, cur string) string {
	s := fmt.Sprintf("%.2f", v)
	if math.Abs(v) < 1 && v != 0 {
		s = fmt.Sprintf("%.6g", v)
	}
	if cur == "" {
		return s
	}
	return s + " " + cur
}

// text is a field reading a string at path (nil when missing).
func text(doc, path string) func(Docs, *Conf) (any, error) {
	return func(d Docs, _ *Conf) (any, error) {
		v := get(d, doc, path)
		if v == nil {
			return nil, nil
		}
		return toString(v), nil
	}
}

// simpleGuide is the guide of an app read with one key and GETs only.
func simpleGuide(app, needs string, steps []string, fails ...string) Guide {
	return Guide{
		Needs:    needs,
		Steps:    steps,
		ReadOnly: "Rackward sends only GET requests to " + app + " (httpx refuses anything else before it leaves).",
		Failures: append([]string{"HTTP 401 or 403: the key is wrong, was revoked, or lacks read access.",
			"Not a JSON answer: the address points at another app or a login page in front of it."}, fails...),
	}
}
