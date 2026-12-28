package docker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/config"
)

// Arcane 3 calls its environments agents (/api/agents); 1 and 2 have the same calls under /api/environments. GET only.
var arcanePaths = []string{"/api/agents", "/api/environments"}

// arcanePage is how many entries a list is asked for at a time, arcaneMaxPages where Rackward stops.
const (
	arcanePage     = 200
	arcaneMaxPages = 25
)

// arcaneLocal is the ID of the Docker that Arcane itself runs on.
const arcaneLocal = "0"

// ArcaneEnv is one entry of the environments.
type ArcaneEnv struct {
	ID      string `json:"id"`
	Name    string `json:"name" scrub:"name"`
	APIURL  string `json:"apiUrl,omitempty"`
	Status  string `json:"status,omitempty"` // online | offline | error | pending | ""
	Enabled bool   `json:"enabled"`
	// LocalDockerEnabled is false when Arcane doesn't use its own machine's Docker (3 and newer; only on ID 0).
	LocalDockerEnabled *bool `json:"localDockerEnabled,omitempty"`
}

// off: nothing is read from it, and nothing is missed.
func (e *ArcaneEnv) off() bool {
	return !e.Enabled || !envID.MatchString(e.ID) || (e.LocalDockerEnabled != nil && !*e.LocalDockerEnabled)
}

// ArcaneContainer is one container.
type ArcaneContainer struct {
	ID      string       `json:"id"`
	Names   []string     `json:"names"`
	Image   string       `json:"image"`
	ImageID string       `json:"imageId,omitempty"`
	State   string       `json:"state"`
	Status  string       `json:"status,omitempty"`
	Ports   []ArcanePort `json:"ports,omitempty"`
	// Labels keeps only homepage.* labels without a credential (HomeLabels).
	Labels     HomeLabels `json:"labels,omitempty" scrub:"label"`
	HostConfig struct {
		NetworkMode string `json:"networkMode,omitempty"`
	} `json:"hostConfig"`
	NetworkSettings struct {
		Networks map[string]ArcaneEndpoint `json:"networks,omitempty"`
	} `json:"networkSettings"`
}

// ArcanePort is one port of a container.
type ArcanePort struct {
	IP          string `json:"ip,omitempty"`
	PrivatePort int    `json:"privatePort"`
	PublicPort  int    `json:"publicPort,omitempty"`
	Type        string `json:"type"`
}

// ArcaneEndpoint is a container's place on one network.
type ArcaneEndpoint struct {
	NetworkID  string `json:"networkId,omitempty"`
	IPAddress  string `json:"ipAddress,omitempty"`
	MacAddress string `json:"macAddress,omitempty"`
}

// ArcaneImage is one image.
type ArcaneImage struct {
	ID          string   `json:"id"`
	RepoTags    []string `json:"repoTags,omitempty"`
	RepoDigests []string `json:"repoDigests,omitempty"`
}

// NewArcane builds the collector from its config entry.
func NewArcane(c config.DockerManager, log *slog.Logger) (collector.Collector, error) {
	key := c.APIKey
	return newManager(KindArcane, c, log, httpx.Options{Auth: func(r *http.Request) { r.Header.Set("X-API-Key", key) }}, readArcane)
}

// arcaneList reads a whole list, page by page.
func (m *manager) arcaneList(ctx context.Context, path, query string) ([]byte, error) {
	all := []json.RawMessage{}
	for page := range arcaneMaxPages {
		body, err := httpx.Get(ctx, m.hc, fmt.Sprintf("%s%s?limit=%d&start=%d%s", m.base, path, arcanePage, page*arcanePage, query))
		if err != nil {
			return nil, err
		}
		var a struct {
			Success    *bool             `json:"success"`
			Data       []json.RawMessage `json:"data"`
			Pagination struct {
				TotalItems int `json:"totalItems"`
			} `json:"pagination"`
		}
		if err := json.Unmarshal(body, &a); err != nil || a.Success == nil {
			return nil, errNotArcane
		}
		all = append(all, a.Data...)
		if len(a.Data) == 0 || len(all) >= a.Pagination.TotalItems {
			break
		}
	}
	return json.Marshal(all)
}

// errNotArcane: the web page answered instead of the API (a path this version doesn't have).
var errNotArcane = errors.New("this isn't Arcane's API")

func readArcane(ctx context.Context, m *manager, raw collector.Raw) ([]string, error) {
	var root string
	var body []byte
	var err error
	for _, root = range arcanePaths {
		body, err = m.arcaneList(ctx, root, "")
		var se *httpx.StatusError
		if !errors.Is(err, errNotArcane) && (!errors.As(err, &se) || se.Code != http.StatusNotFound) {
			break
		}
	}
	if err == nil {
		body, err = prune(m.kind, FileManagerEnvs, body)
	}
	if err != nil {
		var se *httpx.StatusError
		if errors.As(err, &se) && (se.Code == http.StatusUnauthorized || se.Code == http.StatusForbidden) {
			return nil, fmt.Errorf("environments: %w (check the API key, and that it may list environments)", err)
		}
		return nil, fmt.Errorf("environments: %w", err)
	}
	raw[FileManagerEnvs] = body
	var envs []ArcaneEnv
	if err := json.Unmarshal(body, &envs); err != nil {
		return nil, err
	}
	var missing []string
	for _, e := range envs {
		if e.off() {
			continue
		}
		label := "environment " + e.Name
		if e.Status != "" && e.Status != "online" {
			missing = append(missing, label+": "+e.Status+" in Arcane")
			continue
		}
		base := root + "/" + e.ID
		list := func(path, query string) func(context.Context) ([]byte, error) {
			return func(ctx context.Context) ([]byte, error) { return m.arcaneList(ctx, base+path, query) }
		}
		x, ok, err := m.readEnv(ctx, envRead{id: e.ID, label: label, parts: []envPart{
			{file: FileContainers, name: "containers", required: true, get: list("/containers", "&includeInternal=true&includeHidden=true")},
			{file: FileInfo, name: "host info (System: read)", get: func(ctx context.Context) ([]byte, error) {
				return httpx.Get(ctx, m.hc, m.base+base+"/system/docker/info")
			}},
			{file: FileImages, name: "images (Images: list)", get: list("/images", "")},
			{file: FileNetworks, name: "networks (Networks: list)", get: list("/networks", "")},
		}}, raw)
		if err != nil {
			return nil, err
		}
		missing = append(missing, x...)
		if !ok {
			continue
		}
		host := remoteHost(e.APIURL)
		if e.ID == arcaneLocal {
			host = m.host
		}
		dir := managerDir(e.ID)
		setHost(raw, dir, []string{host})
		var cts []ArcaneContainer
		_ = json.Unmarshal(raw[dir+FileContainers], &cts)
		note, err := m.ports.read(ctx, m.arcaneAsk(base), dir, "Images: read", arcaneContainers(cts), raw)
		if err != nil {
			return nil, err
		}
		if note != "" {
			missing = append(missing, label+": "+note)
		}
	}
	return missing, nil
}

// arcaneAsk asks an environment for the ports an image declares; of the answer nothing else is decoded.
func (m *manager) arcaneAsk(base string) askPorts {
	return func(ctx context.Context, id string) ([]int, error) {
		body, err := httpx.Get(ctx, m.hc, m.base+base+"/images/"+url.PathEscape(id))
		if err != nil {
			return nil, err
		}
		var a struct {
			Data struct {
				Config struct {
					ExposedPorts map[string]struct{} `json:"exposedPorts"`
				} `json:"config"`
			} `json:"data"`
		}
		if err := json.Unmarshal(body, &a); err != nil {
			return nil, err
		}
		return tcpPorts(a.Data.Config.ExposedPorts), nil
	}
}

func arcaneContainers(cts []ArcaneContainer) []Container {
	out := make([]Container, 0, len(cts))
	for _, c := range cts {
		d := Container{ID: c.ID, Names: c.Names, Image: c.Image, ImageID: c.ImageID, State: c.State, Status: c.Status, Labels: c.Labels}
		for _, p := range c.Ports {
			d.Ports = append(d.Ports, Port(p))
		}
		d.setMode(c.HostConfig.NetworkMode)
		nets := map[string]Endpoint{}
		for n, e := range c.NetworkSettings.Networks {
			nets[n] = Endpoint(e)
		}
		d.setNetworks(nets)
		out = append(out, d)
	}
	return out
}

func arcaneEnvs(raw collector.Raw) ([]envFiles, error) {
	var envs []ArcaneEnv
	if err := unmarshal(raw, FileManagerEnvs, &envs, true); err != nil {
		return nil, err
	}
	var out []envFiles
	for _, e := range envs {
		dir := managerDir(e.ID)
		if _, ok := raw[dir+FileContainers]; !ok {
			if !e.off() {
				out = append(out, envFiles{id: e.ID, unread: true}) // listed in _missing.txt
			}
			continue
		}
		f := envFiles{id: e.ID, name: e.Name}
		var cts []ArcaneContainer
		var imgs []ArcaneImage
		var nets []ManagerNetwork
		if err := errors.Join(unmarshal(raw, dir+FileInfo, &f.info, false), unmarshal(raw, dir+FileContainers, &cts, true),
			unmarshal(raw, dir+FileImages, &imgs, false), unmarshal(raw, dir+FileNetworks, &nets, false)); err != nil {
			return nil, err
		}
		f.cts, f.nets = arcaneContainers(cts), toNetworks(nets)
		f.whole = wholeCount(f.info.Containers, len(cts))
		for _, im := range imgs {
			f.imgs = append(f.imgs, Image{ID: im.ID, RepoTags: im.RepoTags, RepoDigests: im.RepoDigests})
		}
		out = append(out, f)
	}
	return out, nil
}
