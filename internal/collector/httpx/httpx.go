// Package httpx is the shared HTTP client for collectors: a per-request
// timeout, TLS verification on by default (insecure logged as a warning),
// a read-only guard, and auth hooks (static headers, basic, digest).
package httpx

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path"
	"slices"
	"strings"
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
	// CertSHA256, when set, is the fingerprint of the only certificate accepted
	// (ParseFingerprint). It takes the place of Insecure and CAFile (decision 0204).
	CertSHA256 string
	Timeout    time.Duration
	Log        *slog.Logger

	// AllowWrite lists "METHOD /path" pairs that may be sent although they are
	// not GET/HEAD — e.g. a login POST, or a read-only monitor command. Every
	// other non-GET request is refused before it leaves the process. A "*" in
	// an entry matches within one path segment (path.Match): for a read whose
	// path holds a session ID, like "POST /t_*/downloadsV2/queryPackages".
	AllowWrite []string
	// AllowRPC lists "METHOD /path name" entries: a JSON-RPC request to that path
	// passes only when every call in its body names an allowed method (RPC uses
	// one path for reads and writes, so the path alone can't tell). The name is
	// the call's "method"; a ubus "call" is named "call <object> <method>" from
	// its params; a GraphQL body is "query" or "mutation"; a {"cmd": …} body is
	// "cmd <name>" (see RPCNames). A body that is none of these is refused.
	AllowRPC []string
	// AllowBody lists "METHOD /path body" entries: a request to that path passes
	// only when its body is exactly that body (an API that reads and writes on
	// one path with a fixed read request, like "POST /plugins/httprpc/action.php mode=list").
	AllowBody []string
	// AllowForm lists "METHOD /path?query field1 field2…" entries: a request to
	// that path with exactly that query passes only when its body is a form
	// (application/x-www-form-urlencoded) with no field but the listed ones. For
	// an API that names the call in the query and takes its session in a form,
	// like UrBackup's "POST /x?a=status ses" (M34).
	AllowForm []string
	// OnlyPaths, when set, lists the only paths any request may go to, GET too:
	// for an API that also makes changes with GET (HP P2000 / MSA, decision
	// 0197). A "*" matches within one path segment.
	OnlyPaths []string

	// OldTLS also accepts TLS 1.0 and 1.1 and their ciphers, for devices whose
	// firmware ended before TLS 1.2 (HP iLO 3, P2000: decision 0197). The best
	// version both know is still the one used.
	OldTLS bool

	// Auth decorates every outgoing request (headers, basic auth). Optional.
	Auth func(*http.Request)
	// Digest enables HTTP digest auth (RFC 7616) with these credentials.
	Digest *Credentials
	// Cookies keeps a cookie jar (session logins).
	Cookies bool
	// Transport replaces the network under the read-only guard and the auth
	// hooks (tests: a recording server). Nil = TCP with Insecure / CAFile / CertSHA256.
	Transport http.RoundTripper
	// UnixSocket sends every request over this Unix socket instead of TCP
	// (a local Docker socket: M14). The request URL's host is then ignored.
	UnixSocket string
}

// Credentials is a username/password pair.
type Credentials struct {
	Username, Password string
}

// TLSConfig is the TLS setup New uses: verification on, o.CAFile added to
// the system roots, only the remembered certificate with o.CertSHA256, and
// verification off only with o.Insecure (not logged here: New logs it). For non-HTTP transports such as a WebSocket dialer.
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
	if o.CertSHA256 != "" {
		if err := pin(tlsCfg, o.CertSHA256); err != nil {
			return nil, err
		}
	} else if o.Insecure {
		tlsCfg.InsecureSkipVerify = true //nolint:gosec // opt-in per collector, logged by New
	}
	if o.OldTLS {
		AllowOldTLS(tlsCfg)
	}
	return tlsCfg, nil
}

// AllowOldTLS lets a TLS setup go down to TLS 1.0 with the ciphers of its time.
func AllowOldTLS(c *tls.Config) {
	c.MinVersion = tls.VersionTLS10
	c.CipherSuites = nil
	for _, s := range slices.Concat(tls.CipherSuites(), tls.InsecureCipherSuites()) {
		c.CipherSuites = append(c.CipherSuites, s.ID)
	}
}

// New builds a client. TLS verification stays on unless o.Insecure; with
// o.CertSHA256 only that certificate is accepted.
func New(o Options) (*http.Client, error) {
	log := o.Log
	if log == nil {
		log = slog.Default()
	}
	tlsCfg, err := TLSConfig(o)
	if err != nil {
		return nil, err
	}
	if o.Insecure && o.CertSHA256 == "" {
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
	if o.Transport != nil {
		rt = o.Transport
	}
	if o.Digest != nil {
		rt = &digestTransport{next: rt, creds: *o.Digest}
	}
	if o.Auth != nil {
		rt = authTransport{next: rt, decorate: o.Auth}
	}
	rt = guard{next: rt, allow: o.AllowWrite, rpc: o.AllowRPC, body: o.AllowBody, form: o.AllowForm, only: o.OnlyPaths}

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
	rpc   []string
	body  []string
	form  []string
	only  []string
}

// maxRPCBody caps a JSON-RPC request body the guard reads to check it.
const maxRPCBody = 1 << 20

func (g guard) RoundTrip(r *http.Request) (*http.Response, error) {
	if len(g.only) > 0 && (r.URL.RawQuery != "" || !allowed(g.only, r.URL.Path)) {
		return nil, fmt.Errorf("%w: %s to a path that isn't one of the reads", ErrWriteRefused, r.Method)
	}
	if r.Method == http.MethodGet || r.Method == http.MethodHead || allowed(g.allow, r.Method+" "+r.URL.Path) {
		return g.next.RoundTrip(r)
	}
	if r.URL.RawQuery != "" {
		if fields, ok := g.formEntry(r.Method + " " + r.URL.Path + "?" + r.URL.RawQuery); ok {
			if err := checkForm(r, fields); err != nil {
				return nil, err
			}
			return g.next.RoundTrip(r)
		}
	}
	prefix := r.Method + " " + r.URL.Path + " "
	if slices.ContainsFunc(g.body, func(e string) bool { return strings.HasPrefix(e, prefix) }) {
		if err := g.checkBody(r, prefix); err != nil {
			return nil, err
		}
		return g.next.RoundTrip(r)
	}
	if err := g.checkRPC(r); err != nil {
		return nil, err
	}
	return g.next.RoundTrip(r)
}

// allowed reports whether "METHOD /path" is in the list; an entry with a "*"
// matches within one path segment.
func allowed(list []string, req string) bool {
	for _, e := range list {
		if e == req {
			return true
		}
		if strings.Contains(e, "*") {
			if ok, err := path.Match(e, req); err == nil && ok {
				return true
			}
		}
	}
	return false
}

// readBody reads a request body (up to maxRPCBody) and puts it back.
func readBody(r *http.Request) ([]byte, bool) {
	if r.Body == nil || r.Body == http.NoBody {
		return nil, false
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxRPCBody+1))
	_ = r.Body.Close()
	if err != nil || len(body) > maxRPCBody {
		return nil, false
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	r.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(body)), nil }
	return body, true
}

// formEntry finds the AllowForm entry for "METHOD /path?query" and its fields.
func (g guard) formEntry(req string) ([]string, bool) {
	for _, e := range g.form {
		parts := strings.Fields(e)
		if len(parts) >= 2 && parts[0]+" "+parts[1] == req {
			return parts[2:], true
		}
	}
	return nil, false
}

// checkForm lets a request through when its body is a form with only the
// allowed fields.
func checkForm(r *http.Request, fields []string) error {
	refuse := fmt.Errorf("%w: %s %s (not the allowed form)", ErrWriteRefused, r.Method, r.URL.Path)
	body, ok := readBody(r)
	if !ok {
		body = nil
	}
	vals, err := url.ParseQuery(string(body))
	if err != nil {
		return refuse
	}
	for k := range vals {
		if !slices.Contains(fields, k) {
			return fmt.Errorf("%w: field %q isn't allowed", refuse, k)
		}
	}
	return nil
}

// checkBody lets a request through when its body is exactly an AllowBody one.
func (g guard) checkBody(r *http.Request, prefix string) error {
	refuse := fmt.Errorf("%w: %s %s (not the allowed read request)", ErrWriteRefused, r.Method, r.URL.Path)
	body, ok := readBody(r)
	if !ok || !slices.Contains(g.body, prefix+string(body)) {
		return refuse
	}
	return nil
}

// checkRPC lets a JSON-RPC request through when its path has AllowRPC
// entries and every call in its body is one of them.
func (g guard) checkRPC(r *http.Request) error {
	refuse := fmt.Errorf("%w: %s %s", ErrWriteRefused, r.Method, r.URL.Path)
	prefix := r.Method + " " + r.URL.Path + " "
	if !slices.ContainsFunc(g.rpc, func(e string) bool { return strings.HasPrefix(e, prefix) }) {
		return refuse
	}
	body, ok := readBody(r)
	if !ok {
		return refuse
	}
	names, err := RPCNames(body)
	if err != nil || len(names) == 0 {
		return fmt.Errorf("%w (not a JSON-RPC request)", refuse)
	}
	for _, n := range names {
		if !slices.Contains(g.rpc, prefix+n) {
			return fmt.Errorf("%w: JSON-RPC method %q isn't a read", refuse, n)
		}
	}
	return nil
}

// RPCNames lists the call names in a JSON-RPC body (one call or a batch).
// A ubus call ({"method":"call","params":[session, object, method, args]})
// is named "call <object> <method>", because "call" alone could be anything.
// A GraphQL request ({"query": "…"}) is named "query" when every operation in
// it is a query, else "mutation". A command body ({"cmd": "status"}, xTeVe) is
// named "cmd <name>"; an openmediavault call ({"service": "smart", "method":
// "getListBg"}) "<service>.<method>".
func RPCNames(body []byte) ([]string, error) {
	type call struct {
		Method string            `json:"method"`
		Params []json.RawMessage `json:"params"`
	}
	var calls []call
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) > 0 && trimmed[0] == '[' {
		if err := json.Unmarshal(trimmed, &calls); err != nil {
			return nil, err
		}
	} else {
		var one struct {
			Method  string          `json:"method"`
			Service string          `json:"service"`
			Params  json.RawMessage `json:"params"`
			Query   *string         `json:"query"`
			Cmd     *string         `json:"cmd"`
		}
		if err := json.Unmarshal(trimmed, &one); err != nil {
			return nil, err
		}
		switch {
		case one.Method == "" && one.Query != nil:
			return []string{graphQLKind(*one.Query)}, nil
		case one.Method == "" && one.Cmd != nil && *one.Cmd != "":
			return []string{"cmd " + *one.Cmd}, nil
		}
		if one.Service != "" && one.Method != "" {
			// openmediavault: {"service": "Smart", "method": "getListBg"}.
			return []string{one.Service + "." + one.Method}, nil
		}
		c := call{Method: one.Method}
		if len(one.Params) > 0 && one.Params[0] == '[' {
			_ = json.Unmarshal(one.Params, &c.Params)
		}
		calls = []call{c}
	}
	var out []string
	for _, c := range calls {
		if c.Method == "" {
			return nil, errors.New("a call without a method")
		}
		name := c.Method
		if c.Method == "call" {
			var obj, m string
			if len(c.Params) < 3 || json.Unmarshal(c.Params[1], &obj) != nil || json.Unmarshal(c.Params[2], &m) != nil {
				return nil, errors.New("a ubus call without an object and method")
			}
			name = "call " + obj + " " + m
		}
		out = append(out, name)
	}
	return out, nil
}

// graphQLKind is "query" when a GraphQL document holds only queries (and
// fragments), else "mutation": any "mutation" or "subscription" keyword
// outside braces, strings and comments counts.
func graphQLKind(doc string) string {
	if strings.Contains(doc, `"""`) {
		return "mutation" // block strings: not worth parsing for a read
	}
	depth := 0
	word := strings.Builder{}
	flush := func() bool {
		w := word.String()
		word.Reset()
		return depth == 0 && (w == "mutation" || w == "subscription")
	}
	for i := 0; i < len(doc); i++ {
		ch := doc[i]
		switch {
		case ch == '#':
			for i < len(doc) && doc[i] != '\n' {
				i++
			}
		case ch == '"':
			if flush() {
				return "mutation"
			}
			for i++; i < len(doc) && doc[i] != '"'; i++ {
				if doc[i] == '\\' {
					i++
				}
			}
		case ch == '_' || ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9':
			word.WriteByte(ch)
		default:
			if flush() {
				return "mutation"
			}
			switch ch {
			case '{':
				depth++
			case '}':
				depth--
			}
		}
	}
	if flush() {
		return "mutation"
	}
	return "query"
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
