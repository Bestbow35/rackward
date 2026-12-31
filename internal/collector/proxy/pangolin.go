package proxy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

// Pangolin reads the public resources of one organisation of a Pangolin server
// (decision 0158): each name or port it publishes, the target behind it, and
// what a visitor must get past first. One GET, with a key that may only list.
type Pangolin struct {
	name, base, orgID string
	hc                *http.Client
}

// FileResources is every page of GET /v1/org/<org>/resources in one list.
const FileResources = "resources.json"

const (
	pangolinPage     = 200
	pangolinMaxPages = 25
)

// PangolinResource is one public resource. On SQLite, its usual database, Pangolin sends some yes/no fields as 1 and 0.
type PangolinResource struct {
	ID         int       `json:"resourceId"`
	Name       string    `json:"name" scrub:"name"`
	Mode       string    `json:"mode,omitempty"`     // http | tcp | udp | ssh | rdp | vnc | inference
	HTTP       *flexBool `json:"http,omitempty"`     // older versions, instead of mode
	Protocol   string    `json:"protocol,omitempty"` // older versions, with http false: tcp | udp
	SSL        flexBool  `json:"ssl,omitempty"`
	FullDomain string    `json:"fullDomain,omitempty" scrub:"host"`
	Wildcard   flexBool  `json:"wildcard,omitempty"`
	ProxyPort  int       `json:"proxyPort,omitempty"`
	Enabled    *flexBool `json:"enabled,omitempty"`

	// What protects it. The IDs only say that there is one.
	SSO          flexBool `json:"sso,omitempty"`
	Whitelist    flexBool `json:"whitelist,omitempty"`
	MTLS         flexBool `json:"mtls,omitempty"`
	PasswordID   *int     `json:"passwordId,omitempty"`
	PincodeID    *int     `json:"pincodeId,omitempty"`
	HeaderAuthID *int     `json:"headerAuthId,omitempty"`

	Targets []PangolinTarget `json:"targets"`
}

// PangolinTarget is where a resource leads: an address as the site sees it.
type PangolinTarget struct {
	IP       string    `json:"ip" scrub:"host"`
	Port     int       `json:"port"`
	Enabled  *flexBool `json:"enabled,omitempty"`
	SiteName string    `json:"siteName,omitempty" scrub:"name"`
}

// PangolinWireType returns the wire type of a raw file.
func PangolinWireType(file string) any {
	if path.Base(file) == FileResources {
		return &[]PangolinResource{}
	}
	return nil
}

// NewPangolin builds a Pangolin collector.
func NewPangolin(c config.Pangolin, log *slog.Logger) (collector.Collector, error) {
	u, err := url.Parse(strings.TrimRight(c.URL, "/"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("url must be http(s)://host[:port], got %q", c.URL)
	}
	key := c.APIKey
	hc, err := httpx.New(httpx.Options{Collector: c.Name, Insecure: c.Insecure, CAFile: c.CAFile, CertSHA256: c.CertSHA256, Log: log,
		Timeout: 15 * time.Second, Auth: func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+key) }})
	if err != nil {
		return nil, err
	}
	// The documentation gives the address with its /v1.
	return &Pangolin{name: c.Name, base: strings.TrimSuffix(u.String(), "/v1"), orgID: strings.TrimSpace(c.OrgID), hc: hc}, nil
}

// Name implements collector.Collector.
func (p *Pangolin) Name() string { return p.name }

// Kind implements collector.Collector.
func (p *Pangolin) Kind() string { return KindPangolin }

// Collect implements collector.Collector.
func (p *Pangolin) Collect(ctx context.Context) (*collector.Snapshot, error) {
	raw, err := p.Fetch(ctx)
	if err != nil {
		return nil, err
	}
	return p.Parse(raw)
}

// Parse implements collector.Fetcher.
func (p *Pangolin) Parse(raw collector.Raw) (*collector.Snapshot, error) {
	return ParsePangolin(p.name, raw)
}

// Fetch lists the resources, page by page. Older versions know no pages and
// answer with all of them each time: a page without a new one is the end.
func (p *Pangolin) Fetch(ctx context.Context) (collector.Raw, error) {
	all := []PangolinResource{}
	seen := map[int]bool{}
	for page := 1; page <= pangolinMaxPages; page++ {
		body, err := httpx.Get(ctx, p.hc, fmt.Sprintf("%s/v1/org/%s/resources?pageSize=%d&page=%d", p.base, url.PathEscape(p.orgID), pangolinPage, page))
		if err != nil {
			return nil, explainPangolin(err)
		}
		var a struct {
			Data *struct {
				Resources  []PangolinResource `json:"resources"`
				Pagination struct {
					Total int `json:"total"`
				} `json:"pagination"`
			} `json:"data"`
		}
		err = json.Unmarshal(body, &a)
		var te *json.UnmarshalTypeError
		if errors.As(err, &te) && te.Field != "" {
			return nil, fmt.Errorf("pangolin: its list of resources has a form Rackward doesn't know (%s is a %s)", te.Field, te.Value)
		}
		if err != nil || a.Data == nil {
			return nil, errors.New("pangolin: this isn't the integration API: use its own address (api.<your domain>, or port 3003), not the dashboard's")
		}
		added := false
		for _, r := range a.Data.Resources {
			if !seen[r.ID] {
				seen[r.ID], added = true, true
				all = append(all, r)
			}
		}
		if !added || len(all) >= a.Data.Pagination.Total {
			break
		}
	}
	b, err := json.Marshal(all)
	if err != nil {
		return nil, err
	}
	return collector.Raw{FileResources: b}, nil
}

func explainPangolin(err error) error {
	var se *httpx.StatusError
	if errors.As(err, &se) {
		switch se.Code {
		case http.StatusUnauthorized:
			return fmt.Errorf("pangolin: %w (check the API key)", err)
		case http.StatusForbidden:
			return fmt.Errorf("pangolin: %w (the key needs the List Resources permission, and must belong to this organization)", err)
		case http.StatusNotFound:
			return fmt.Errorf("pangolin: %w (check the address and the organization ID)", err)
		}
	}
	return fmt.Errorf("pangolin: %w", err)
}

// ParsePangolin turns public resources into routes, one per target.
func ParsePangolin(name string, raw collector.Raw) (*collector.Snapshot, error) {
	snap := collector.NewSnapshot(name, KindPangolin)
	var list []PangolinResource
	b, ok := raw[FileResources]
	if !ok {
		return nil, fmt.Errorf("pangolin: %s missing", FileResources)
	}
	if err := json.Unmarshal(b, &list); err != nil {
		return nil, fmt.Errorf("pangolin: %s: %w", FileResources, err)
	}
	blind := 0
	for _, r := range list {
		rt := model.Route{Proxy: KindPangolin, TLS: bool(r.SSL), Enabled: r.Enabled == nil || bool(*r.Enabled), Source: snap.Collector}
		switch mode := r.mode(); mode {
		case "tcp", "udp":
			if r.ProxyPort <= 0 {
				continue
			}
			// A plain port: Pangolin passes everything on and asks nobody anything.
			rt.Port, rt.Protocol, rt.TLS, rt.Login = r.ProxyPort, mode, false, model.LoginNone
		default:
			if r.FullDomain == "" {
				continue // no name yet
			}
			rt.Host, rt.Login = strings.ToLower(r.FullDomain), r.login()
			if bool(r.Wildcard) && !strings.HasPrefix(rt.Host, "*.") {
				rt.Host = "*." + rt.Host
			}
		}
		n := 0
		for _, t := range r.Targets {
			if t.IP == "" || t.Port <= 0 || (t.Enabled != nil && !bool(*t.Enabled)) {
				continue
			}
			x := rt
			x.Name = t.SiteName
			// The list doesn't say whether the target speaks HTTP or HTTPS, so neither does the route.
			x.Backend = net.JoinHostPort(strings.Trim(t.IP, "[]"), strconv.Itoa(t.Port))
			snap.Routes = append(snap.Routes, x)
			n++
		}
		if n == 0 {
			if r.Targets == nil {
				blind++
			}
			snap.Routes = append(snap.Routes, rt)
		}
	}
	if blind > 0 {
		snap.Warnf("this Pangolin doesn't say where its names lead: update it to see that")
	}
	snap.Sort()
	return snap, nil
}

func (r *PangolinResource) mode() string {
	switch {
	case r.Mode != "":
		return r.Mode
	case r.HTTP != nil && !bool(*r.HTTP):
		return r.Protocol
	}
	return "http"
}

// login is what a visitor must get past before the app behind the name answers. Any one of a resource's sign-ins opens it; a
// client certificate comes on top.
func (r *PangolinResource) login() string {
	var ways []string
	for _, x := range []struct {
		on   bool
		what string
	}{{bool(r.SSO), "a Pangolin sign-in"}, {bool(r.Whitelist), "a code by e-mail"}, {r.PincodeID != nil, "a PIN"}, {r.PasswordID != nil, "a password"},
		{r.HeaderAuthID != nil, "a username and password"}} {
		if x.on {
			ways = append(ways, x.what)
		}
	}
	s := strings.Join(ways, " or ")
	if r.MTLS {
		if s != "" {
			s += ", and "
		}
		s += "a client certificate"
	}
	if s == "" {
		return model.LoginNone
	}
	return s
}
