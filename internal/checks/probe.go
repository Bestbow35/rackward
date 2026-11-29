// Package checks runs service checks (plan §8): TCP connect, HTTP(S) GET and
// ICMP echo, the "3 failures in a row" state machine, and discovery of the
// services on Proxmox guests (decision 0011). It never touches the store:
// the scheduler's check loop loads checks, calls Run, and saves the outcome.
package checks

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"

	probing "github.com/prometheus-community/pro-bing"
)

// Kind is how a check probes its target.
type Kind string

// Check kinds (the check table's CHECK constraint lists the same).
const (
	KindTCP  Kind = "tcp"  // target host:port; up = the connection is accepted
	KindHTTP Kind = "http" // target URL; up = a response whose status matches Expect
	KindICMP Kind = "icmp" // target host; up = an echo reply
)

// DefaultTimeout bounds one probe when the check has none.
const DefaultTimeout = 5 * time.Second

// Check is one check to run.
type Check struct {
	Kind     Kind
	Target   string
	Timeout  time.Duration
	Expect   string // http only: status codes, "200", "200-299", "200,204"; "" = 200-499
	Insecure bool   // http only: don't verify the TLS certificate
}

// Result is one probe's outcome.
type Result struct {
	OK      bool
	Latency time.Duration // time to connect / first response / echo reply
	Detail  string        // "HTTP 200", "connection refused", "timeout after 5s"…
}

// Run probes c once. It always returns within c.Timeout (or ctx's deadline).
func Run(ctx context.Context, c Check) Result {
	if c.Timeout <= 0 {
		c.Timeout = DefaultTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, c.Timeout)
	defer cancel()
	switch c.Kind {
	case KindTCP:
		return runTCP(ctx, c)
	case KindHTTP:
		return runHTTP(ctx, c)
	case KindICMP:
		return runICMP(ctx, c)
	}
	return Result{Detail: fmt.Sprintf("unknown check kind %q", c.Kind)}
}

func runTCP(ctx context.Context, c Check) Result {
	start := time.Now()
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", c.Target)
	if err != nil {
		return Result{Latency: time.Since(start), Detail: describe(err, c.Timeout)}
	}
	lat := time.Since(start)
	_ = conn.Close()
	return Result{OK: true, Latency: lat, Detail: "connected"}
}

// Two shared transports (verify on / off). Keep-alives are off: every check
// opens a fresh connection, so a stopped service can't hide behind a pooled one.
var (
	secureTransport   = newTransport(false)
	insecureTransport = newTransport(true)
)

func newTransport(insecure bool) *http.Transport {
	return &http.Transport{
		Proxy:               nil, // a check measures the service, never a proxy
		DialContext:         (&net.Dialer{}).DialContext,
		TLSClientConfig:     &tls.Config{InsecureSkipVerify: insecure, MinVersion: tls.VersionTLS12}, //nolint:gosec // per-check opt-in, shown in the UI
		DisableKeepAlives:   true,
		ForceAttemptHTTP2:   true,
		TLSHandshakeTimeout: 10 * time.Second,
	}
}

func httpClient(insecure bool) *http.Client {
	t := secureTransport
	if insecure {
		t = insecureTransport
	}
	return &http.Client{
		Transport: t,
		// Don't follow redirects: a 302 to a login page means the service answered.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func runHTTP(ctx context.Context, c Check) Result {
	u, err := url.Parse(c.Target)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return Result{Detail: "bad URL " + strconv.Quote(c.Target)}
	}
	ok, err := statusMatcher(c.Expect)
	if err != nil {
		return Result{Detail: err.Error()}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.Target, nil)
	if err != nil {
		return Result{Detail: err.Error()}
	}
	req.Header.Set("User-Agent", "rackward-check")
	start := time.Now()
	resp, err := httpClient(c.Insecure).Do(req)
	if err != nil {
		return Result{Latency: time.Since(start), Detail: describe(err, c.Timeout)}
	}
	lat := time.Since(start)
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	_ = resp.Body.Close()
	detail := "HTTP " + strconv.Itoa(resp.StatusCode)
	if !ok(resp.StatusCode) {
		return Result{Latency: lat, Detail: detail + " (expected " + expectText(c.Expect) + ")"}
	}
	return Result{OK: true, Latency: lat, Detail: detail}
}

func expectText(e string) string {
	if strings.TrimSpace(e) == "" {
		return "200-499"
	}
	return e
}

// statusMatcher parses Expect: comma-separated codes or ranges. Empty means
// 200-499: the service answered; 5xx means it's broken behind the listener.
func statusMatcher(expect string) (func(int) bool, error) {
	expect = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(expect), "status"))
	expect = strings.TrimSpace(strings.TrimPrefix(expect, ":"))
	if expect == "" {
		return func(c int) bool { return c >= 200 && c < 500 }, nil
	}
	type span struct{ lo, hi int }
	var spans []span
	for _, p := range strings.Split(expect, ",") {
		p = strings.TrimSpace(p)
		lo, hi, isRange := strings.Cut(p, "-")
		a, err1 := strconv.Atoi(strings.TrimSpace(lo))
		b := a
		var err2 error
		if isRange {
			b, err2 = strconv.Atoi(strings.TrimSpace(hi))
		}
		if err1 != nil || err2 != nil || a < 100 || b > 599 || a > b {
			return nil, fmt.Errorf("bad expect %q (use e.g. 200, 200-299 or 200,204)", expect)
		}
		spans = append(spans, span{a, b})
	}
	return func(c int) bool {
		for _, s := range spans {
			if c >= s.lo && c <= s.hi {
				return true
			}
		}
		return false
	}, nil
}

// ValidExpect reports whether e is a usable Expect value.
func ValidExpect(e string) error {
	_, err := statusMatcher(e)
	return err
}

func runICMP(ctx context.Context, c Check) Result {
	p, err := probing.NewPinger(c.Target)
	if err != nil {
		return Result{Detail: describe(err, c.Timeout)}
	}
	p.Count = 1
	p.Timeout = c.Timeout
	// Unprivileged ICMP ("UDP ping") works when net.ipv4.ping_group_range includes
	// our group; otherwise raw sockets need CAP_NET_RAW (systemd unit, M9).
	p.SetPrivileged(false)
	err = p.RunWithContext(ctx)
	if err != nil && isPermission(err) {
		p, _ = probing.NewPinger(c.Target)
		p.Count, p.Timeout = 1, c.Timeout
		p.SetPrivileged(true)
		err = p.RunWithContext(ctx)
	}
	if err != nil {
		if isPermission(err) {
			return Result{Detail: "ICMP not permitted: allow unprivileged ping (net.ipv4.ping_group_range) or grant CAP_NET_RAW"}
		}
		return Result{Detail: describe(err, c.Timeout)}
	}
	st := p.Statistics()
	if st.PacketsRecv == 0 {
		return Result{Latency: c.Timeout, Detail: "no echo reply within " + c.Timeout.String()}
	}
	return Result{OK: true, Latency: st.AvgRtt, Detail: "echo reply"}
}

func isPermission(err error) bool {
	return errors.Is(err, os.ErrPermission) || errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES) ||
		strings.Contains(err.Error(), "operation not permitted") || strings.Contains(err.Error(), "permission denied")
}

// describe turns a dial/HTTP error into a short human detail.
func describe(err error, timeout time.Duration) string {
	var cve *tls.CertificateVerificationError
	switch {
	case errors.Is(err, context.DeadlineExceeded) || isTimeout(err):
		return "timeout after " + timeout.String()
	case errors.Is(err, syscall.ECONNREFUSED):
		return "connection refused"
	case errors.Is(err, syscall.EHOSTUNREACH):
		return "host unreachable"
	case errors.Is(err, syscall.ENETUNREACH):
		return "network unreachable"
	case errors.Is(err, syscall.ECONNRESET):
		return "connection reset"
	case errors.As(err, &cve):
		return "TLS certificate not trusted: " + cve.Err.Error()
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return "DNS: " + dnsErr.Err
	}
	msg := err.Error()
	if i := strings.LastIndex(msg, ": "); i >= 0 && len(msg)-i < 80 {
		msg = msg[i+2:]
	}
	return msg
}

func isTimeout(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}
