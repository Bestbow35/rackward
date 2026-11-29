// Package httpx is the shared HTTP client for collectors: a per-request
// timeout, TLS verification on by default (insecure logged as a warning),
// a read-only guard, and auth hooks (static headers, basic, digest).
package httpx

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"slices"
	"time"
)

// DefaultTimeout bounds one request when Options.Timeout is zero.
const DefaultTimeout = 20 * time.Second

// MaxBody caps a response body. Larger responses are an error, not truncated.
const MaxBody = 64 << 20

// Options configures a client.
type Options struct {
	Collector string // instance name, for log lines
	Insecure  bool   // skip TLS verification (logged as a warning)
	CAFile    string // extra CA bundle (PEM)
	Timeout   time.Duration
	Log       *slog.Logger

	// AllowWrite lists "METHOD /path" pairs that may be sent although they are
	// not GET/HEAD — e.g. a login POST, or a read-only monitor command. Every
	// other non-GET request is refused before it leaves the process.
	AllowWrite []string

	// Auth decorates every outgoing request (headers, basic auth). Optional.
	Auth func(*http.Request)
	// Digest enables HTTP digest auth (RFC 7616) with these credentials.
	Digest *Credentials
	// Cookies keeps a cookie jar (session logins).
	Cookies bool
	// UnixSocket sends every request over this Unix socket instead of TCP
	// (a local Docker socket: M14). The request URL's host is then ignored.
	UnixSocket string
}

// Credentials is a username/password pair.
type Credentials struct {
	Username, Password string
}

// TLSConfig is the TLS setup New uses: verification on, o.CAFile added to
// the system roots, verification off only with o.Insecure (not logged here:
// New logs it). For non-HTTP transports such as a WebSocket dialer.
func TLSConfig(o Options) (*tls.Config, error) {
	tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if o.CAFile != "" {
		pem, err := os.ReadFile(o.CAFile)
		if err != nil {
			return nil, fmt.Errorf("ca_file: %w", err)
		}
		pool, err := x509.SystemCertPool()
		if err != nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("ca_file %s: no PEM certificates found", o.CAFile)
		}
		tlsCfg.RootCAs = pool
	}
	if o.Insecure {
		tlsCfg.InsecureSkipVerify = true //nolint:gosec // opt-in per collector, logged by New
	}
	return tlsCfg, nil
}

// New builds a client. TLS verification stays on unless o.Insecure.
func New(o Options) (*http.Client, error) {
	log := o.Log
	if log == nil {
		log = slog.Default()
	}
	tlsCfg, err := TLSConfig(o)
	if err != nil {
		return nil, err
	}
	if o.Insecure {
		log.Warn("TLS certificate verification disabled", "collector", o.Collector)
	}
	base := http.DefaultTransport.(*http.Transport).Clone()
	base.TLSClientConfig = tlsCfg
	base.ResponseHeaderTimeout = timeoutOr(o.Timeout)
	if o.UnixSocket != "" {
		path := o.UnixSocket
		base.Proxy = nil
		base.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", path)
		}
	}

	var rt http.RoundTripper = base
	if o.Digest != nil {
		rt = &digestTransport{next: rt, creds: *o.Digest}
	}
	if o.Auth != nil {
		rt = authTransport{next: rt, decorate: o.Auth}
	}
	rt = guard{next: rt, allow: o.AllowWrite}

	c := &http.Client{
		Transport: rt,
		Timeout:   timeoutOr(o.Timeout),
		// Redirects can carry auth headers to other hosts; collectors never need them.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	if o.Cookies {
		jar, err := cookiejar.New(nil)
		if err != nil {
			return nil, err
		}
		c.Jar = jar
	}
	return c, nil
}

func timeoutOr(d time.Duration) time.Duration {
	if d <= 0 {
		return DefaultTimeout
	}
	return d
}

// ErrWriteRefused is returned for a non-GET request that is not allow-listed.
var ErrWriteRefused = errors.New("httpx: refusing non-read request (collectors are read-only)")

type guard struct {
	next  http.RoundTripper
	allow []string
}

func (g guard) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead &&
		!slices.Contains(g.allow, r.Method+" "+r.URL.Path) {
		return nil, fmt.Errorf("%w: %s %s", ErrWriteRefused, r.Method, r.URL.Path)
	}
	return g.next.RoundTrip(r)
}

type authTransport struct {
	next     http.RoundTripper
	decorate func(*http.Request)
}

func (a authTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	a.decorate(r)
	return a.next.RoundTrip(r)
}

// StatusError is a non-2xx response.
type StatusError struct {
	Method, Path string
	Code         int
	Body         string // first bytes, for diagnostics
}

func (e *StatusError) Error() string {
	msg := fmt.Sprintf("%s %s: HTTP %d", e.Method, e.Path, e.Code)
	switch e.Code {
	case http.StatusUnauthorized:
		msg += " (check credentials)"
	case http.StatusForbidden:
		msg += " (account lacks a read privilege for this endpoint)"
	}
	return msg
}

// Do sends req and returns the body and headers of a 2xx response (body
// capped at MaxBody). The response body is always read and closed here.
func Do(c *http.Client, req *http.Request) ([]byte, http.Header, error) {
	resp, err := c.Do(req) //nolint:gosec // G704: the URL is the operator-configured source address
	if err != nil {
		// *url.Error repeats the whole URL, query included (a session ID for
		// some APIs): the path is enough.
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return nil, nil, fmt.Errorf("%s %s: %w", req.Method, req.URL.Path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxBody+1))
	if err != nil {
		return nil, resp.Header, fmt.Errorf("%s %s: reading body: %w", req.Method, req.URL.Path, err)
	}
	if len(body) > MaxBody {
		return nil, resp.Header, fmt.Errorf("%s %s: response larger than %d bytes", req.Method, req.URL.Path, MaxBody)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		snip := string(body)
		if len(snip) > 200 {
			snip = snip[:200]
		}
		return nil, resp.Header, &StatusError{Method: req.Method, Path: req.URL.Path, Code: resp.StatusCode, Body: snip}
	}
	return body, resp.Header, nil
}

// Get fetches url with GET and returns the body of a 2xx response.
func Get(ctx context.Context, c *http.Client, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	body, _, err := Do(c, req)
	return body, err
}
