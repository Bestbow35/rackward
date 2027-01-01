package actions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/config"
)

// requestTimeout bounds one request; the action as a whole has actions.timeout.
const requestTimeout = 45 * time.Second

// maxBody caps a response.
const maxBody = 32 << 20

// errNotAllowed: a request outside the allow list never leaves the process.
var errNotAllowed = errors.New("actions: request is not on the allow list")

// rule is one request an action client may send: a method and a whole path.
type rule struct {
	method string
	path   *regexp.Regexp
}

func allow(method, pattern string) rule {
	return rule{method: method, path: regexp.MustCompile("^(?:" + pattern + ")$")}
}

// allowList lets through only its rules' requests, under the base path.
type allowList struct {
	next   http.RoundTripper
	prefix string
	rules  []rule
}

func (l allowList) RoundTrip(r *http.Request) (*http.Response, error) {
	p, ok := strings.CutPrefix(r.URL.Path, l.prefix)
	if ok && !strings.Contains(p, "..") {
		for _, x := range l.rules {
			if x.method == r.Method && x.path.MatchString(p) {
				return l.next.RoundTrip(r)
			}
		}
	}
	return nil, fmt.Errorf("%w: %s %s", errNotAllowed, r.Method, r.URL.Path)
}

// client talks to one system an action changes.
type client struct {
	base     url.URL
	hc       *http.Client
	decorate func(*http.Request)
}

type clientOptions struct {
	target   config.ActionTarget
	label    string // for the TLS warning
	rules    []rule
	decorate func(*http.Request)
	log      *slog.Logger
}

// newClient builds a client that can send only o.rules to o.target: TLS
// verified unless insecure or the certificate is remembered, no redirects (they'd carry the credential along).
// tcp:// is http, unix:// a local socket.
func newClient(o clientOptions) (*client, error) {
	u, err := url.Parse(strings.TrimRight(o.target.URL, "/"))
	if err != nil {
		return nil, fmt.Errorf("url: %w", err)
	}
	socket := ""
	switch u.Scheme {
	case "http", "https":
	case "tcp":
		u.Scheme = "http"
	case "unix":
		socket, u = u.Path, &url.URL{Scheme: "http", Host: "docker"}
	default:
		return nil, fmt.Errorf("url: scheme %q is not supported", u.Scheme)
	}
	tlsCfg, err := httpx.TLSConfig(httpx.Options{Insecure: o.target.Insecure, CAFile: o.target.CAFile,
		CertSHA256: o.target.CertSHA256})
	if err != nil {
		return nil, err
	}
	if o.target.Insecure && o.target.CertSHA256 == "" && o.log != nil {
		o.log.Warn("TLS certificate verification disabled", "actions", o.label)
	}
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.TLSClientConfig = tlsCfg
	if socket != "" {
		t.Proxy = nil
		t.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", socket)
		}
	}
	return &client{base: *u, decorate: o.decorate, hc: &http.Client{
		Transport:     allowList{next: t, prefix: u.Path, rules: o.rules},
		Timeout:       requestTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

// session is the client with a cookie jar of its own, for one login.
func (c *client) session() (*client, error) {
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, err
	}
	hc := *c.hc
	hc.Jar = jar
	s := *c
	s.hc = &hc
	return &s, nil
}

// statusError is an answer that isn't a success.
type statusError struct {
	code int
	text string
}

func (e *statusError) Error() string {
	msg := fmt.Sprintf("HTTP %d", e.code)
	switch e.code {
	case http.StatusUnauthorized:
		msg += " (check the action's credential)"
	case http.StatusForbidden:
		msg += " (the action's account may not do this)"
	}
	if e.text != "" {
		msg += ": " + e.text
	}
	return msg
}

func statusIs(err error, code int) bool {
	var s *statusError
	return errors.As(err, &s) && s.code == code
}

type request struct {
	method, path string
	query        url.Values
	body         string
	contentType  string
	header       map[string]string
}

// do sends one request and returns a 2xx answer's body and headers.
func (c *client) do(ctx context.Context, q request) ([]byte, http.Header, error) {
	u := c.base
	u.Path += q.path
	u.RawQuery = q.query.Encode()
	var body io.Reader
	if q.body != "" {
		body = strings.NewReader(q.body)
	}
	req, err := http.NewRequestWithContext(ctx, q.method, u.String(), body)
	if err != nil {
		return nil, nil, err
	}
	if q.contentType != "" {
		req.Header.Set("Content-Type", q.contentType)
	}
	for k, v := range q.header {
		req.Header.Set(k, v)
	}
	if c.decorate != nil {
		c.decorate(req)
	}
	resp, err := c.hc.Do(req) //nolint:gosec // G704: the address comes from config.yaml's actions section
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err // the whole URL says nothing the path doesn't
		}
		return nil, nil, fmt.Errorf("%s %s: %w", q.method, q.path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, resp.Header, fmt.Errorf("%s %s: reading the answer: %w", q.method, q.path, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, resp.Header, fmt.Errorf("%s %s: %w", q.method, q.path,
			&statusError{code: resp.StatusCode, text: errorText(b, resp.Status)})
	}
	return b, resp.Header, nil
}

// errorText is what a refusal says, short: its JSON message, else the status
// line's reason (Proxmox puts the reason there).
func errorText(b []byte, status string) string {
	var m struct {
		Message string            `json:"message"`
		Errors  map[string]string `json:"errors"`
		Meta    struct {
			Msg string `json:"msg"`
		} `json:"meta"`
	}
	text := ""
	if json.Unmarshal(b, &m) == nil {
		text = strings.TrimSpace(m.Message)
		if text == "" {
			text = m.Meta.Msg
		}
		for k, v := range m.Errors {
			text = strings.TrimSpace(text + " " + k + ": " + v)
		}
	}
	if text == "" {
		_, text, _ = strings.Cut(status, " ")
	}
	text = strings.Join(strings.Fields(text), " ")
	if len(text) > 200 {
		text = text[:200] + "…"
	}
	return text
}

// getJSON reads a GET's answer into v.
func (c *client) getJSON(ctx context.Context, path string, query url.Values, v any) error {
	b, _, err := c.do(ctx, request{method: http.MethodGet, path: path, query: query})
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("GET %s: unexpected answer: %w", path, err)
	}
	return nil
}
