package docker

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

const (
	komodoDir   = "../../../testdata/komodo/synthetic-2.4"
	arcaneDir   = "../../../testdata/arcane/synthetic-3.5"
	dockhandDir = "../../../testdata/dockhand/synthetic-1.0"
)

var (
	komodoA = "env/" + strings.Repeat("a", 24)
	komodoB = "env/" + strings.Repeat("b", 24)
	arcane1 = "env/6f0d2f5e-0000-4000-8000-000000000001"
)

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func hosts(s *collector.Snapshot) map[string]string {
	out := map[string]string{}
	for _, d := range s.Devices {
		out[d.Key] = d.Name + "|" + d.Hostname + "|" + d.OS + "|" + d.MgmtIP
	}
	return out
}

func wantHosts(t *testing.T, s *collector.Snapshot, want map[string]string) {
	t.Helper()
	got := hosts(s)
	for k, v := range want {
		if got[k] != v {
			t.Errorf("host %s = %q, want %q", k, got[k], v)
		}
	}
	if len(got) != len(want) {
		t.Errorf("hosts = %v", got)
	}
}

func checkGuest(t *testing.T, s *collector.Snapshot, key string, st model.Status, digest, note string, wantPorts ...int) {
	t.Helper()
	g := guest(s, key)
	if g == nil {
		t.Errorf("%s is missing", key)
		return
	}
	if g.Status != st || g.ImageDigest != digest || g.PortNote != note || !slices.Equal(ports(s, key), wantPorts) {
		t.Errorf("%s = %s, digest %q, note %q, ports %v", key, g.Status, g.ImageDigest, g.PortNote, ports(s, key))
	}
}

func digest(c string) string { return "sha256:" + strings.Repeat(c, 64) }

func parseKind(t *testing.T, kind, dir string) *collector.Snapshot {
	t.Helper()
	envs := map[string]func(collector.Raw) ([]envFiles, error){KindKomodo: komodoEnvs, KindArcane: arcaneEnvs, KindDockhand: dockhandEnvs}
	s, err := parseManager("mgr", kind, load(t, dir), envs[kind])
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Warnings) != 1 {
		t.Errorf("warnings = %v", s.Warnings)
	}
	return s
}

func TestParseKomodo(t *testing.T) {
	s := parseKind(t, KindKomodo, komodoDir)
	wantHosts(t, s, map[string]string{
		// Its agent runs in a container: that container's name and system are not the machine's.
		komodoA + ":host": "komodo-01|||10.0.0.40",
		komodoB + ":host": "docker-02|docker-02|Ubuntu 24.04.3 LTS|10.0.0.41",
	})
	checkGuest(t, s, komodoA+":ct:komodo-core-1", model.StatusUp, digest("1"), "", 9120)
	checkGuest(t, s, komodoB+":ct:jellyfin", model.StatusUp, digest("5"), "", 8096)
	checkGuest(t, s, komodoB+":ct:homeassistant", model.StatusUp, "", model.PortNoteHostNetwork)
	checkGuest(t, s, komodoB+":ct:postgres", model.StatusDown, "", "")
	if len(s.Health) != 1 || s.Health[0].Status != model.HealthOK {
		t.Errorf("health = %+v", s.Health)
	}
}

func TestParseArcane(t *testing.T) {
	s := parseKind(t, KindArcane, arcaneDir)
	wantHosts(t, s, map[string]string{
		"env/0:host":      "arcane-01|arcane-01|Debian GNU/Linux 13 (trixie)|10.0.0.42",
		arcane1 + ":host": "docker-02|docker-02|Ubuntu 24.04.3 LTS|10.0.0.43",
	})
	checkGuest(t, s, "env/0:ct:arcane", model.StatusUp, digest("6"), "", 3552)
	checkGuest(t, s, "env/0:ct:homeassistant", model.StatusUp, "", "", 8123) // on the host's network: what its image declares
	checkGuest(t, s, "env/0:ct:pihole", model.StatusUp, digest("7"), "", 80) // macvlan: its own address
	checkGuest(t, s, arcane1+":ct:whoami", model.StatusDown, "", "")
	if len(s.Interfaces) != 1 || s.Interfaces[0].MAC != "02:00:00:00:42:53" {
		t.Errorf("interfaces = %+v", s.Interfaces)
	}
	if g := guest(s, "env/0:ct:pihole"); g.HomeLabels["homepage.name"] != "Pi-hole" {
		t.Errorf("labels = %v", g.HomeLabels)
	}
}

func TestParseDockhand(t *testing.T) {
	s := parseKind(t, KindDockhand, dockhandDir)
	wantHosts(t, s, map[string]string{
		"env/1:host": "dockhand-01|dockhand-01||10.0.0.44", // "linux" says nothing about the system
		"env/2:host": "nas-01|nas-01|Debian GNU/Linux 13 (trixie)|10.0.0.45",
		"env/3:host": "cabin-01|cabin-01|Alpine Linux v3.22|", // it calls Dockhand: no address
	})
	checkGuest(t, s, "env/1:ct:dockhand", model.StatusUp, digest("8"), "", 3000)
	checkGuest(t, s, "env/1:ct:pihole", model.StatusUp, "", "", 80)
	checkGuest(t, s, "env/2:ct:plex", model.StatusUp, "", model.PortNoteHostNetwork)
	got := map[string]model.HealthStatus{}
	for _, h := range s.Health {
		got[h.Name] = h.Status
	}
	// Where the status line doesn't say (Podman), Dockhand does.
	if len(got) != 2 || got["dockhand"] != model.HealthOK || got["pihole"] != model.HealthDegraded {
		t.Errorf("health = %v", got)
	}
}

// Which hosts' lists are whole, so that a container missing there was deleted, and which didn't answer and keep what they had
// (decision 0162). One switched off is neither.
func TestManagersWholeAndUnread(t *testing.T) {
	d := strings.Repeat("c", 24)
	for _, tc := range []struct {
		kind, dir     string
		whole, unread []string
	}{
		{KindKomodo, komodoDir, []string{komodoA + ":", komodoB + ":"}, []string{"env/" + d + ":"}},
		{KindArcane, arcaneDir, []string{"env/0:", arcane1 + ":"}, []string{"env/6f0d2f5e-0000-4000-8000-000000000002:"}},
		// Docker counts 2 on the second host and Dockhand lists 1: it hides one, so nothing there is taken for deleted.
		{KindDockhand, dockhandDir, []string{"env/1:", "env/3:"}, []string{"env/4:"}},
	} {
		s := parseKind(t, tc.kind, tc.dir)
		if !slices.Equal(s.GuestLists, tc.whole) || !slices.Equal(s.Unread, tc.unread) {
			t.Errorf("%s: whole %v, unread %v", tc.kind, s.GuestLists, s.Unread)
		}
	}
	// Up, but its Docker doesn't list anything: Komodo then answers with an empty list and the error.
	raw := load(t, komodoDir)
	raw[FileManagerEnvs] = []byte(`[{"id":"` + d + `","name":"x","info":{"state":"Ok","err":{"error":"at 10.0.0.9","trace":[]}}}]`)
	b, err := prune(KindKomodo, FileManagerEnvs, raw[FileManagerEnvs])
	if err != nil || strings.Contains(string(b), "10.0.0.9") || !strings.Contains(string(b), `"err":true`) {
		t.Errorf("kept of the error: %s %v", b, err)
	}
	raw["env/"+d+"/"+FileContainers] = []byte(`[]`)
	s, err := parseManager("mgr", KindKomodo, raw, komodoEnvs)
	if err != nil || len(s.GuestLists) != 0 {
		t.Errorf("an empty list counts as whole: %v %v", s, err)
	}
}

// standIn answers like one of the three from its fixture, with what they really send around it: secrets that must not stay.
type standIn struct {
	t       *testing.T
	raw     collector.Raw
	old     bool // Komodo 2.2, Arcane 2
	mu      sync.Mutex
	calls   []string
	headers http.Header
}

func (s *standIn) list(file string) []map[string]any {
	var l []map[string]any
	_ = json.Unmarshal(s.raw[file], &l)
	for _, x := range l {
		x["command"], x["env"], x["tlsCa"] = "run --token=PLANTED", []string{"KEY=PLANTED"}, "PLANTED"
		if strings.HasSuffix(file, FileContainers) {
			l, _ := x["labels"].(map[string]any)
			if l == nil {
				l = map[string]any{}
			}
			l["app.password"], l["homepage.widget.key"] = "PLANTED", "PLANTED"
			x["labels"] = l
		}
	}
	return l
}

func (s *standIn) serve(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		s.mu.Lock()
		s.calls = append(s.calls, r.Method+" "+r.URL.Path)
		s.headers = r.Header.Clone()
		s.mu.Unlock()
		out := func(v any) { _ = json.NewEncoder(w).Encode(v) }
		switch kind {
		case KindKomodo:
			call := strings.TrimPrefix(r.URL.Path, "/read/")
			dir := "env/" + body["server"] + "/"
			if s.old {
				if call == "ListContainers" || call == "ListImages" {
					http.Error(w, "unknown variant", http.StatusUnprocessableEntity)
					return
				}
				call = strings.Replace(call, "Docker", "", 1)
			}
			switch call {
			case "GetVersion":
				out(map[string]string{"version": map[bool]string{true: "2.2.0", false: "2.4.0"}[s.old]})
			case "ListServers":
				out(s.list(FileManagerEnvs))
			case "GetSystemInformation":
				_, _ = w.Write(s.raw[dir+FileInfo])
			case "ListContainers":
				out(s.list(dir + FileContainers))
			case "ListImages":
				out(s.list(dir + FileImages))
			default:
				http.NotFound(w, r)
			}
		case KindArcane:
			root := "/api/agents"
			if s.old {
				root = "/api/environments"
			}
			rest, ok := strings.CutPrefix(r.URL.Path, root)
			if !ok {
				http.NotFound(w, r)
				return
			}
			page := func(l []map[string]any) {
				n := len(l)
				if r.URL.Query().Get("start") != "0" {
					l = nil
				}
				out(map[string]any{"success": true, "data": l, "pagination": map[string]any{"totalItems": n}})
			}
			if rest == "" {
				page(s.list(FileManagerEnvs))
				return
			}
			id, what, _ := strings.Cut(strings.TrimPrefix(rest, "/"), "/")
			dir := "env/" + id + "/"
			switch {
			case what == "containers":
				page(s.list(dir + FileContainers))
			case what == "images":
				page(s.list(dir + FileImages))
			case what == "networks":
				page(s.list(dir + FileNetworks))
			case what == "system/docker/info":
				_, _ = w.Write(s.raw[dir+FileInfo])
			case what == "images/"+digest("2"):
				out(map[string]any{"success": true, "data": map[string]any{"config": map[string]any{"env": []string{"PLANTED"},
					"exposedPorts": map[string]any{"8123/tcp": struct{}{}, "5353/udp": struct{}{}}}}})
			default:
				http.NotFound(w, r)
			}
		case KindDockhand:
			dir := "env/" + r.URL.Query().Get("env") + "/"
			file := map[string]string{"/api/containers": FileContainers, "/api/images": FileImages, "/api/networks": FileNetworks}[r.URL.Path]
			switch {
			case r.URL.Path == "/api/environments":
				out(s.list(FileManagerEnvs))
			case r.URL.Path == "/api/host":
				_, _ = w.Write(s.raw[dir+FileInfo])
			case file != "" && s.raw[dir+file] == nil:
				w.Header().Set("X-Dockhand-Env-Error", "unreachable")
				out([]any{})
			case file != "":
				out(s.list(dir + file))
			default:
				http.NotFound(w, r)
			}
		}
	}
}

// Each manager over HTTP: what comes in is the fixture again, with nothing planted, and only reads were sent.
func TestManagersFetch(t *testing.T) {
	for _, tc := range []struct {
		name, kind, dir string
		old             bool
		build           func(config.DockerManager, *slog.Logger) (collector.Collector, error)
		header, value   string
	}{
		{"komodo", KindKomodo, komodoDir, false, NewKomodo, "X-Api-Secret", "SECRET"},
		{"komodo 2.2", KindKomodo, komodoDir, true, NewKomodo, "X-Api-Key", "KEY"},
		{"arcane", KindArcane, arcaneDir, false, NewArcane, "X-Api-Key", "KEY"},
		{"arcane 2", KindArcane, arcaneDir, true, NewArcane, "X-Api-Key", "KEY"},
		{"dockhand", KindDockhand, dockhandDir, false, NewDockhand, "Authorization", "Bearer KEY"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want := load(t, tc.dir)
			si := &standIn{t: t, raw: want, old: tc.old}
			srv := httptest.NewServer(si.serve(tc.kind))
			defer srv.Close()
			c, err := tc.build(config.DockerManager{Common: config.Common{Name: "mgr", URL: srv.URL}, APIKey: "KEY", APISecret: "SECRET"}, quiet())
			if err != nil {
				t.Fatal(err)
			}
			raw, err := c.(collector.Fetcher).Fetch(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if si.headers.Get(tc.header) != tc.value {
				t.Errorf("%s = %q", tc.header, si.headers.Get(tc.header))
			}
			for f, b := range raw {
				if strings.Contains(string(b), "PLANTED") {
					t.Errorf("%s keeps what it must not: %s", f, b)
				}
			}
			for _, call := range si.calls {
				if !strings.HasPrefix(call, "GET ") && !strings.HasPrefix(call, "POST /read/") {
					t.Errorf("sent %s", call)
				}
			}
			if got := string(raw[FileMissing]); got != string(want[FileMissing]) {
				t.Errorf("missing = %q, want %q", got, want[FileMissing])
			}
			got, err := c.(collector.Fetcher).Parse(raw)
			if err != nil {
				t.Fatal(err)
			}
			fix := parseKind(t, tc.kind, tc.dir)
			if len(got.Guests) != len(fix.Guests) || len(got.Services) != len(fix.Services) || len(got.Health) != len(fix.Health) {
				t.Errorf("read %d guests, %d ports, %d health; the fixture has %d, %d, %d", len(got.Guests), len(got.Services), len(got.Health),
					len(fix.Guests), len(fix.Services), len(fix.Health))
			}
		})
	}
}

func TestManagerRefused(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusUnauthorized) }))
	defer srv.Close()
	for kind, build := range map[string]func(config.DockerManager, *slog.Logger) (collector.Collector, error){
		KindKomodo: NewKomodo, KindArcane: NewArcane, KindDockhand: NewDockhand} {
		c, err := build(config.DockerManager{Common: config.Common{Name: "mgr", URL: srv.URL}, APIKey: "KEY"}, quiet())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.Collect(context.Background()); err == nil || !strings.Contains(err.Error(), "check the API") {
			t.Errorf("%s: %v", kind, err)
		}
	}
}

func TestKomodoHost(t *testing.T) {
	m := &manager{host: "10.0.0.40"}
	cts := []byte(`[{"name":"komodo-periphery-1"},{"name":"db"}]`)
	for in, want := range map[string]string{
		"https://10.0.0.41:8120": "10.0.0.41", "wss://docker.example.com": "docker.example.com", "https://periphery:8120": "10.0.0.40",
		"https://localhost:8120": "10.0.0.40", "https://host.docker.internal:8120": "10.0.0.40", "https://elsewhere:8120": "", "": "",
	} {
		var s KomodoServer
		s.Info.Address = in
		if got := m.komodoHost(&s, cts); got != want {
			t.Errorf("%q = %q, want %q", in, got, want)
		}
	}
	var s KomodoServer
	s.Info.Address, s.Info.External = "https://periphery:8120", "http://10.0.0.99"
	if got := m.komodoHost(&s, cts); got != "10.0.0.99" {
		t.Errorf("the address the user gave = %q", got)
	}
}

// An agent that calls Core has no address (Komodo 2): only the server that runs Core itself, on the port it is read at, is known.
func TestKomodoHostOfAnAgentThatCalls(t *testing.T) {
	m := &manager{host: "10.0.0.40", port: 9120}
	core := func(image, ip string, port int) []byte {
		b, err := json.Marshal([]KomodoContainer{{Name: "db"}, {Name: "komodo-core-1", Image: image,
			Ports: []Port{{IP: ip, PublicPort: port, PrivatePort: 9120, Type: "tcp"}}}})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	const img = "ghcr.io/moghtech/komodo-core:2"
	for name, c := range map[string]struct {
		cts  []byte
		want string
	}{
		"beside Core":           {core(img, "0.0.0.0", 9120), "10.0.0.40"},
		"Core on another port":  {core(img, "0.0.0.0", 9999), ""},
		"Core on loopback only": {core(img, "127.0.0.1", 9120), ""},
		"another app":           {core("nginx:latest", "0.0.0.0", 9120), ""},
		"no Core there":         {[]byte(`[{"name":"db"}]`), ""},
	} {
		if got := m.komodoHost(&KomodoServer{}, c.cts); got != c.want {
			t.Errorf("%s = %q, want %q", name, got, c.want)
		}
	}
}

func TestKomodoOS(t *testing.T) {
	for in, want := range map[string]string{"Linux (Debian GNU/Linux 13)": "Debian GNU/Linux 13", "Debian GNU/Linux 13": "Debian GNU/Linux 13", "": ""} {
		if got := komodoOS(in); got != want {
			t.Errorf("%q = %q, want %q", in, got, want)
		}
	}
}
