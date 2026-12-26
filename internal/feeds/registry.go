package feeds

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/Bestbow35/rackward/internal/updates"
)

// maxTagPages caps how many pages of tags are read (Docker Hub's library
// images have thousands).
const maxTagPages = 10

// manifestTypes are the manifests a tag can point at; a multi-arch image's
// digest is its index's, which is what `docker pull` records.
var manifestTypes = strings.Join([]string{
	"application/vnd.oci.image.index.v1+json",
	"application/vnd.docker.distribution.manifest.list.v2+json",
	"application/vnd.oci.image.manifest.v1+json",
	"application/vnd.docker.distribution.manifest.v2+json",
}, ", ")

// Image asks an image's registry (OCI distribution API, anonymous pull
// token) for its tags and the digest its tag points at now. Only what's
// public: a private image answers 401 and stays unknown.
func (f *Fetcher) Image(ctx context.Context, im updates.Image) (updates.ImageInfo, error) {
	base := f.registryBase(im.Registry)
	reg := &registry{f: f, base: base, repo: im.Repo}
	var info updates.ImageInfo
	tags, err := reg.tags(ctx)
	if err != nil {
		return info, err
	}
	info.Newer = updates.NewerTag(im.Tag, tags)
	if d, err := reg.digest(ctx, im.Tag); err == nil {
		info.Digest = d
	} else if info.Newer == "" {
		return info, err
	}
	if info.Newer != "" {
		info.Newer = reg.follow(ctx, im.Tag, info, tags)
	}
	return info, nil
}

// follow says how far to go: the version the image's own "latest" is, not the
// highest number, which can be a line its maker doesn't put everyone on
// (Portainer's STS next to its LTS; decision 0135). What "latest" is can stay
// unknown, or be older than what runs: then the highest number it is.
func (r *registry) follow(ctx context.Context, current string, info updates.ImageInfo, tags []string) string {
	moving := updates.MovingTag(current, tags)
	if moving == "" {
		return info.Newer
	}
	d, err := r.digest(ctx, moving)
	if err != nil {
		return info.Newer
	}
	if d == info.Digest {
		return ""
	}
	for _, t := range updates.Follow(current, tags) {
		x, err := r.digest(ctx, t)
		if err != nil && ctx.Err() != nil {
			return info.Newer
		}
		if err == nil && x == d {
			return t
		}
	}
	return info.Newer
}

func (f *Fetcher) registryBase(name string) string {
	if f.Registry != nil {
		if b := f.Registry(name); b != "" {
			return b
		}
	}
	if name == "docker.io" {
		return "https://registry-1.docker.io"
	}
	return "https://" + name
}

type registry struct {
	f     *Fetcher
	base  string
	repo  string
	token string
}

// call sends a GET or HEAD, fetching an anonymous bearer token once if the
// registry asks for one.
func (r *registry) call(ctx context.Context, method, u string, hdr map[string]string) ([]byte, http.Header, error) {
	for try := 0; ; try++ {
		req, err := http.NewRequestWithContext(ctx, method, u, nil)
		if err != nil {
			return nil, nil, err
		}
		req.Header.Set("User-Agent", UserAgent)
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		if r.token != "" {
			req.Header.Set("Authorization", "Bearer "+r.token)
		}
		b, h, err := r.f.do(req)
		var se *StatusError
		if try == 0 && errors.As(err, &se) && se.Code == http.StatusUnauthorized && r.token == "" {
			if terr := r.login(ctx, h.Get("WWW-Authenticate")); terr != nil {
				return nil, nil, terr
			}
			continue
		}
		return b, h, err
	}
}

// login gets an anonymous pull token from the realm a 401 named.
func (r *registry) login(ctx context.Context, challenge string) error {
	scheme, params, ok := strings.Cut(challenge, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return fmt.Errorf("registry %s: needs a login (%q): only public images are looked up", r.base, scheme)
	}
	p := map[string]string{}
	for _, kv := range splitParams(params) {
		k, v, _ := strings.Cut(kv, "=")
		p[strings.ToLower(strings.TrimSpace(k))] = strings.Trim(strings.TrimSpace(v), `"`)
	}
	realm, err := url.Parse(p["realm"])
	if err != nil || realm.Scheme != "https" && !strings.HasPrefix(r.base, "http://") {
		return fmt.Errorf("registry %s: token realm %q not usable", r.base, p["realm"])
	}
	q := realm.Query()
	if s := p["service"]; s != "" {
		q.Set("service", s)
	}
	q.Set("scope", "repository:"+r.repo+":pull")
	realm.RawQuery = q.Encode()
	b, err := r.f.get(ctx, realm.String(), nil)
	if err != nil {
		return fmt.Errorf("registry token: %w", err)
	}
	var t struct {
		Token       string `json:"token"`
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(b, &t); err != nil {
		return fmt.Errorf("registry token: %w", err)
	}
	r.token = or(t.Token, t.AccessToken)
	if r.token == "" {
		return errors.New("registry token: empty")
	}
	return nil
}

// splitParams splits `realm="a,b",service="c"` on commas outside quotes.
func splitParams(s string) []string {
	var out []string
	var cur strings.Builder
	quoted := false
	for _, c := range s {
		switch {
		case c == '"':
			quoted = !quoted
			cur.WriteRune(c)
		case c == ',' && !quoted:
			out = append(out, cur.String())
			cur.Reset()
		default:
			cur.WriteRune(c)
		}
	}
	return append(out, cur.String())
}

func (r *registry) tags(ctx context.Context) ([]string, error) {
	u := r.base + "/v2/" + r.repo + "/tags/list?n=1000"
	var all []string
	for page := 0; page < maxTagPages && u != ""; page++ {
		b, h, err := r.call(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, err
		}
		var v struct {
			Tags []string `json:"tags"`
		}
		if err := json.Unmarshal(b, &v); err != nil {
			return nil, fmt.Errorf("registry %s tags: %w", r.repo, err)
		}
		all = append(all, v.Tags...)
		u = nextLink(r.base, h.Get("Link"))
	}
	return all, nil
}

// nextLink reads `</v2/x/tags/list?last=y&n=1000>; rel="next"`.
func nextLink(base, link string) string {
	if link == "" || !strings.Contains(link, `rel="next"`) {
		return ""
	}
	i, j := strings.Index(link, "<"), strings.Index(link, ">")
	if i < 0 || j < i {
		return ""
	}
	next := link[i+1 : j]
	if strings.HasPrefix(next, "/") {
		return base + next
	}
	if b, err := url.Parse(base); err == nil {
		if n, err := url.Parse(next); err == nil && n.Host == b.Host {
			return next
		}
	}
	return "" // never follow a link to another host
}

func (r *registry) digest(ctx context.Context, tag string) (string, error) {
	_, h, err := r.call(ctx, http.MethodHead, r.base+"/v2/"+r.repo+"/manifests/"+url.PathEscape(tag),
		map[string]string{"Accept": manifestTypes})
	if err != nil {
		return "", err
	}
	d := h.Get("Docker-Content-Digest")
	if d == "" {
		return "", fmt.Errorf("registry %s: no digest for %s", r.repo, tag)
	}
	return d, nil
}
