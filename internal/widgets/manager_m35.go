package widgets

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector/httpx"
)

// What the M35 widgets need from the Manager: the *arr apps for the calendar,
// the iframe origins for the page's CSP, and a camera's stream.

// arrKinds are the apps whose calendars the calendar widget reads.
var arrKinds = []string{"sonarr", "radarr", "lidarr", "readarr"}

// arrs lists the *arr apps Rackward can read: its media apps of those kinds,
// and the Home widgets of those apps (their own address and key). The same
// address is listed once.
func (m *Manager) arrs(ctx context.Context) ([]Lent, error) {
	var out []Lent
	var errs []error
	seen := map[string]bool{}
	add := func(l Lent) {
		k := strings.ToLower(strings.TrimRight(strings.TrimSpace(l.URL), "/"))
		if k == "" || seen[k] {
			return
		}
		seen[k] = true
		out = append(out, l)
	}
	if m.Lendables != nil && m.Lender != nil {
		list, err := m.Lendables(ctx)
		errs = append(errs, err)
		for _, a := range list {
			if a.From != "media" || !slices.Contains(arrKinds, a.Kind) {
				continue
			}
			l, err := m.Lender.Lend(ctx, "media", a.Name)
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", a.Name, err))
				continue
			}
			l.Name = a.Name
			add(l)
		}
	}
	if m.Store != nil {
		ws, err := m.Store.HomeWidgets(ctx)
		errs = append(errs, err)
		for _, w := range ws {
			d, ok := Get(w.Slug)
			if !ok || !slices.Contains(arrKinds, w.Slug) {
				continue
			}
			plain, err := m.plainSecrets(&w, nil)
			if err != nil {
				errs = append(errs, err)
				continue
			}
			c := m.config(w)
			conf, err := m.confNoArrs(ctx, d, c, plain)
			if err != nil {
				errs = append(errs, err)
				continue
			}
			name := d.Name
			if u, err := url.Parse(conf.URL); err == nil && u.Host != "" {
				name += " (" + u.Host + ")"
			}
			add(Lent{Name: name, Kind: w.Slug, URL: conf.URL, Insecure: conf.Insecure, CertSHA256: conf.CertSHA256,
				Fields: map[string]string{"api_key": conf.In("key")}})
		}
	}
	return out, errors.Join(errs...)
}

// confNoArrs is conf without the calendar's hook (an *arr widget's own).
func (m *Manager) confNoArrs(ctx context.Context, d *Def, c Config, plain map[string]string) (*Conf, error) {
	conf, err := m.conf(ctx, d, c, plain)
	if conf != nil {
		conf.Arrs = nil
	}
	return conf, err
}

// cspHost is what may follow scheme:// in a CSP source: a host name, an IPv4
// or bracketed IPv6 address, and a port. Anything else (a quote, a semicolon,
// a space) would change the policy.
var cspHost = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*|\[[0-9a-f:.]+\])(:[0-9]{1,5})?$`)

// FrameOrigin is the origin of an iframe widget's page as a CSP source, or
// an error when it can't be one.
func FrameOrigin(s string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(s))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil {
		return "", errors.New("the page must be http(s)://host[:port][/path], without a user name")
	}
	h := strings.ToLower(u.Host)
	if !cspHost.MatchString(h) {
		return "", fmt.Errorf("the host %q can't be allowed in the page's frame policy", u.Host)
	}
	return u.Scheme + "://" + h, nil
}

// FrameOrigins lists the origins of every iframe widget's page: the page's
// CSP allows frames from these only (M35). Kept until a widget changes.
func (m *Manager) FrameOrigins(ctx context.Context) []string {
	m.mu.Lock()
	if m.frames != nil {
		out := *m.frames
		m.mu.Unlock()
		return out
	}
	m.mu.Unlock()
	if m.Store == nil {
		return nil
	}
	ws, err := m.Store.HomeWidgets(ctx)
	if err != nil {
		m.log().Warn("widgets: frame origins", "err", err)
		return nil
	}
	var out []string
	for _, w := range ws {
		if w.Slug != "iframe" {
			continue
		}
		if o, err := FrameOrigin(w.URL); err == nil && !slices.Contains(out, o) {
			out = append(out, o)
		}
	}
	slices.Sort(out)
	m.mu.Lock()
	m.frames = &out
	m.mu.Unlock()
	return out
}

// Stream limits (M35: the stream is capped, and stops when the page closes).
const (
	MaxStreams    = 4                // open at once, every camera together
	StreamFor     = 30 * time.Minute // then the page opens it again
	MaxStreamSize = 2 << 30          // bytes in one stream
)

// ErrTooManyStreams: MaxStreams are open.
var ErrTooManyStreams = errors.New("too many camera streams open: close one")

// Stream is a camera's stream, read through Rackward.
type Stream struct {
	Body        io.ReadCloser
	ContentType string
	done        func()
}

// Close ends the stream and frees its slot.
func (s *Stream) Close() error {
	err := s.Body.Close()
	s.done()
	return err
}

// Stream opens an mjpeg widget's camera (GET only, under the read-only
// guard). The caller copies Body to the page and closes it when the page
// goes away; it also ends after StreamFor or MaxStreamSize.
func (m *Manager) Stream(ctx context.Context, id int64) (*Stream, error) {
	w, err := m.Store.HomeWidget(ctx, id)
	if err != nil {
		return nil, err
	}
	d, ok := Get(w.Slug)
	if !ok || d.Slug != "mjpeg" {
		return nil, fmt.Errorf("%w: widget %d isn't a camera", ErrUnknown, id)
	}
	plain, err := m.plainSecrets(&w, nil)
	if err != nil {
		return nil, err
	}
	conf, err := m.conf(ctx, d, m.config(w), plain)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	if m.streams >= MaxStreams {
		m.mu.Unlock()
		return nil, ErrTooManyStreams
	}
	m.streams++
	m.mu.Unlock()
	release := func() {
		m.mu.Lock()
		m.streams--
		m.mu.Unlock()
	}
	s, err := openStream(ctx, d, conf, m.transport(d))
	if err != nil {
		release()
		return nil, err
	}
	s.done = release
	return s, nil
}

func openStream(ctx context.Context, d *Def, conf *Conf, tr Transport) (*Stream, error) {
	c, err := NewClient(d, conf, nil, tr)
	if err != nil {
		return nil, err
	}
	hc := *c.HC
	hc.Timeout = 0 // a stream runs long; the guard's header timeout still holds, and StreamFor ends it
	sctx, cancel := context.WithTimeout(ctx, StreamFor)
	req, err := http.NewRequestWithContext(sctx, http.MethodGet, c.URL(""), nil)
	if err != nil {
		cancel()
		return nil, err
	}
	if c.sign != nil {
		c.sign(req)
	}
	req.Header.Set("Accept", "multipart/x-mixed-replace, image/*")
	resp, err := hc.Do(req) //nolint:bodyclose // closed by the Stream's Close (closerFunc below), or here on a bad answer
	if err != nil {
		cancel()
		return nil, err
	}
	ct, err := streamType(resp)
	if err != nil {
		_ = resp.Body.Close()
		cancel()
		return nil, err
	}
	body := struct {
		io.Reader
		io.Closer
	}{io.LimitReader(resp.Body, MaxStreamSize), closerFunc(func() error { cancel(); return resp.Body.Close() })}
	return &Stream{Body: body, ContentType: ct}, nil
}

// streamType checks a camera's answer: 2xx, and an image or an MJPEG
// stream. The type is passed on as the camera gave it, boundary included.
func streamType(resp *http.Response) (string, error) {
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return "", &httpx.StatusError{Method: http.MethodGet, Path: resp.Request.URL.Path, Code: resp.StatusCode}
	}
	ct := resp.Header.Get("Content-Type")
	mt, params, err := mime.ParseMediaType(ct)
	switch {
	case err != nil:
		return "", fmt.Errorf("the camera's answer has no type (%q): is this its MJPEG address?", ct)
	case mt == "multipart/x-mixed-replace" && params["boundary"] != "":
		return mime.FormatMediaType(mt, map[string]string{"boundary": params["boundary"]}), nil
	case mt == "image/jpeg" || mt == "image/png" || mt == "image/gif" || mt == "image/webp":
		return mt, nil
	}
	return "", fmt.Errorf("the camera answered %s, not an MJPEG stream or an image", mt)
}

type closerFunc func() error

func (f closerFunc) Close() error { return f() }
