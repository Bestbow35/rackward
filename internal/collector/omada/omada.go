// Package omada reads one site of a TP-Link Omada controller through its
// official Open API, with a client that has the Viewer role (decision 0175).
// GET only, apart from the POST that asks for an access token. See README.md.
package omada

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/safe"
)

// Kind is the collector type name.
const Kind = "omada"

func init() {
	collector.RegisterParser(Kind, Parse)
	collector.Register(Kind, func(cfg *config.Config, log *slog.Logger) ([]collector.Collector, error) {
		var out []collector.Collector
		for _, c := range cfg.Collectors.Omada {
			if !c.Enabled {
				continue
			}
			x, err := New(c, log)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", c.Name, err)
			}
			out = append(out, x)
		}
		return out, nil
	})
}

// Raw file names: the answers' data, re-encoded through the wire types.
const (
	FileInfo       = "info.json"
	FileSite       = "site.json"
	FileDevices    = "devices.json"
	FilePorts      = "switch-ports.json"
	FileClients    = "clients.json"
	FileTopology   = "topology.json"
	FileNetworks   = "networks.json"
	FileProfiles   = "port-profiles.json"
	FileForwards   = "forwards.json"
	FileVPNServers = "vpn-servers.json"
	FileVPNSites   = "vpn-sites.json"
	FileWireGuard  = "wireguard.json"
	FileUPnP       = "upnp.json"
	FileWAN        = "gateway/ports.json"
	FileLeases     = "gateway/leases.json"
	FileMissing    = "_missing.txt" // parts that weren't read, one per line: "<part>: <why>"

	dirLLDP   = "lldp/"   // + switch MAC.json
	dirRadios = "radios/" // + access point MAC.json
)

const (
	tokenPath = "/openapi/authorize/token"
	pageSize  = 1000
	pageSmall = 100 // what the gateway's lists and the port profiles allow
	maxPages  = 50
	perDevice = 4 // reads at a time of the lists each device has of its own
)

// Collector reads one site.
type Collector struct {
	cfg  config.Omada
	log  *slog.Logger
	hc   *http.Client
	base string

	mu    sync.Mutex
	token string
	until time.Time
}

// New builds a collector from its config entry.
func New(c config.Omada, log *slog.Logger) (*Collector, error) {
	if log == nil {
		log = slog.Default()
	}
	hc, err := httpx.New(httpx.Options{
		Collector:  c.Name,
		Insecure:   c.Insecure,
		CAFile:     c.CAFile,
		CertSHA256: c.CertSHA256,
		Log:        log,
		Timeout:    20 * time.Second,
		AllowWrite: []string{"POST " + tokenPath},
	})
	if err != nil {
		return nil, err
	}
	return &Collector{cfg: c, log: log, hc: hc, base: strings.TrimRight(c.URL, "/")}, nil
}

// Name implements collector.Collector.
func (c *Collector) Name() string { return c.cfg.Name }

// Kind implements collector.Collector.
func (c *Collector) Kind() string { return Kind }

// Collect implements collector.Collector.
func (c *Collector) Collect(ctx context.Context) (*collector.Snapshot, error) {
	raw, err := c.Fetch(ctx)
	if err != nil {
		return nil, err
	}
	return c.Parse(raw)
}

// Parse implements collector.Fetcher.
func (c *Collector) Parse(raw collector.Raw) (*collector.Snapshot, error) {
	return Parse(c.cfg.Name, raw)
}

// apiError is a refusal by the controller: HTTP 200 with an errorCode.
type apiError struct {
	path string
	code int
	msg  string
}

func (e *apiError) Error() string {
	return fmt.Sprintf("GET %s: the controller refused it: %s (%d)", e.path, strings.TrimSuffix(e.msg, "."), e.code)
}

// staleToken: the codes for an access token that expired or isn't known any more.
func (e *apiError) staleToken() bool { return e.code == -44112 || e.code == -44113 }

// fetch is one run: what was read so far and what wasn't.
type fetch struct {
	c       *Collector
	id      string // the controller's omadacId
	site    string // "/sites/<siteId>"
	mu      sync.Mutex
	raw     collector.Raw
	missing []string
}

// Fetch implements collector.Fetcher.
func (c *Collector) Fetch(ctx context.Context) (collector.Raw, error) {
	b, err := httpx.Get(ctx, c.hc, c.base+"/api/info")
	if err != nil {
		return nil, fmt.Errorf("omada: %w", err)
	}
	var a answer
	var info Info
	if json.Unmarshal(b, &a) != nil || json.Unmarshal(a.Result, &info) != nil || info.OmadacID == "" {
		return nil, errors.New("omada: this address doesn't answer as an Omada controller (/api/info): is it the controller, with its port (8043, or 443 on an OC200 or OC300)?")
	}
	f := &fetch{c: c, id: info.OmadacID, raw: collector.Raw{}}
	if err := f.keep(FileInfo, info); err != nil {
		return nil, err
	}
	site, err := f.findSite(ctx)
	if err != nil {
		return nil, err
	}
	f.site = "/sites/" + url.PathEscape(site.ID)
	if err := f.keep(FileSite, site); err != nil {
		return nil, err
	}
	devs, err := list[Device](ctx, f, "v1", "/devices", pageSize)
	if err != nil {
		return nil, fmt.Errorf("omada devices: %w", err)
	}
	if err := f.keep(FileDevices, devs); err != nil {
		return nil, err
	}
	if err := f.rest(ctx, devs); err != nil {
		return nil, err
	}
	if len(f.missing) > 0 {
		slices.Sort(f.missing)
		f.raw[FileMissing] = []byte(strings.Join(f.missing, "\n") + "\n")
	}
	return f.raw, nil
}

// findSite is the configured site, else the controller's only or first one.
func (f *fetch) findSite(ctx context.Context) (Site, error) {
	sites, err := list[Site](ctx, f, "v1", "", pageSize)
	if err != nil {
		return Site{}, fmt.Errorf("omada sites: %w", err)
	}
	if len(sites) == 0 {
		return Site{}, errors.New("omada: the client sees no site: give it the site under Settings → Platform Integration → Open API")
	}
	want := strings.TrimSpace(f.c.cfg.Site)
	if want == "" {
		for _, s := range sites {
			if s.Primary {
				return s, nil
			}
		}
		return sites[0], nil
	}
	names := make([]string, 0, len(sites))
	for _, s := range sites {
		if strings.EqualFold(s.Name, want) || s.ID == want {
			return s, nil
		}
		names = append(names, s.Name)
	}
	return Site{}, fmt.Errorf("omada: no site %q: the client sees %s", want, strings.Join(names, ", "))
}

// rest reads everything beside the device list. Only the clients are needed
// for a scan; any other part that is refused (a controller too old for it, a
// role without it, no gateway) is listed as missing.
func (f *fetch) rest(ctx context.Context, devs []Device) error {
	type job struct {
		what, file string
		need       bool
		read       func() (any, error)
	}
	all := func(what, file, ver, path string, size int, read func(context.Context, *fetch, string, string, int) (any, error)) job {
		return job{what: what, file: file, read: func() (any, error) { return read(ctx, f, ver, path, size) }}
	}
	clients := all("clients", FileClients, "v1", "/clients", pageSize, anyList[Client])
	clients.need = true
	jobs := []job{
		clients,
		all("cabling", FileTopology, "v3", "/topology?filters.deviceStatus=0", 0, anyOne[Topology]),
		all("networks", FileNetworks, "v3", "/lan-networks", pageSize, anyList[Network]),
		all("port profiles", FileProfiles, "v1", "/lan-profiles", pageSmall, anyList[Profile]),
	}
	gateway := false
	switches := false
	for _, d := range devs {
		if !d.adopted() || !d.up() {
			continue
		}
		mac := omadaMAC(d.MAC)
		if mac == "" {
			continue
		}
		at, name := url.PathEscape(mac), strings.ReplaceAll(model.MustMAC(d.MAC), ":", "")+".json"
		who := cmp.Or(d.Name, mac)
		switch d.kind() {
		case model.KindSwitch:
			switches = true
			jobs = append(jobs, all("LLDP neighbours of "+who, dirLLDP+name, "v1", "/switches/"+at+"/lldp-neighbors", pageSize, anyList[Neighbor]))
		case model.KindAP:
			jobs = append(jobs, all("radios of "+who, dirRadios+name, "v1", "/aps/"+at+"/radios", 0, anyOne[Radios]))
		case model.KindRouter:
			if gateway {
				continue // a site has one gateway; the second of a pair is its standby
			}
			gateway = true
			jobs = append(jobs,
				all("gateway ports", FileWAN, "v1", "/gateways/"+at+"/wan-status", 0, anyOne[[]GatewayPort]),
				all("leases", FileLeases, "v1", "/gateways/"+at+"/dhcp/user-list", pageSmall, anyList[Lease]))
		}
	}
	if switches {
		jobs = append(jobs, all("switch ports", FilePorts, "v1", "/switches/ports/overview", pageSize, anyList[SwitchPort]))
	}
	if gateway {
		jobs = append(jobs,
			all("forwards", FileForwards, "v1", "/nat/port-forwardings", pageSize, anyList[Forward]),
			all("vpn: servers", FileVPNServers, "v2", "/vpn/client-to-site-vpn-servers", pageSize, anyList[VPN]),
			all("vpn: site to site", FileVPNSites, "v2", "/vpn/site-to-site-vpns", pageSize, anyList[VPN]),
			all("vpn: wireguard", FileWireGuard, "v1", "/vpn/wireguards", pageSize, anyList[WireGuard]),
			all("upnp", FileUPnP, "v1", "/upnp", 0, anyOne[UPnP]))
	}

	var wg safe.Group
	slots := make(chan struct{}, perDevice)
	var failed error // of a part the scan needs
	for _, j := range jobs {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			v, err := j.read()
			if err == nil {
				err = f.keep(j.file, v)
			}
			if err == nil {
				return
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			if j.need {
				failed = fmt.Errorf("omada %s: %w", j.what, err)
				return
			}
			f.missing = append(f.missing, j.what+": "+oneLine(err))
		})
	}
	wg.Wait()
	if ctx.Err() != nil {
		return fmt.Errorf("omada: %w", ctx.Err()) // half a read isn't an answer
	}
	return failed
}

func oneLine(err error) string { return strings.Join(strings.Fields(err.Error()), " ") }

// keep stores an answer as its wire type encodes it.
func (f *fetch) keep(file string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.raw[file] = b
	return nil
}

func anyList[T any](ctx context.Context, f *fetch, ver, path string, size int) (any, error) {
	return list[T](ctx, f, ver, path, size)
}

func anyOne[T any](ctx context.Context, f *fetch, ver, path string, _ int) (any, error) {
	var v T
	b, err := f.get(ctx, ver, path)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return v, nil
}

// list reads every page of a list. path "" is the list of sites.
func list[T any](ctx context.Context, f *fetch, ver, path string, size int) ([]T, error) {
	out := []T{}
	for n := 1; n <= maxPages; n++ {
		b, err := f.get(ctx, ver, fmt.Sprintf("%s?page=%d&pageSize=%d", path, n, size))
		if err != nil {
			return nil, err
		}
		var p page
		if err := json.Unmarshal(b, &p); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		for _, d := range p.Data {
			var v T
			if err := json.Unmarshal(d, &v); err != nil {
				return nil, fmt.Errorf("%s: %w", path, err)
			}
			out = append(out, v)
		}
		if len(p.Data) < size || len(out) >= p.TotalRows {
			return out, nil
		}
	}
	return out, nil
}

// get reads one address of the Open API; path is below the site ("" before
// one is chosen). An expired token is asked for again, once.
func (f *fetch) get(ctx context.Context, ver, path string) (json.RawMessage, error) {
	at := "/openapi/" + ver + "/" + url.PathEscape(f.id) + cmp.Or(f.site, "/sites") + path
	for try := 0; ; try++ {
		tok, err := f.c.access(ctx, f.id)
		if err != nil {
			return nil, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.c.base+at, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "AccessToken="+tok)
		b, _, err := httpx.Do(f.c.hc, req)
		if err == nil {
			var a answer
			if jerr := json.Unmarshal(b, &a); jerr != nil {
				return nil, fmt.Errorf("GET %s: not the Open API's answer: %w", req.URL.Path, jerr)
			}
			if a.ErrorCode == 0 {
				return a.Result, nil
			}
			err = &apiError{path: req.URL.Path, code: a.ErrorCode, msg: a.Msg}
		}
		var ae *apiError
		var se *httpx.StatusError
		stale := errors.As(err, &ae) && ae.staleToken() || errors.As(err, &se) && se.Code == http.StatusUnauthorized
		if !stale || try > 0 {
			return nil, err
		}
		f.c.forget(tok)
	}
}

// access is the access token: kept for as long as the controller says, so a
// scan every few minutes doesn't sign in each time.
func (c *Collector) access(ctx context.Context, omadacID string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token != "" && time.Now().Before(c.until) {
		return c.token, nil
	}
	body, err := json.Marshal(map[string]string{"omadacId": omadacID, "client_id": c.cfg.ClientID, "client_secret": c.cfg.ClientSecret})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+tokenPath+"?grant_type=client_credentials", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	b, _, err := httpx.Do(c.hc, req)
	if err != nil {
		return "", fmt.Errorf("omada sign-in: %w", err)
	}
	var a answer
	var t struct {
		AccessToken string `json:"accessToken"`
		ExpiresIn   int    `json:"expiresIn"`
	}
	if err := json.Unmarshal(b, &a); err != nil {
		return "", errors.New("omada sign-in: not the Open API's answer: the controller needs version 5.15 or newer")
	}
	if a.ErrorCode != 0 {
		return "", fmt.Errorf("omada sign-in refused: %s (%d): check the client ID and secret, that the credential hasn't run out, and that its mode is Client", strings.TrimSuffix(a.Msg, "."), a.ErrorCode)
	}
	if err := json.Unmarshal(a.Result, &t); err != nil || t.AccessToken == "" {
		return "", errors.New("omada sign-in: the controller gave no access token")
	}
	c.token = t.AccessToken
	c.until = time.Now().Add(time.Duration(t.ExpiresIn)*time.Second - time.Minute)
	return c.token, nil
}

// forget drops a token the controller no longer takes.
func (c *Collector) forget(tok string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token == tok {
		c.token = ""
	}
}

// omadaMAC writes a MAC the way the controller's addresses want it: AA-BB-CC-DD-EE-FF.
func omadaMAC(s string) string {
	return strings.ToUpper(strings.ReplaceAll(model.MustMAC(s), ":", "-"))
}
