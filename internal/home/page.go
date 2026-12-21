package home

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

// Page is what a web service answered: the last page after redirects on the
// same host.
type Page struct {
	Status int
	Header http.Header
	Title  string
	Body   string // the first bytes of the page (maxPage)
	URL    string // the page's URL after redirects
	Icons  []string
}

// Icon is an app's own icon.
type Icon struct {
	Type string // image/png, image/svg+xml, …
	Data []byte
}

// parseHTML reads the title and the icon links of a page. Icon links are
// resolved against base and kept only when they stay on base's host; the
// best come first (apple-touch-icon, then larger sizes, then SVG).
func parseHTML(body []byte, base *url.URL) (title string, icons []string) {
	z := html.NewTokenizer(bytes.NewReader(body))
	type cand struct {
		href string
		rank int
	}
	var cs []cand
	var baseHref *url.URL
	inTitle := false
	for {
		tt := z.Next()
		switch tt {
		case html.ErrorToken:
			if !errors.Is(z.Err(), io.EOF) && title == "" && len(cs) == 0 {
				return "", nil
			}
			sort.SliceStable(cs, func(i, j int) bool { return cs[i].rank > cs[j].rank })
			seen := map[string]bool{}
			ref := base
			if baseHref != nil {
				ref = base.ResolveReference(baseHref)
			}
			for _, c := range cs {
				u, err := url.Parse(strings.TrimSpace(c.href))
				if err != nil {
					continue
				}
				abs := ref.ResolveReference(u)
				if !sameHost(abs, base) || (abs.Scheme != "http" && abs.Scheme != "https") || seen[abs.String()] {
					continue
				}
				seen[abs.String()] = true
				icons = append(icons, abs.String())
			}
			return cleanTitle(title), icons
		case html.StartTagToken, html.SelfClosingTagToken:
			name, hasAttr := z.TagName()
			tag := string(name)
			if tag == "title" && title == "" {
				inTitle = tt == html.StartTagToken
				continue
			}
			if !hasAttr || (tag != "link" && tag != "base") {
				continue
			}
			attrs := map[string]string{}
			for {
				k, v, more := z.TagAttr()
				attrs[strings.ToLower(string(k))] = string(v)
				if !more {
					break
				}
			}
			if tag == "base" {
				if u, err := url.Parse(attrs["href"]); err == nil && baseHref == nil {
					baseHref = u
				}
				continue
			}
			if attrs["href"] == "" || strings.HasPrefix(attrs["href"], "data:") {
				continue
			}
			if r := iconRank(attrs["rel"], attrs["sizes"], attrs["type"], attrs["href"]); r > 0 {
				cs = append(cs, cand{attrs["href"], r})
			}
		case html.TextToken:
			if inTitle {
				title += string(z.Text())
			}
		case html.EndTagToken:
			if name, _ := z.TagName(); string(name) == "title" {
				inTitle = false
			}
		}
	}
}

// maxRefreshDelay: a page that sends the browser on within these seconds is a
// redirect; a longer wait is a page to look at.
const maxRefreshDelay = 5

// metaRefresh is the address a page sends the browser on to by itself
// (<meta http-equiv="refresh" content="0; url=cgi-bin/luci/">, how OpenWrt's
// LuCI answers on /), "" if it doesn't. One meant for browsers without
// scripts doesn't count.
func metaRefresh(body []byte) string {
	z := html.NewTokenizer(bytes.NewReader(body))
	noscript := false
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			return ""
		}
		if tt != html.StartTagToken && tt != html.SelfClosingTagToken && tt != html.EndTagToken {
			continue
		}
		name, hasAttr := z.TagName()
		switch string(name) {
		case "noscript":
			noscript = tt == html.StartTagToken
		case "meta":
			attrs := map[string]string{}
			for hasAttr {
				var k, v []byte
				k, v, hasAttr = z.TagAttr()
				attrs[strings.ToLower(string(k))] = string(v)
			}
			if noscript || !strings.EqualFold(strings.TrimSpace(attrs["http-equiv"]), "refresh") {
				continue
			}
			content := attrs["content"]
			i := strings.IndexAny(content, ";,")
			if i < 0 {
				continue
			}
			if sec, err := strconv.ParseFloat(strings.TrimSpace(content[:i]), 64); err != nil || sec > maxRefreshDelay {
				continue
			}
			to := strings.TrimSpace(content[i+1:])
			if len(to) > 4 && strings.EqualFold(to[:3], "url") {
				to = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(to[3:]), "="))
			}
			if to = strings.Trim(to, `"' `); to != "" {
				return to
			}
		}
	}
}

// iconRank scores an icon link; 0 = not an icon. Large raster icons and SVG
// draw well on a tile; a 16 px favicon is the last choice.
func iconRank(rel, sizes, typ, href string) int {
	rel = strings.ToLower(rel)
	fields := strings.Fields(rel)
	isIcon, touch := false, false
	for _, f := range fields {
		switch f {
		case "icon":
			isIcon = true
		case "apple-touch-icon", "apple-touch-icon-precomposed":
			isIcon, touch = true, true
		}
	}
	if !isIcon || strings.Contains(rel, "mask-icon") {
		return 0
	}
	size := 0
	for _, s := range strings.Fields(strings.ToLower(sizes)) {
		if s == "any" {
			size = 512
			break
		}
		w, _, _ := strings.Cut(s, "x")
		if n, err := strconv.Atoi(w); err == nil && n > size {
			size = n
		}
	}
	svg := strings.Contains(typ, "svg") || strings.HasSuffix(strings.ToLower(strings.SplitN(href, "?", 2)[0]), ".svg")
	switch {
	case svg:
		return 900
	case touch:
		return 800 + min(size, 99)
	case size >= 48:
		return 500 + min(size, 299)
	case size > 0:
		return 100 + size
	}
	return 300
}

func sameHost(a, b *url.URL) bool { return strings.EqualFold(a.Hostname(), b.Hostname()) }

// cleanTitle collapses whitespace.
func cleanTitle(t string) string {
	t = strings.Join(strings.Fields(html.UnescapeString(t)), " ")
	if len(t) > 200 {
		t = t[:200]
	}
	return t
}

// genericTitles say nothing about which app a page is.
var genericTitles = map[string]bool{
	"login": true, "log in": true, "sign in": true, "signin": true, "home": true, "welcome": true, "dashboard": true,
	"index": true, "loading": true, "loading...": true, "redirecting": true, "redirecting...": true, "error": true,
	"unauthorized": true, "forbidden": true, "not found": true, "document": true, "untitled": true, "react app": true,
	"vite app": true, "vite + react + ts": true, "vite + react": true, "app": true, "web ui": true, "webui": true,
	"swagger ui": true, "fastapi - swagger ui": true, "api": true, "ok": true, "default page": true, "test page": true,
	"site": true, "website": true, "authentication required": true, "access denied": true,
}

var titleNoise = []string{"login", "log in", "sign in", "signin", "sign-in", "welcome to", "welcome", "dashboard", "home"}

// NameFromTitle returns a tile name from an unknown app's page title, "" when
// the title isn't a real name ("Login", "Bad Request (400)", an address).
func NameFromTitle(t string) string {
	t = strings.TrimSpace(t)
	// "Login - App", "App | Sign in", "Sign in · App"
	for _, sep := range []string{" - ", " | ", " · ", " – ", " — ", ": "} {
		if a, b, ok := strings.Cut(t, sep); ok {
			switch {
			case isNoise(a):
				t = strings.TrimSpace(b)
			case isNoise(b):
				t = strings.TrimSpace(a)
			}
		}
	}
	low := strings.ToLower(t)
	switch {
	case len([]rune(t)) < 2 || len([]rune(t)) > 40, genericTitles[low], isNoise(low):
		return ""
	case strings.HasPrefix(low, "index of "), strings.ContainsAny(t, "<>{}"):
		return ""
	}
	for _, w := range []string{"bad request", "not found", "forbidden", "unauthorized", "error", "internal server",
		"service unavailable", "bad gateway", "gateway timeout", "moved", "found"} {
		if strings.HasPrefix(low, w) || strings.HasSuffix(low, w) {
			return ""
		}
	}
	if _, err := strconv.Atoi(strings.ReplaceAll(t, ".", "")); err == nil { // an address
		return ""
	}
	return t
}

func isNoise(s string) bool {
	s = strings.ToLower(strings.TrimSpace(s))
	for _, n := range titleNoise {
		if s == n {
			return true
		}
	}
	return false
}
