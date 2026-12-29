// Package feeds looks versions up online (M19, decision 0034): a product's
// newest release (GitHub and Codeberg releases, MikroTik's, OpenWrt's and Plex's version files),
// a container image's newer tags and current digest (its registry), known
// CVEs per product (NVD), and Rackward's own newest release. Every lookup is
// opt-in (updates.online / updates.rackward_releases, or the switches in the
// app), a plain GET with a timeout and a size cap, and sends nothing but the
// request itself: no version, no ID, a generic User-Agent.
package feeds

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/about"
	"github.com/Bestbow35/rackward/internal/updates"
)

// Repo is Rackward's own GitHub repository (its releases).
const Repo = "Bestbow35/rackward"

// UserAgent is sent with every request: the program's name, nothing else.
const UserAgent = "rackward"

// maxBody caps one response.
const maxBody = 32 << 20

// Fetcher does the lookups. The zero value talks to the real services;
// tests point the bases at a local server.
type Fetcher struct {
	Client      *http.Client // default: 30 s timeout
	GitHubToken string       // optional: raises GitHub's rate limit
	NVDKey      string       // optional: raises NVD's rate limit

	GitHub   string // https://api.github.com
	Codeberg string // https://codeberg.org
	MikroTik string // https://upgrade.mikrotik.com
	OpenWrt  string // https://downloads.openwrt.org
	Plex     string // https://plex.tv
	NVD      string // https://services.nvd.nist.gov
	// Registry maps a registry name ("docker.io") to its API base; nil = the
	// real one (registry-1.docker.io for Docker Hub, https://<name> else).
	Registry func(name string) string
}

func (f *Fetcher) client() *http.Client {
	if f.Client != nil {
		return f.Client
	}
	return &http.Client{Timeout: 30 * time.Second}
}

func or(s, def string) string {
	if s != "" {
		return s
	}
	return def
}

// get sends one GET and returns a 2xx body; hdr adds request headers.
func (f *Fetcher) get(ctx context.Context, u string, hdr map[string]string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", UserAgent)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	b, _, err := f.do(req)
	return b, err
}

func (f *Fetcher) do(req *http.Request) ([]byte, http.Header, error) {
	resp, err := f.client().Do(req) //nolint:gosec // G704: fixed public services, or a registry named by an image the user runs
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return nil, nil, fmt.Errorf("%s %s: %w", req.Method, req.URL.Host+req.URL.Path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return nil, resp.Header, fmt.Errorf("%s %s: %w", req.Method, req.URL.Host+req.URL.Path, err)
	}
	if len(body) > maxBody {
		return nil, resp.Header, fmt.Errorf("%s %s: answer larger than %d bytes", req.Method, req.URL.Host+req.URL.Path, maxBody)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return body, resp.Header, &StatusError{URL: req.URL.Host + req.URL.Path, Code: resp.StatusCode}
	}
	return body, resp.Header, nil
}

// StatusError is a non-2xx answer.
type StatusError struct {
	URL  string
	Code int
}

func (e *StatusError) Error() string {
	msg := fmt.Sprintf("%s: HTTP %d", e.URL, e.Code)
	switch e.Code {
	case http.StatusNotFound:
		msg += " (not found: no release yet, or a private repository)"
	case http.StatusForbidden, http.StatusTooManyRequests:
		msg += " (rate limited: try later, or set a token)"
	}
	return msg
}

// Release looks up a feed's newest release ("github:<owner>/<repo>", with
// "@<major>" the newest of that major version; "codeberg:<owner>/<repo>",
// "mikrotik:routeros", "openwrt", "plex:server").
func (f *Fetcher) Release(ctx context.Context, feed string) (updates.Release, error) {
	kind, arg, _ := strings.Cut(feed, ":")
	switch kind {
	case "github":
		if repo, major, ok := strings.Cut(arg, "@"); ok {
			return f.githubLine(ctx, repo, major)
		}
		return f.github(ctx, arg)
	case "codeberg":
		return f.codeberg(ctx, arg)
	case "mikrotik":
		return f.mikrotik(ctx, arg)
	case "openwrt":
		return f.openwrt(ctx)
	case "plex":
		return f.plex(ctx)
	}
	return updates.Release{}, fmt.Errorf("unknown feed %q", feed)
}

// repoRelease is a release as GitHub and Codeberg (Forgejo) list it.
type repoRelease struct {
	Tag        string    `json:"tag_name"`
	URL        string    `json:"html_url"`
	Published  time.Time `json:"published_at"`
	Draft      bool      `json:"draft"`
	Prerelease bool      `json:"prerelease"`
}

func (r *repoRelease) release() updates.Release {
	return updates.Release{Version: tagVersion(r.Tag), URL: r.URL, Published: r.Published}
}

func (f *Fetcher) githubHeader() map[string]string {
	hdr := map[string]string{"Accept": "application/vnd.github+json", "X-GitHub-Api-Version": "2022-11-28"}
	if f.GitHubToken != "" {
		hdr["Authorization"] = "Bearer " + f.GitHubToken
	}
	return hdr
}

// github reads a repository's latest release (not drafts or pre-releases:
// GitHub's /releases/latest skips them).
func (f *Fetcher) github(ctx context.Context, repo string) (updates.Release, error) {
	return f.latest(ctx, "github "+repo, or(f.GitHub, "https://api.github.com")+"/repos/"+repo+"/releases/latest", f.githubHeader())
}

// codeberg reads a repository's latest release there.
func (f *Fetcher) codeberg(ctx context.Context, repo string) (updates.Release, error) {
	return f.latest(ctx, "codeberg "+repo, or(f.Codeberg, "https://codeberg.org")+"/api/v1/repos/"+repo+"/releases/latest",
		map[string]string{"Accept": "application/json"})
}

func (f *Fetcher) latest(ctx context.Context, what, u string, hdr map[string]string) (updates.Release, error) {
	b, err := f.get(ctx, u, hdr)
	if err != nil {
		return updates.Release{}, err
	}
	var r repoRelease
	if err := json.Unmarshal(b, &r); err != nil {
		return updates.Release{}, fmt.Errorf("%s: %w", what, err)
	}
	if r.Tag == "" {
		return updates.Release{}, fmt.Errorf("%s: release without a tag", what)
	}
	return r.release(), nil
}

// githubLine reads the newest release of one major version, for a product that
// keeps several up to date (updates.Product.Lines).
func (f *Fetcher) githubLine(ctx context.Context, repo, major string) (updates.Release, error) {
	b, err := f.get(ctx, or(f.GitHub, "https://api.github.com")+"/repos/"+repo+"/releases?per_page=100", f.githubHeader())
	if err != nil {
		return updates.Release{}, err
	}
	var rs []repoRelease
	if err := json.Unmarshal(b, &rs); err != nil {
		return updates.Release{}, fmt.Errorf("github %s: %w", repo, err)
	}
	var best updates.Release
	for _, r := range rs {
		if x := r.release(); !r.Draft && !r.Prerelease && updates.Major(x.Version) == major && (best.Version == "" || updates.Compare(best.Version, x.Version) < 0) {
			best = x
		}
	}
	if best.Version == "" {
		return best, fmt.Errorf("github %s: no release of version %s among the newest", repo, major)
	}
	return best, nil
}

// tagVersion is a release tag as a version: "v1.2.3" → "1.2.3",
// "release-5.0.1" → "5.0.1".
func tagVersion(tag string) string {
	tag = strings.TrimSpace(tag)
	for i, r := range tag {
		if r >= '0' && r <= '9' {
			return tag[i:]
		}
	}
	return tag
}

// mikrotik reads RouterOS's newest stable version: "7.20.6 1764000000".
func (f *Fetcher) mikrotik(ctx context.Context, product string) (updates.Release, error) {
	if product != "routeros" {
		return updates.Release{}, fmt.Errorf("mikrotik: unknown product %q", product)
	}
	b, err := f.get(ctx, or(f.MikroTik, "https://upgrade.mikrotik.com")+"/routeros/NEWESTa7.stable", nil)
	if err != nil {
		return updates.Release{}, err
	}
	fs := strings.Fields(string(b))
	if len(fs) == 0 || !updates.IsVersion(fs[0]) {
		return updates.Release{}, errors.New("mikrotik: version file not understood")
	}
	rel := updates.Release{Version: fs[0], URL: "https://mikrotik.com/download/changelogs"}
	if len(fs) > 1 {
		var sec int64
		if _, err := fmt.Sscan(fs[1], &sec); err == nil && sec > 0 {
			rel.Published = time.Unix(sec, 0).UTC()
		}
	}
	return rel, nil
}

// openwrt reads OpenWrt's current stable release.
func (f *Fetcher) openwrt(ctx context.Context) (updates.Release, error) {
	b, err := f.get(ctx, or(f.OpenWrt, "https://downloads.openwrt.org")+"/.versions.json", nil)
	if err != nil {
		return updates.Release{}, err
	}
	var v struct {
		Stable string `json:"stable_version"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return updates.Release{}, fmt.Errorf("openwrt: version file not understood: %w", err)
	}
	if v.Stable == "" {
		return updates.Release{}, errors.New("openwrt: version file names no stable release")
	}
	return updates.Release{Version: v.Stable, URL: "https://openwrt.org/releases/" + releaseLine(v.Stable) + "/start"}, nil
}

// plex reads Plex Media Server's current public release, from the list behind
// Plex's download page. Every platform has the same version there.
func (f *Fetcher) plex(ctx context.Context) (updates.Release, error) {
	b, err := f.get(ctx, or(f.Plex, "https://plex.tv")+"/api/downloads/5.json", nil)
	if err != nil {
		return updates.Release{}, err
	}
	var v struct {
		Computer map[string]struct {
			Version  string `json:"version"`
			Released int64  `json:"release_date"`
		} `json:"computer"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return updates.Release{}, fmt.Errorf("plex: download list not understood: %w", err)
	}
	p := v.Computer["Linux"]
	if !updates.IsVersion(p.Version) {
		return updates.Release{}, errors.New("plex: download list names no version")
	}
	rel := updates.Release{Version: p.Version, URL: "https://www.plex.tv/media-server-downloads/"}
	if p.Released > 0 {
		rel.Published = time.Unix(p.Released, 0).UTC()
	}
	return rel, nil
}

// releaseLine is "24.10" for "24.10.4".
func releaseLine(v string) string {
	p := strings.SplitN(v, ".", 3)
	if len(p) < 2 {
		return v
	}
	return p[0] + "." + p[1]
}

// Rackward reads Rackward's own newest release and, when it is newer than
// running, the ones between the two (decision 0177). What runs is compared
// here and never sent. Without the list the newest is still an answer.
func (f *Fetcher) Rackward(ctx context.Context, running string) (updates.Release, error) {
	rel, err := f.github(ctx, Repo)
	if err != nil || !about.IsRelease(running) || updates.Compare(running, rel.Version) >= 0 {
		return rel, err
	}
	b, err := f.get(ctx, or(f.GitHub, "https://api.github.com")+"/repos/"+Repo+"/releases?per_page=50", f.githubHeader())
	if err != nil {
		return rel, nil //nolint:nilerr // only the list is missing
	}
	var all []repoRelease
	if json.Unmarshal(b, &all) != nil {
		return rel, nil
	}
	for i := range all {
		r := all[i].release()
		if all[i].Draft || all[i].Prerelease || !about.IsRelease(r.Version) ||
			updates.Compare(r.Version, running) <= 0 || updates.Compare(r.Version, rel.Version) >= 0 {
			continue
		}
		rel.Between = append(rel.Between, r)
	}
	slices.SortFunc(rel.Between, func(a, b updates.Release) int { return updates.Compare(b.Version, a.Version) })
	return rel, nil
}
