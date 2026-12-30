package docker

import (
	"context"
	"encoding/json"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

const (
	engineDir    = "../../../testdata/docker/synthetic-engine-1.51"
	portainerDir = "../../../testdata/portainer/synthetic-2.27"
)

func load(t *testing.T, dir string) collector.Raw {
	t.Helper()
	raw, err := collector.ReadRaw(dir)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func guest(s *collector.Snapshot, key string) *model.Device {
	for i := range s.Guests {
		if s.Guests[i].Key == key {
			return &s.Guests[i]
		}
	}
	return nil
}

func ports(s *collector.Snapshot, key string) []int {
	var out []int
	for _, v := range s.Services {
		if v.DeviceKey == key {
			out = append(out, v.Port)
		}
	}
	slices.Sort(out)
	return out
}

func TestParseEngine(t *testing.T) {
	snap, err := ParseEngine("docker-01", load(t, engineDir))
	if err != nil {
		t.Fatal(err)
	}
	// The host: observed, with the address from the URL, so it merges with the guest or server that has it.
	if len(snap.Devices) != 1 {
		t.Fatalf("devices = %+v", snap.Devices)
	}
	h := snap.Devices[0]
	if h.Key != "host" || h.Name != "docker-01" || !h.Observed || h.MgmtIP != "10.0.0.30" || h.Kind != model.KindServer ||
		h.OS != "Debian GNU/Linux 13 (trixie)" {
		t.Errorf("host = %+v", h)
	}
	if len(snap.Guests) != 10 || !snap.GuestsComplete {
		t.Fatalf("guests = %d, complete %v", len(snap.Guests), snap.GuestsComplete)
	}
	for _, g := range snap.Guests {
		if g.ParentKey != "host" || g.GuestKind != model.GuestContainer || g.GuestID != g.Name || g.Kind != model.KindOther {
			t.Errorf("guest = %+v", g)
		}
	}

	// Status, image and digest.
	for key, want := range map[string]struct {
		status        model.Status
		image, digest string
	}{
		"ct:homepage":      {model.StatusUp, "ghcr.io/gethomepage/homepage:latest", "sha256:" + strings.Repeat("1", 64)},
		"ct:postgres":      {model.StatusDown, "postgres:16", "sha256:" + strings.Repeat("5", 64)},
		"ct:node-exporter": {model.StatusDown, "prom/node-exporter:v1.9.1", "sha256:" + strings.Repeat("7", 64)}, // restarting
		// The tag moved on: Docker shows the image ID; the image's own tag is used. Built locally: no digest.
		"ct:tools": {model.StatusUp, "registry.local:5000/tools/app:2.1", ""},
		// Two digests: the one of the repository the reference names.
		"ct:pihole": {model.StatusUp, "pihole/pihole:2025.06.0", "sha256:" + strings.Repeat("4", 64)},
	} {
		g := guest(snap, key)
		if g == nil || g.Status != want.status || g.Image != want.image || g.ImageDigest != want.digest {
			t.Errorf("%s = %+v, want %+v", key, g, want)
		}
	}

	// Ports: published TCP ones (IPv4 and IPv6 bindings once), not UDP, not
	// one bound to loopback; the macvlan container's exposed ports.
	for key, want := range map[string][]int{
		"ct:homepage": {3000}, "ct:uptime-kuma": {3001}, "ct:tools": {8085}, "ct:grafana": nil, "ct:pihole": {53, 80},
		"ct:node-exporter": nil, "ct:postgres": nil,
		// On the host's network: what its image declares, minus SSH and the port uptime-kuma publishes.
		"ct:media-server": {33333}, "ct:sidecar": nil, "ct:syslog": nil,
	} {
		if got := ports(snap, key); !slices.Equal(got, want) {
			t.Errorf("%s ports = %v, want %v", key, got, want)
		}
	}

	// Why a running container has none; a stopped one and one with a port have no note.
	for key, want := range map[string]string{
		"ct:homepage": "", "ct:media-server": "", "ct:pihole": "", "ct:postgres": "", "ct:node-exporter": "",
		"ct:grafana": model.PortNoteLoopback, "ct:sidecar": model.PortNoteShares + "uptime-kuma", "ct:syslog": model.PortNoteUDP,
	} {
		if got := guest(snap, key).PortNote; got != want {
			t.Errorf("%s port note = %q, want %q", key, got, want)
		}
	}

	// Only the macvlan container has an address (and a MAC) of its own; bridge addresses are private to the host.
	var addrs []string
	for _, a := range snap.Addresses {
		addrs = append(addrs, a.DeviceKey+"="+a.IP)
	}
	if !slices.Equal(addrs, []string{"ct:pihole=10.0.0.53", "host=10.0.0.30"}) {
		t.Errorf("addresses = %v", addrs)
	}
	if len(snap.Interfaces) != 1 || snap.Interfaces[0].MAC != "02:00:00:00:30:53" || snap.Interfaces[0].DeviceKey != "ct:pihole" {
		t.Errorf("interfaces = %+v", snap.Interfaces)
	}

	// Health checks: healthy, unhealthy, starting; none for containers without one or not running.
	got := map[string]model.HealthStatus{}
	for _, x := range snap.Health {
		if x.Kind != model.HealthContainer || x.DeviceKey != "ct:"+x.Name {
			t.Errorf("health = %+v", x)
		}
		got[x.Name] = x.Status
	}
	if len(got) != 3 || got["homepage"] != model.HealthOK || got["uptime-kuma"] != model.HealthDegraded ||
		got["pihole"] != model.HealthUnknown {
		t.Errorf("health = %v", got)
	}
	// Every container's health counts as read, so a removed health check drops its item.
	if len(snap.HealthRead) != 10 {
		t.Errorf("health read = %v", snap.HealthRead)
	}
}

func TestParseEngineWithoutOptionalParts(t *testing.T) {
	raw := load(t, engineDir)
	delete(raw, FileImages)
	delete(raw, FileNetworks)
	raw[FileMissing] = []byte("images (digests): not allowed (IMAGES=1)\n")
	snap, err := ParseEngine("d", raw)
	if err != nil {
		t.Fatal(err)
	}
	if g := guest(snap, "ct:homepage"); g.Image != "ghcr.io/gethomepage/homepage:latest" || g.ImageDigest != "" {
		t.Errorf("homepage = %+v", g)
	}
	// Without the network list, no driver is known: no container claims an address of its own.
	if g := guest(snap, "ct:tools"); g.Image != "sha256:"+strings.Repeat("f", 64) {
		t.Errorf("tools = %+v", g)
	}
	if len(snap.Interfaces) != 0 || len(snap.Warnings) != 1 {
		t.Errorf("interfaces = %+v, warnings = %v", snap.Interfaces, snap.Warnings)
	}
	delete(raw, FileContainers)
	if _, err := ParseEngine("d", raw); err == nil {
		t.Error("parsed without containers")
	}
}

func TestParsePortainer(t *testing.T) {
	snap, err := ParsePortainer("portainer", load(t, portainerDir))
	if err != nil {
		t.Fatal(err)
	}
	// Two Docker environments that answered; the edge one is down, the Kubernetes one isn't Docker.
	if len(snap.Devices) != 2 || snap.Devices[0].Key != "env/1:host" || snap.Devices[1].Key != "env/3:host" {
		t.Fatalf("devices = %+v", snap.Devices)
	}
	// The local-socket environment runs on Portainer's own host; the agent on its URL's.
	if snap.Devices[0].MgmtIP != "10.0.0.32" || snap.Devices[0].Name != "portainer-01" ||
		snap.Devices[1].MgmtIP != "10.0.0.31" || snap.Devices[1].Name != "docker-02" {
		t.Errorf("hosts = %+v", snap.Devices)
	}
	if g := guest(snap, "env/3:ct:jellyfin"); g == nil || g.ParentKey != "env/3:host" || g.Status != model.StatusUp {
		t.Errorf("jellyfin = %+v", g)
	}
	if g := guest(snap, "env/3:ct:watchtower"); g == nil || g.Status != model.StatusDown {
		t.Errorf("watchtower = %+v", g)
	}
	if got := ports(snap, "env/1:ct:portainer"); !slices.Equal(got, []int{8000, 9443}) {
		t.Errorf("portainer ports = %v", got)
	}
	if len(snap.Warnings) != 1 || !strings.Contains(snap.Warnings[0], "nas-edge") {
		t.Errorf("warnings = %v", snap.Warnings)
	}
	// Both listed as many containers as Docker says there are; the one that is down lists none.
	if !slices.Equal(snap.GuestLists, []string{"env/1:", "env/3:"}) || !slices.Equal(snap.Unread, []string{"env/4:"}) || snap.GuestsComplete {
		t.Errorf("whole lists = %v, unread %v, all of them %v", snap.GuestLists, snap.Unread, snap.GuestsComplete)
	}
}

// Portainer hides containers a token may not see: such a list doesn't say what was deleted (decision 0162).
func TestPortainerWholeLists(t *testing.T) {
	for info, want := range map[string]int{`{"Containers": 2}`: 1, `{"Containers": 3}`: 0, `{"Containers": 1}`: 0, `{}`: 0} {
		snap, err := ParsePortainer("portainer", collector.Raw{
			FileEnvironments:          []byte(`[{"Id": 3, "Name": "docker-02", "Type": 2, "Status": 1}]`),
			"env/3/" + FileInfo:       []byte(info),
			"env/3/" + FileContainers: []byte(`[{"Id": "a", "Names": ["/web"], "State": "running"}, {"Id": "b", "Names": ["/db"], "State": "exited"}]`),
		})
		if err != nil || len(snap.Guests) != 2 || len(snap.GuestLists) != want {
			t.Errorf("%s: %+v, %v", info, snap, err)
		}
	}
	// No container left: that is an answer too.
	snap, err := ParsePortainer("portainer", collector.Raw{FileEnvironments: []byte(`[{"Id": 3, "Name": "docker-02", "Type": 2, "Status": 1}]`),
		"env/3/" + FileInfo: []byte(`{"Containers": 0}`), "env/3/" + FileContainers: []byte(`[]`)})
	if err != nil || len(snap.GuestLists) != 1 {
		t.Errorf("empty: %+v, %v", snap, err)
	}
}

// A standard Portainer user's token lists no containers at all, and Portainer doesn't call that an error.
func TestPortainerSeesNone(t *testing.T) {
	snap, err := ParsePortainer("portainer", collector.Raw{FileEnvironments: []byte(`[{"Id": 1, "Name": "local", "Type": 1, "Status": 1}]`),
		"env/1/" + FileInfo: []byte(`{"Name": "docker-01", "Containers": 12}`), "env/1/" + FileContainers: []byte(`[]`)})
	if err != nil || len(snap.GuestLists) != 0 || !slices.ContainsFunc(snap.Warnings, func(w string) bool {
		return strings.Contains(w, "docker-01: Docker has 12 containers")
	}) {
		t.Errorf("%+v, %v", snap, err)
	}
}

// Whose port it is must be certain: two host-network containers that declare the same one get neither.
func TestHostNetworkPorts(t *testing.T) {
	host := func(id, image, state string) Container {
		c := Container{ID: id, Names: []string{"/" + id}, ImageID: image, State: state}
		c.HostConfig = &struct {
			NetworkMode string `json:"NetworkMode,omitempty"`
		}{"host"}
		return c
	}
	imgs := []ImagePorts{{ID: "x", TCP: []int{80, 9000}}, {ID: "y", TCP: []int{80}}, {ID: "z"}}
	for _, tc := range []struct {
		name string
		cts  []Container
		want []int
	}{
		{"alone", []Container{host("a", "x", "running")}, []int{80, 9000}},
		{"both declare 80", []Container{host("a", "x", "running"), host("b", "y", "running")}, []int{9000}},
		{"the other one is stopped", []Container{host("a", "x", "running"), host("b", "y", "exited")}, []int{80, 9000}},
		{"another publishes 9000", []Container{host("a", "x", "running"),
			{ID: "c", Names: []string{"/c"}, State: "running", Ports: []Port{{PrivatePort: 1, PublicPort: 9000, Type: "tcp"}}}}, []int{80}},
		{"declares none", []Container{host("a", "z", "running")}, nil},
	} {
		if got := newPortRules(tc.cts, imgs).hostPorts(&tc.cts[0]); !slices.Equal(got, tc.want) {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
	none := Container{State: "running", Ports: []Port{{PrivatePort: 5432, Type: "tcp"}, {PrivatePort: 53, Type: "udp"}}}
	if got := newPortRules(nil, nil).note(&none, false); got != model.PortNoteNone {
		t.Errorf("exposed but not published: %q", got)
	}
}

// Podman: two digests per image, and Digest says which one the tag has (seen on 5.4.2).
func TestImageOfPodman(t *testing.T) {
	c := Container{Image: "docker.io/x/app:latest", ImageID: "i"}
	im := Image{ID: "i", RepoDigests: []string{"docker.io/x/app@sha256:arch", "docker.io/x/app@sha256:index"}, Digest: "sha256:index"}
	if _, d := imageOf(c, map[string]Image{"i": im}); d != "sha256:index" {
		t.Errorf("digest = %q", d)
	}
	im.RepoDigests = im.RepoDigests[:1]
	if _, d := imageOf(c, map[string]Image{"i": im}); d != "sha256:arch" {
		t.Errorf("only one: %q", d)
	}
}

func TestImageOf(t *testing.T) {
	for ref, want := range map[string]string{
		"nginx:1.27": "nginx", "nginx": "nginx", "ghcr.io/org/app:1.2": "ghcr.io/org/app",
		"localhost:5000/app": "localhost:5000/app", "localhost:5000/app:2": "localhost:5000/app",
		"nginx@sha256:abc": "nginx", "nginx:1.27@sha256:abc": "nginx",
	} {
		if got := repoOf(ref); got != want {
			t.Errorf("repoOf(%q) = %q, want %q", ref, got, want)
		}
	}
	// A tag moved on and the image is untagged now: no reference, but the digest stays.
	byID := map[string]Image{"sha256:x": {ID: "sha256:x", RepoTags: []string{"<none>:<none>"}, RepoDigests: []string{"app@sha256:d"}}}
	if ref, dg := imageOf(Container{Image: "sha256:x", ImageID: "sha256:x"}, byID); ref != "" || dg != "sha256:d" {
		t.Errorf("untagged = %q %q", ref, dg)
	}
}

// fakeEngine answers like the Engine API (or a socket proxy) from fixture files.
type fakeEngine struct {
	mu   sync.Mutex
	reqs []string
	raw  collector.Raw
	deny map[string]bool // paths answered 403, as a socket proxy does for a section that's off
}

func (f *fakeEngine) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.reqs = append(f.reqs, r.Method+" "+r.URL.RequestURI())
	f.mu.Unlock()
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	file := map[string]string{"/info": FileInfo, "/containers/json": FileContainers, "/images/json": FileImages,
		"/networks": FileNetworks}[r.URL.Path]
	if f.deny[r.URL.Path] {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if id, ok := strings.CutPrefix(r.URL.Path, "/images/"); ok && file == "" {
		var ims []ImagePorts
		_ = json.Unmarshal(f.raw[FileImagePorts], &ims)
		for _, im := range ims {
			if im.ID+"/json" != id {
				continue
			}
			ports := map[string]any{"514/udp": struct{}{}}
			for _, p := range im.TCP {
				ports[strconv.Itoa(p)+"/tcp"] = struct{}{}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"Id": im.ID, "Config": map[string]any{"ExposedPorts": ports,
				"Env": []string{"TOKEN=PLANTEDENV"}, "Labels": map[string]string{"x": "PLANTEDLABEL"}}})
			return
		}
	}
	b, ok := f.raw[file]
	if file == "" || !ok {
		http.NotFound(w, r)
		return
	}
	if file == FileContainers {
		// What a real engine sends and Rackward must not keep: labels (an app's settings, a secret).
		var cs []map[string]any
		_ = json.Unmarshal(b, &cs)
		for _, c := range cs {
			c["Labels"] = map[string]string{"com.example.password": "hunter2", "com.docker.compose.project": "stack", "com.docker.compose.config-hash": "PLANTEDHASH",
				// Homepage's labels are kept (M36), except every one that carries a credential.
				"homepage.group": "Media", "homepage.name": "Media server", "homepage.widget.type": "jellyfin",
				"homepage.widget.url":        "http://10.0.0.30:8096",
				"homepage.widget.key":        "PLANTEDKEY",
				"homepage.widget.password":   "PLANTEDPASSWORD",
				"homepage.widget.token":      "PLANTEDTOKEN",
				"homepage.widget.username":   "PLANTEDUSERNAME",
				"homepage.widget.api_key":    "PLANTEDAPIKEY",
				"homepage.widgets[1].secret": "PLANTEDSECRET",
				"homepage.widget.auth":       "PLANTEDAUTH",
				"homepage.widget.user":       "PLANTEDUSER",
			}
			c["Command"] = "run --token=SECRETTOKEN"
		}
		b, _ = json.Marshal(cs)
	}
	_, _ = w.Write(b)
}

func TestEngineFetch(t *testing.T) {
	fx := &fakeEngine{raw: load(t, engineDir), deny: map[string]bool{"/images/json": true}}
	srv := httptest.NewServer(fx)
	defer srv.Close()
	e, err := NewEngine(config.Docker{Common: config.Common{Name: "d", URL: "tcp://" + strings.TrimPrefix(srv.URL, "http://")}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := e.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	image := "/images/sha256:" + strings.Repeat("1", 64) + "/json"
	if !slices.Equal(fx.reqs, []string{"GET /info", "GET /containers/json?all=1", "GET /images/json", "GET /networks", "GET " + image}) {
		t.Errorf("requests = %v", fx.reqs)
	}
	if m := string(raw[FileMissing]); m != "images (digests): not allowed (IMAGES=1)\n" {
		t.Errorf("missing = %q", m)
	}
	// A test server on 127.0.0.1 is this machine: its LAN addresses (if any) identify the host, never loopback.
	if strings.Contains(string(raw[FileHost]), "127.0.0.1") {
		t.Errorf("host = %q", raw[FileHost])
	}
	for f, b := range raw {
		for _, s := range []string{"hunter2", "SECRETTOKEN", "com.docker.compose.config-hash", "PLANTED"} {
			if strings.Contains(string(b), s) {
				t.Errorf("%s keeps %q", f, s)
			}
		}
	}
	snap, err := e.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	labelled := 0
	for _, g := range snap.Guests {
		if g.HomeLabels == nil {
			continue
		}
		labelled++
		want := map[string]string{"homepage.group": "Media", "homepage.name": "Media server",
			"homepage.widget.type": "jellyfin", "homepage.widget.url": "http://10.0.0.30:8096"}
		if !maps.Equal(g.HomeLabels, want) {
			t.Errorf("%s: home labels = %v", g.Name, g.HomeLabels)
		}
	}
	if labelled == 0 {
		t.Error("no container kept its homepage labels")
	}

	if got := ports(snap, "ct:media-server"); !slices.Equal(got, []int{33333}) {
		t.Errorf("media-server ports = %v", got)
	}
	// An image's ports never change: the next read doesn't ask again, and still has them.
	fx.reqs = nil
	if raw, err = e.Fetch(context.Background()); err != nil || slices.Contains(fx.reqs, "GET "+image) ||
		!strings.Contains(string(raw[FileImagePorts]), "33333") {
		t.Errorf("second read: requests = %v, ports = %s, %v", fx.reqs, raw[FileImagePorts], err)
	}
	// Not allowed: a line about it, the rest is read.
	fx.deny[image] = true
	e2, _ := NewEngine(config.Docker{Common: config.Common{Name: "d", URL: srv.URL}}, nil)
	if raw, err = e2.Fetch(context.Background()); err != nil || raw[FileImagePorts] != nil ||
		!strings.Contains(string(raw[FileMissing]), "image ports (containers on the host's network): not allowed (IMAGES=1)") {
		t.Errorf("denied: missing = %q, %v", raw[FileMissing], err)
	}
	if snap, err = e2.Parse(raw); err != nil || guest(snap, "ct:media-server").PortNote != model.PortNoteHostNetwork {
		t.Errorf("denied: %+v, %v", guest(snap, "ct:media-server"), err)
	}

	// Containers are required: a proxy without CONTAINERS=1 is an error that says so.
	fx.deny["/containers/json"] = true
	if _, err := e.Fetch(context.Background()); err == nil || !strings.Contains(err.Error(), "CONTAINERS=1") {
		t.Errorf("err = %v", err)
	}
}

func TestEngineUnixSocket(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "docker.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Skip("no unix sockets here:", err)
	}
	fx := &fakeEngine{raw: load(t, engineDir), deny: map[string]bool{}}
	srv := &http.Server{Handler: fx}
	go func() { _ = srv.Serve(ln) }()
	defer func() { _ = srv.Close() }()
	e, err := NewEngine(config.Docker{Common: config.Common{Name: "local", URL: "unix://" + sock}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := e.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(fx.reqs) != 5 || raw[FileContainers] == nil {
		t.Errorf("requests = %v", fx.reqs)
	}
}

func TestEngineURLs(t *testing.T) {
	for _, bad := range []string{"ftp://x", "unix://", "tcp://"} {
		if _, err := NewEngine(config.Docker{Common: config.Common{Name: "d", URL: bad}}, nil); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	e, err := NewEngine(config.Docker{Common: config.Common{Name: "d", URL: "tcp://10.0.0.30:2375"}}, nil)
	if err != nil || e.base != "http://10.0.0.30:2375" || e.local || e.host != "10.0.0.30" {
		t.Errorf("engine = %+v, %v", e, err)
	}
}

// fakePortainer serves the Portainer fixtures, and each environment's Docker
// answers through /api/endpoints/<id>/docker/….
type fakePortainer struct {
	mu   sync.Mutex
	reqs []string
	raw  collector.Raw
	key  string
	fail map[string]bool // environment IDs whose Docker proxy answers 502
}

func (f *fakePortainer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.reqs = append(f.reqs, r.Method+" "+r.URL.RequestURI())
	f.mu.Unlock()
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if r.Header.Get("X-API-Key") != f.key {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	switch p := r.URL.Path; {
	case p == "/api/system/status":
		_, _ = w.Write(f.raw[FileStatus])
	case p == "/api/endpoints":
		_, _ = w.Write(f.raw[FileEnvironments])
	case strings.HasPrefix(p, "/api/endpoints/"):
		rest := strings.TrimPrefix(p, "/api/endpoints/")
		id, sub, _ := strings.Cut(rest, "/docker")
		if f.fail[id] {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		file := map[string]string{"/info": FileInfo, "/containers/json": FileContainers, "/images/json": FileImages,
			"/networks": FileNetworks}[sub]
		b, ok := f.raw["env/"+id+"/"+file]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(b)
	default:
		http.NotFound(w, r)
	}
}

func TestPortainerFetch(t *testing.T) {
	fx := &fakePortainer{raw: load(t, portainerDir), key: "ptr_k", fail: map[string]bool{"3": true}}
	srv := httptest.NewServer(fx)
	defer srv.Close()
	p, err := NewPortainer(config.Portainer{Common: config.Common{Name: "ptr", URL: srv.URL}, APIKey: "ptr_k"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := p.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range fx.reqs {
		if !strings.HasPrefix(r, "GET ") {
			t.Errorf("sent %s", r)
		}
		// The edge environment is down; the Kubernetes one isn't Docker: neither is asked.
		if strings.Contains(r, "/endpoints/4/") || strings.Contains(r, "/endpoints/5/") {
			t.Errorf("asked %s", r)
		}
	}
	if !slices.Contains(fx.reqs, "GET /api/endpoints?excludeSnapshots=true") {
		t.Errorf("requests = %v", fx.reqs)
	}
	m := string(raw[FileMissing])
	if !strings.Contains(m, "environment nas-edge: down in Portainer") || !strings.Contains(m, "environment docker-02: host info") {
		t.Errorf("missing = %q", m)
	}
	// The failed environment leaves nothing half-read behind.
	for f := range raw {
		if strings.HasPrefix(f, "env/3/") {
			t.Errorf("kept %s", f)
		}
	}
	// The local-socket environment's host is Portainer's own address.
	if string(raw["env/1/"+FileHost]) != "127.0.0.1\n" {
		t.Errorf("env/1 host = %q", raw["env/1/"+FileHost])
	}
	snap, err := p.Parse(raw)
	if err != nil || len(snap.Devices) != 1 || len(snap.Guests) != 1 {
		t.Fatalf("snap = %+v, %v", snap, err)
	}

	bad, _ := NewPortainer(config.Portainer{Common: config.Common{Name: "ptr", URL: srv.URL}, APIKey: "wrong"}, nil)
	if _, err := bad.Fetch(context.Background()); err == nil || !strings.Contains(err.Error(), "access token") {
		t.Errorf("wrong key: %v", err)
	}
}

// Every fixture file decodes through its wire type (the scrubber relies on it).
func TestWireTypes(t *testing.T) {
	for _, dir := range []string{engineDir, portainerDir} {
		for f, b := range load(t, dir) {
			wt := WireType(f)
			if strings.HasPrefix(filepath.Base(f), "_") {
				continue
			}
			if wt == nil {
				t.Errorf("%s: no wire type", f)
				continue
			}
			if err := json.Unmarshal(b, wt); err != nil {
				t.Errorf("%s: %v", f, err)
			}
		}
	}
}

// TestKeepHomeLabel: Homepage's labels are kept, credentials never (M36).
func TestKeepHomeLabel(t *testing.T) {
	for name, want := range map[string]bool{
		"homepage.group": true, "homepage.name": true, "homepage.icon": true, "homepage.href": true,
		"homepage.description": true, "homepage.widget.type": true, "homepage.widget.url": true,
		"homepage.widget.fields": true, "homepage.widgets[0].type": true, "homepage.ping": true,
		"homepage.instance.public.href": true,
		"homepage.widget.key":           false, "homepage.widget.password": false, "homepage.widget.token": false,
		"homepage.widget.username": false, "homepage.widget.user": false, "homepage.widget.api_key": false,
		"homepage.widget.apiKey": false, "homepage.widgets[1].secret": false, "homepage.widget.auth": false,
		"homepage.widget.client_secret": false, "homepage.widget.cookie": false, "homepage.widget.session_id": false,
		"homepage.widget.access-token": false, "homepage.widget.pass": false,
		"com.docker.compose.project": false, "traefik.http.routers.x.rule": false, "": false,
	} {
		if got := KeepHomeLabel(name); got != want {
			t.Errorf("KeepHomeLabel(%q) = %v, want %v", name, got, want)
		}
	}
}
