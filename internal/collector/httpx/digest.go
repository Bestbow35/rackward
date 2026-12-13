package httpx

import (
	"crypto/md5" //nolint:gosec // RFC 7616 digest auth: MD5 is what the device speaks
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"hash"
	"io"
	"net/http"
	"strings"
	"sync"
)

// digestTransport implements HTTP digest auth (RFC 7616, qop=auth, MD5 or
// SHA-256). It answers a 401 challenge once, then pre-authorises later
// requests with the cached challenge. A request with a body is retried only
// when its body can be read again (GetBody).
type digestTransport struct {
	next  http.RoundTripper
	creds Credentials

	mu    sync.Mutex
	chal  *challenge
	count uint32
}

type challenge struct {
	realm, nonce, opaque, algorithm, qop string
}

func (t *digestTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	t.mu.Lock()
	ch := t.chal
	t.mu.Unlock()
	if ch != nil {
		resp, err := t.send(r, ch)
		if err != nil || resp.StatusCode != http.StatusUnauthorized {
			return resp, err
		}
		// Stale nonce: fall through with the new challenge.
		return t.retry(r, resp)
	}
	resp, err := t.next.RoundTrip(r)
	if err != nil || resp.StatusCode != http.StatusUnauthorized {
		return resp, err
	}
	return t.retry(r, resp)
}

func (t *digestTransport) retry(r *http.Request, resp *http.Response) (*http.Response, error) {
	ch, ok := parseChallenge(resp.Header.Get("WWW-Authenticate"))
	hasBody := r.Body != nil && r.Body != http.NoBody
	if !ok || (hasBody && r.GetBody == nil) {
		return resp, nil
	}
	if hasBody { // a body that can be read again (a SOAP POST, decision 0080)
		b, err := r.GetBody()
		if err != nil {
			return resp, nil
		}
		r = r.Clone(r.Context())
		r.Body = b
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	t.mu.Lock()
	t.chal = ch
	t.count = 0
	t.mu.Unlock()
	return t.send(r, ch)
}

func (t *digestTransport) send(r *http.Request, ch *challenge) (*http.Response, error) {
	t.mu.Lock()
	t.count++
	nc := fmt.Sprintf("%08x", t.count)
	t.mu.Unlock()
	r2 := r.Clone(r.Context())
	r2.Header.Set("Authorization", authorization(ch, t.creds, r.Method, r.URL.RequestURI(), nc, cnonce()))
	return t.next.RoundTrip(r2)
}

func cnonce() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func authorization(ch *challenge, c Credentials, method, uri, nc, cn string) string {
	newHash := func() hash.Hash { return md5.New() } //nolint:gosec // see import
	alg := ch.algorithm
	if strings.EqualFold(alg, "SHA-256") {
		newHash = func() hash.Hash { return sha256.New() }
	}
	h := func(s string) string {
		x := newHash()
		_, _ = io.WriteString(x, s)
		return hex.EncodeToString(x.Sum(nil))
	}
	ha1 := h(c.Username + ":" + ch.realm + ":" + c.Password)
	ha2 := h(method + ":" + uri)
	var resp string
	qop := ""
	if ch.qop != "" {
		for _, q := range strings.Split(ch.qop, ",") {
			if strings.TrimSpace(q) == "auth" {
				qop = "auth"
			}
		}
	}
	if qop != "" {
		resp = h(ha1 + ":" + ch.nonce + ":" + nc + ":" + cn + ":" + qop + ":" + ha2)
	} else {
		resp = h(ha1 + ":" + ch.nonce + ":" + ha2)
	}
	var b strings.Builder
	fmt.Fprintf(&b, `Digest username=%q, realm=%q, nonce=%q, uri=%q, response=%q`,
		c.Username, ch.realm, ch.nonce, uri, resp)
	if alg != "" {
		fmt.Fprintf(&b, ", algorithm=%s", alg)
	}
	if ch.opaque != "" {
		fmt.Fprintf(&b, ", opaque=%q", ch.opaque)
	}
	if qop != "" {
		fmt.Fprintf(&b, `, qop=%s, nc=%s, cnonce=%q`, qop, nc, cn)
	}
	return b.String()
}

func parseChallenge(h string) (*challenge, bool) {
	scheme, rest, ok := strings.Cut(strings.TrimSpace(h), " ")
	if !ok || !strings.EqualFold(scheme, "Digest") {
		return nil, false
	}
	ch := &challenge{}
	for _, kv := range splitParams(rest) {
		k, v, _ := strings.Cut(kv, "=")
		v = strings.Trim(strings.TrimSpace(v), `"`)
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "realm":
			ch.realm = v
		case "nonce":
			ch.nonce = v
		case "opaque":
			ch.opaque = v
		case "algorithm":
			ch.algorithm = v
		case "qop":
			ch.qop = v
		}
	}
	return ch, ch.nonce != ""
}

// splitParams splits on commas that are not inside quotes.
func splitParams(s string) []string {
	var out []string
	var cur strings.Builder
	inQ := false
	for _, r := range s {
		switch {
		case r == '"':
			inQ = !inQ
			cur.WriteRune(r)
		case r == ',' && !inQ:
			out = append(out, cur.String())
			cur.Reset()
		default:
			cur.WriteRune(r)
		}
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}
