package docker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/config"
)

// DockhandEnv is one entry of GET /api/environments.
type DockhandEnv struct {
	ID             int    `json:"id"`
	Name           string `json:"name" scrub:"name"`
	ConnectionType string `json:"connectionType,omitempty"` // socket | direct | hawser-standard | hawser-edge
	Host           string `json:"host,omitempty"`
}

// DockhandHost is GET /api/host?env=<id>.
type DockhandHost struct {
	HostName  string `json:"hostname,omitempty" scrub:"name"` // the Docker host's
	IPAddress string `json:"ipAddress,omitempty"`             // of the local one only when Dockhand was told (DOCKHAND_HOST_IP)
	Platform  string `json:"platform,omitempty"`              // its system; "linux" for the local one
	// Containers is how many there are, stopped ones too. 0 also when Docker didn't say.
	Containers *int `json:"dockerContainers,omitempty"`
}

// DockhandContainer is one entry of GET /api/containers?env=<id>.
type DockhandContainer struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Image    string `json:"image"`
	ImageID  string `json:"imageId,omitempty"`
	State    string `json:"state"`
	Status   string `json:"status,omitempty"`
	Health   string `json:"health,omitempty"` // healthy | unhealthy | starting: also where the status line doesn't say (Podman)
	Ports    []Port `json:"ports,omitempty"`
	Networks map[string]struct {
		IPAddress string `json:"ipAddress,omitempty"`
	} `json:"networks,omitempty"`
	// Labels keeps only homepage.* labels without a credential (HomeLabels).
	Labels HomeLabels `json:"labels,omitempty" scrub:"label"`
}

// DockhandImage is one entry of GET /api/images?env=<id>.
type DockhandImage struct {
	ID          string   `json:"id"`
	RepoTags    []string `json:"repoTags,omitempty"`
	RepoDigests []string `json:"repoDigests,omitempty"`
}

// NewDockhand builds the collector from its config entry. A Dockhand without a login needs no token.
func NewDockhand(c config.DockerManager, log *slog.Logger) (collector.Collector, error) {
	token := c.APIKey
	return newManager(KindDockhand, c, log, httpx.Options{Auth: func(r *http.Request) {
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
	}}, readDockhand)
}

// dockhandGet is a GET that notices Dockhand's way of saying it can't reach a Docker: an empty list and a header.
func (m *manager) dockhandGet(ctx context.Context, path string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.base+path, nil)
	if err != nil {
		return nil, err
	}
	body, hdr, err := httpx.Do(m.hc, req)
	if err == nil && hdr.Get("X-Dockhand-Env-Error") != "" {
		return nil, errors.New("Dockhand can't reach its Docker") //nolint:staticcheck // a name
	}
	return body, err
}

func readDockhand(ctx context.Context, m *manager, raw collector.Raw) ([]string, error) {
	body, err := m.dockhandGet(ctx, "/api/environments")
	if err == nil {
		body, err = prune(m.kind, FileManagerEnvs, body)
	}
	if err != nil {
		var se *httpx.StatusError
		if errors.As(err, &se) && (se.Code == http.StatusUnauthorized || se.Code == http.StatusForbidden) {
			return nil, fmt.Errorf("environments: %w (check the API token)", err)
		}
		return nil, fmt.Errorf("environments: %w", err)
	}
	raw[FileManagerEnvs] = body
	var envs []DockhandEnv
	if err := json.Unmarshal(body, &envs); err != nil {
		return nil, err
	}
	var missing []string
	for _, e := range envs {
		id := strconv.Itoa(e.ID)
		get := func(path string) func(context.Context) ([]byte, error) {
			return func(ctx context.Context) ([]byte, error) { return m.dockhandGet(ctx, path+"?env="+id) }
		}
		x, ok, err := m.readEnv(ctx, envRead{id: id, label: "environment " + e.Name, parts: []envPart{
			{file: FileContainers, name: "containers", required: true, get: get("/api/containers")},
			{file: FileInfo, name: "host info", get: get("/api/host")},
			{file: FileImages, name: "images (digests)", get: get("/api/images")},
			{file: FileNetworks, name: "networks (macvlan/ipvlan addresses)", get: get("/api/networks")},
		}}, raw)
		if err != nil {
			return nil, err
		}
		missing = append(missing, x...)
		if ok {
			var h DockhandHost
			_ = json.Unmarshal(raw[managerDir(id)+FileInfo], &h)
			setHost(raw, managerDir(id), []string{m.dockhandHost(&e, &h)})
		}
	}
	return missing, nil
}

// dockhandHost is where an environment's Docker runs. An edge agent calls Dockhand: only its host name is known.
func (m *manager) dockhandHost(e *DockhandEnv, h *DockhandHost) string {
	local := e.ConnectionType == "" || e.ConnectionType == "socket"
	if x := remoteHost(e.Host); x != "" && e.ConnectionType != "hawser-edge" {
		return x
	}
	if !local {
		return ""
	}
	if x := remoteHost(h.IPAddress); x != "" {
		return x
	}
	return m.host
}

func dockhandEnvs(raw collector.Raw) ([]envFiles, error) {
	var envs []DockhandEnv
	if err := unmarshal(raw, FileManagerEnvs, &envs, true); err != nil {
		return nil, err
	}
	var out []envFiles
	for _, e := range envs {
		dir := managerDir(strconv.Itoa(e.ID))
		if _, ok := raw[dir+FileContainers]; !ok {
			out = append(out, envFiles{id: strconv.Itoa(e.ID), unread: true}) // listed in _missing.txt
			continue
		}
		var h DockhandHost
		var cts []DockhandContainer
		var imgs []DockhandImage
		var nets []ManagerNetwork
		if err := errors.Join(unmarshal(raw, dir+FileInfo, &h, false), unmarshal(raw, dir+FileContainers, &cts, true),
			unmarshal(raw, dir+FileImages, &imgs, false), unmarshal(raw, dir+FileNetworks, &nets, false)); err != nil {
			return nil, err
		}
		f := envFiles{id: strconv.Itoa(e.ID), name: e.Name, nets: toNetworks(nets), info: Info{Name: h.HostName, OperatingSystem: h.Platform}}
		f.whole = wholeCount(h.Containers, len(cts)) && len(cts) > 0
		if h.HostName == "unknown" {
			f.info.Name = ""
		}
		if h.Platform == "linux" || h.Platform == "unknown" {
			f.info.OperatingSystem = ""
		}
		for _, c := range cts {
			d := Container{ID: c.ID, Names: []string{c.Name}, Image: c.Image, ImageID: c.ImageID, State: c.State, Status: c.Status,
				Ports: c.Ports, Labels: c.Labels}
			if _, _, said := healthOf(c.Status); !said && c.Health != "" {
				d.Status += map[string]string{"healthy": " (healthy)", "unhealthy": " (unhealthy)", "starting": " (health: starting)"}[strings.ToLower(c.Health)]
			}
			nets := map[string]Endpoint{}
			for n, x := range c.Networks {
				nets[n] = Endpoint{IPAddress: x.IPAddress}
			}
			if _, ok := c.Networks["host"]; ok {
				d.setMode("host")
			}
			d.setNetworks(nets)
			f.cts = append(f.cts, d)
		}
		for _, im := range imgs {
			f.imgs = append(f.imgs, Image{ID: im.ID, RepoTags: im.RepoTags, RepoDigests: im.RepoDigests})
		}
		out = append(out, f)
	}
	return out, nil
}
