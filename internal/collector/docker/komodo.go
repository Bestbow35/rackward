package docker

import (
	"bytes"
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
	"github.com/Bestbow35/rackward/internal/model"
)

// Komodo reads every server a Komodo Core looks after. Its API takes a POST per
// read, at /read/<name>; changes have paths of their own (/write, /execute). Only
// the calls below can leave Rackward.
var komodoCalls = []string{"GetVersion", "ListServers", "GetSystemInformation", "ListContainers", "ListImages",
	"ListDockerContainers", "ListDockerImages"} // the last two: before 2.3

// KomodoServer is one entry of ListServers.
type KomodoServer struct {
	ID       string `json:"id"`
	Name     string `json:"name" scrub:"name"`
	Template bool   `json:"template,omitempty"`
	Info     struct {
		State    string `json:"state"`                      // Ok | NotOk | Disabled
		Address  string `json:"address,omitempty"`          // where Core reaches its Periphery; empty when Periphery calls Core
		External string `json:"external_address,omitempty"` // the address the user set for links
		// Err is set when Docker there doesn't list its containers although the server is up (2.x); only that it is there is kept.
		Err komodoErr `json:"err,omitempty"`
	} `json:"info"`
}

// komodoErr is "an error was given": its text may hold addresses and paths.
type komodoErr bool

// UnmarshalJSON implements json.Unmarshaler.
func (e *komodoErr) UnmarshalJSON(b []byte) error {
	s := string(bytes.TrimSpace(b))
	*e = komodoErr(s != "null" && s != "false")
	return nil
}

// off: nothing is read from it, and nothing is missed.
func (s *KomodoServer) off() bool {
	return s.Template || s.Info.State == "Disabled" || !envID.MatchString(s.ID)
}

// KomodoSystem is GetSystemInformation.
type KomodoSystem struct {
	OS       string `json:"os,omitempty"`
	HostName string `json:"host_name,omitempty" scrub:"name"`
}

// KomodoContainer is one entry of ListContainers. Its labels are never in the list.
type KomodoContainer struct {
	ID          string `json:"id,omitempty"`
	Name        string `json:"name"`
	Image       string `json:"image,omitempty"`
	ImageID     string `json:"image_id,omitempty"`
	State       string `json:"state"`
	Status      string `json:"status,omitempty"`
	NetworkMode string `json:"network_mode,omitempty"`
	Ports       []Port `json:"ports,omitempty"`
}

// KomodoImage is one entry of ListImages. Older versions send no tags and digests, only the first tag as name.
type KomodoImage struct {
	ID      string   `json:"id"`
	Name    string   `json:"name,omitempty"`
	Tags    []string `json:"tags,omitempty"`
	Digests []string `json:"digests,omitempty"`
}

// NewKomodo builds the collector from its config entry.
func NewKomodo(c config.DockerManager, log *slog.Logger) (collector.Collector, error) {
	allow := make([]string, 0, len(komodoCalls))
	for _, n := range komodoCalls {
		allow = append(allow, "POST /read/"+n)
	}
	key, secret := c.APIKey, c.APISecret
	return newManager(KindKomodo, c, log, httpx.Options{AllowWrite: allow, Auth: func(r *http.Request) {
		r.Header.Set("X-Api-Key", key)
		r.Header.Set("X-Api-Secret", secret)
	}}, readKomodo)
}

func (m *manager) komodo(ctx context.Context, call string, params any) ([]byte, error) {
	b, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.base+"/read/"+call, bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	body, _, err := httpx.Do(m.hc, req)
	return body, err
}

func readKomodo(ctx context.Context, m *manager, raw collector.Raw) ([]string, error) {
	body, err := m.komodo(ctx, "ListServers", struct{}{})
	if err == nil {
		body, err = prune(m.kind, FileManagerEnvs, body)
	}
	if err != nil {
		var se *httpx.StatusError
		if errors.As(err, &se) && (se.Code == http.StatusUnauthorized || se.Code == http.StatusForbidden) {
			return nil, fmt.Errorf("servers: %w (check the API key and secret)", err)
		}
		return nil, fmt.Errorf("servers: %w", err)
	}
	raw[FileManagerEnvs] = body
	var servers []KomodoServer
	if err := json.Unmarshal(body, &servers); err != nil {
		return nil, err
	}
	if len(servers) == 0 {
		return []string{"no servers: give Rackward's user the Read level on them in Komodo"}, nil
	}
	containers, images := "ListContainers", "ListImages"
	if old, err := m.komodoBefore23(ctx); err != nil {
		return nil, fmt.Errorf("version: %w", err)
	} else if old {
		containers, images = "ListDockerContainers", "ListDockerImages"
	}
	var missing []string
	for _, s := range servers {
		if s.off() {
			continue
		}
		label := "server " + s.Name
		if s.Info.State != "Ok" {
			missing = append(missing, label+": Komodo can't reach it")
			continue
		}
		if s.Info.Err {
			missing = append(missing, label+": its Docker doesn't answer Komodo")
			continue
		}
		arg := map[string]string{"server": s.ID}
		get := func(call string) func(context.Context) ([]byte, error) {
			return func(ctx context.Context) ([]byte, error) { return m.komodo(ctx, call, arg) }
		}
		x, ok, err := m.readEnv(ctx, envRead{id: s.ID, label: label, parts: []envPart{
			{file: FileContainers, name: "containers", required: true, get: get(containers)},
			{file: FileInfo, name: "system information", get: get("GetSystemInformation")},
			{file: FileImages, name: "images (digests)", get: get(images)},
		}}, raw)
		if err != nil {
			return nil, err
		}
		missing = append(missing, x...)
		if ok {
			setHost(raw, managerDir(s.ID), []string{m.komodoHost(&s, raw[managerDir(s.ID)+FileContainers])})
		}
	}
	return missing, nil
}

// komodoBefore23 reports a Komodo that still has the calls' old names.
func (m *manager) komodoBefore23(ctx context.Context) (bool, error) {
	body, err := m.komodo(ctx, "GetVersion", struct{}{})
	if err != nil {
		return false, err
	}
	var v struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(body, &v); err != nil {
		return false, fmt.Errorf("answer not understood: %w", err)
	}
	parts := strings.SplitN(strings.TrimPrefix(v.Version, "v"), ".", 3)
	if len(parts) < 2 {
		return false, nil
	}
	major, err1 := strconv.Atoi(parts[0])
	minor, err2 := strconv.Atoi(parts[1])
	return err1 == nil && err2 == nil && (major < 2 || major == 2 && minor < 3), nil
}

// komodoHost is where a server's Docker runs: the address the user gave it, or the one Core reaches its Periphery at. A
// Periphery Core reaches by a container's name runs beside Core, so on Komodo's own address. One that calls Core itself (how
// Komodo 2 is set up) has no address: it runs beside Core when Core's container is among its own.
func (m *manager) komodoHost(s *KomodoServer, containers []byte) string {
	for _, a := range []string{s.Info.External, s.Info.Address} {
		if h := remoteHost(a); h != "" {
			return h
		}
	}
	name := s.Info.Address
	if _, rest, ok := strings.Cut(name, "://"); ok {
		name = rest
	}
	name, _, _ = strings.Cut(name, "/")
	name, _, _ = strings.Cut(name, ":")
	if name == "localhost" || name == "host.docker.internal" || strings.HasPrefix(name, "127.") {
		return m.host
	}
	var cts []KomodoContainer
	_ = json.Unmarshal(containers, &cts)
	for _, c := range cts {
		if name == "" {
			if strings.HasSuffix(repoOf(c.Image), "komodo-core") && m.published(c.Ports) {
				return m.host
			}
			continue
		}
		// "periphery", or compose's "komodo-periphery-1".
		if c.Name == name || strings.Contains("-"+c.Name+"-", "-"+name+"-") {
			return m.host
		}
	}
	return ""
}

// komodoOS is a system as Docker names it: Komodo's agent on Linux sends "Linux (Debian GNU/Linux 13)".
func komodoOS(s string) string {
	if in, ok := strings.CutPrefix(s, "Linux ("); ok && strings.HasSuffix(in, ")") {
		return strings.TrimSuffix(in, ")")
	}
	return s
}

func komodoEnvs(raw collector.Raw) ([]envFiles, error) {
	var servers []KomodoServer
	if err := unmarshal(raw, FileManagerEnvs, &servers, true); err != nil {
		return nil, err
	}
	var out []envFiles
	for _, s := range servers {
		dir := managerDir(s.ID)
		if _, ok := raw[dir+FileContainers]; !ok {
			if !s.off() {
				out = append(out, envFiles{id: s.ID, unread: true}) // listed in _missing.txt
			}
			continue
		}
		var sys KomodoSystem
		var cts []KomodoContainer
		var imgs []KomodoImage
		if err := errors.Join(unmarshal(raw, dir+FileInfo, &sys, false), unmarshal(raw, dir+FileContainers, &cts, true),
			unmarshal(raw, dir+FileImages, &imgs, false)); err != nil {
			return nil, err
		}
		e := envFiles{id: s.ID, name: s.Name, info: Info{Name: sys.HostName, OperatingSystem: komodoOS(sys.OS)}}
		for _, c := range cts {
			d := Container{ID: c.ID, Names: []string{c.Name}, Image: c.Image, ImageID: c.ImageID, State: c.State, Status: c.Status, Ports: c.Ports}
			d.setMode(c.NetworkMode)
			e.cts = append(e.cts, d)
			// Komodo's agent usually runs in a container, and then describes that container: its ID as the name, its image's
			// system as the system.
			if sys.HostName != "" && strings.HasPrefix(c.ID, sys.HostName) {
				e.info.Name = ""
			}
			if strings.HasSuffix(repoOf(c.Image), "periphery") && containerStatus(c.State) == model.StatusUp {
				e.info.OperatingSystem = ""
			}
		}
		// Read on a server shows all its containers, stopped ones too. Before its first look at a server Komodo answers with none.
		e.whole = len(cts) > 0
		for _, im := range imgs {
			tags := im.Tags
			if len(tags) == 0 && im.Name != "" && !strings.HasPrefix(im.Name, "sha256:") {
				tags = []string{im.Name}
			}
			e.imgs = append(e.imgs, Image{ID: im.ID, RepoTags: tags, RepoDigests: im.Digests})
		}
		out = append(out, e)
	}
	return out, nil
}
