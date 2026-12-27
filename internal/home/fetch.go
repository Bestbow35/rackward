package home

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"
)

// Limits for reading a page (decision 0024).
const (
	maxPage      = 256 << 10
	maxIcon      = 128 << 10
	maxRedirects = 3
	maxIconTries = 4
)

// Reader reads a web service's page and icon. Only GET, only the service's
// own host: redirects and icons pointing elsewhere are not followed.
type Reader interface {
	Read(ctx context.Context, target string, insecure bool) (Page, *Icon, error)
}

// HTTPReader is the Reader for real services.
type HTTPReader struct {
	Timeout time.Duration // per request; default 5 s
	secure  *http.Client
	loose   *http.Client
}

// NewHTTPReader returns a reader with fresh clients: no proxy, no
// keep-alives, redirects handled by the reader.
func NewHTTPReader(timeout time.Duration) *HTTPReader { return newReader(timeout, false) }

// NewLocalReader is an HTTPReader that connects only to local addresses
// (LocalAddr), checked on the address each connection dials, so a host name
// that resolves to the internet is refused too. It reads links added by
// hand: Rackward calls nothing on the internet unless asked (decision 0068).
func NewLocalReader(timeout time.Duration) *HTTPReader { return newReader(timeout, true) }

// LocalAddr is an address on a local network: private (RFC 1918, ULA),
// loopback, link-local, or shared (100.64.0.0/10, as Tailscale uses).
func LocalAddr(a netip.Addr) bool {
	a = a.Unmap()
	return a.IsPrivate() || a.IsLoopback() || a.IsLinkLocalUnicast() || cgnat.Contains(a)
}

var cgnat = netip.MustParsePrefix("100.64.0.0/10")

// errNotLocal: a local reader was pointed at the internet.
var errNotLocal = errors.New("not a local address: links on the internet are not read")

func localOnly(_, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil || !LocalAddr(ap.Addr()) {
		return errNotLocal
	}
	return nil
}

func newReader(timeout time.Duration, local bool) *HTTPReader {
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	dialer := &net.Dialer{Timeout: timeout}
	if local {
		dialer.Control = localOnly
	}
	mk := func(insecure bool) *http.Client {
		return &http.Client{
			Transport: &http.Transport{
				DialContext:       dialer.DialContext,
				Proxy:             nil,
				DisableKeepAlives: true,
				TLSClientConfig: &tls.Config{
					InsecureSkipVerify: insecure, //nolint:gosec // per service, as discovery found it (decision 0011)
					MinVersion:         tls.VersionTLS12,
				},
				ResponseHeaderTimeout: timeout,
				TLSHandshakeTimeout:   timeout,
			},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}
	}
	return &HTTPReader{Timeout: timeout, secure: mk(false), loose: mk(true)}
}

func (r *HTTPReader) client(insecure bool) *http.Client {
	if insecure {
		return r.loose
	}
	return r.secure
}

// Read fetches target, follows up to 3 redirects (or pages that only send the
// browser on) on the same host, and then
// the best icon the page names (or /favicon.ico).
func (r *HTTPReader) Read(ctx context.Context, target string, insecure bool) (Page, *Icon, error) {
	start, err := url.Parse(target)
	if err != nil || (start.Scheme != "http" && start.Scheme != "https") || start.Host == "" {
		return Page{}, nil, fmt.Errorf("not a web address: %q", target)
	}
	cur := start
	var p Page
	for hop := 0; ; hop++ {
		g, err := r.get(ctx, cur, insecure, maxPage, acceptPage)
		if err != nil {
			return Page{}, nil, err
		}
		p = Page{Status: g.status, Header: g.header, URL: cur.String(), Body: string(g.body)}
		loc := g.header.Get("Location")
		if g.status < 300 || g.status >= 400 {
			loc = metaRefresh(g.body) // a page that only sends the browser on, like LuCI's
		}
		if loc == "" || hop == maxRedirects {
			break
		}
		next, err := cur.Parse(loc)
		if err != nil || !sameHost(next, start) || (next.Scheme != "http" && next.Scheme != "https") {
			break
		}
		cur = next
	}
	if isHTML(p.Header.Get("Content-Type"), p.Body) {
		p.Title, p.Icons = parseHTML([]byte(p.Body), cur)
	}
	root := &url.URL{Scheme: cur.Scheme, Host: cur.Host, Path: "/favicon.ico"}
	cands := append(p.Icons, root.String())
	var icon *Icon
	for i, c := range cands {
		if i == maxIconTries || ctx.Err() != nil {
			break
		}
		u, err := url.Parse(c)
		if err != nil {
			continue
		}
		if ic := r.icon(ctx, u, insecure); ic != nil {
			icon = ic
			break
		}
	}
	return p, icon, nil
}

const (
	acceptPage = "text/html,application/xhtml+xml,*/*;q=0.8"
	acceptData = "application/json,*/*;q=0.8"
	maxData    = 1 << 20
)

// Fetch sends one GET for what an app says about itself (its version, decision
// 0147). It follows no redirect: an app that sends it to a login has nothing
// to say without one.
func (r *HTTPReader) Fetch(ctx context.Context, target string, insecure bool) (int, []byte, error) {
	u, err := url.Parse(target)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return 0, nil, fmt.Errorf("not a web address: %q", target)
	}
	g, err := r.get(ctx, u, insecure, maxData, acceptData)
	if err == nil && g.truncated {
		err = errors.New("the answer is too long")
	}
	return g.status, g.body, err
}

// got is one answer, read and closed.
type got struct {
	status    int
	header    http.Header
	body      []byte
	truncated bool // longer than the limit
}

func (r *HTTPReader) get(ctx context.Context, u *url.URL, insecure bool, limit int64, accept string) (got, error) {
	ctx, cancel := context.WithTimeout(ctx, r.Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return got{}, err
	}
	req.Header.Set("User-Agent", "rackward-home")
	req.Header.Set("Accept", accept)
	resp, err := r.client(insecure).Do(req)
	if err != nil {
		return got{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return got{}, err
	}
	g := got{status: resp.StatusCode, header: resp.Header, body: body}
	if int64(len(body)) > limit {
		g.body, g.truncated = body[:limit], true
	}
	return g, nil
}

// icon fetches an image; nil if it isn't one, is too big or doesn't answer 200.
func (r *HTTPReader) icon(ctx context.Context, u *url.URL, insecure bool) *Icon {
	g, err := r.get(ctx, u, insecure, maxIcon, acceptPage)
	if err != nil || g.status != http.StatusOK || g.truncated || len(g.body) == 0 {
		return nil
	}
	typ := ImageType(g.body)
	if typ == "" {
		return nil
	}
	return &Icon{Type: typ, Data: g.body}
}

// ImageType returns the media type of an icon by its bytes (never trusting
// the server's header), "" if it isn't an image Rackward serves.
func ImageType(b []byte) string {
	switch {
	case len(b) >= 4 && b[0] == 0 && b[1] == 0 && b[2] == 1 && b[3] == 0:
		return "image/x-icon"
	case bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")):
		return "image/png"
	case bytes.HasPrefix(b, []byte("GIF87a")), bytes.HasPrefix(b, []byte("GIF89a")):
		return "image/gif"
	case bytes.HasPrefix(b, []byte("\xff\xd8\xff")):
		return "image/jpeg"
	case len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		return "image/webp"
	}
	head := strings.ToLower(string(b[:min(len(b), 1024)]))
	head = strings.TrimSpace(strings.TrimPrefix(head, "\ufeff"))
	if strings.HasPrefix(head, "<svg") || (strings.HasPrefix(head, "<?xml") || strings.HasPrefix(head, "<!--") ||
		strings.HasPrefix(head, "<!doctype svg")) && strings.Contains(head, "<svg") {
		return "image/svg+xml"
	}
	return ""
}

func isHTML(ct, body string) bool {
	ct = strings.ToLower(ct)
	if strings.Contains(ct, "html") {
		return true
	}
	if ct != "" && !strings.HasPrefix(ct, "text/plain") {
		return false
	}
	head := strings.ToLower(strings.TrimSpace(body[:min(len(body), 512)]))
	return strings.HasPrefix(head, "<!doctype html") || strings.HasPrefix(head, "<html")
}
