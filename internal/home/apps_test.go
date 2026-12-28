package home

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

func fixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "home", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func pageOf(t *testing.T, name, base string) Page {
	t.Helper()
	body := fixture(t, name)
	u, _ := url.Parse(base)
	title, icons := parseHTML([]byte(body), u)
	return Page{Status: 200, Header: http.Header{}, Title: title, Body: body, URL: base, Icons: icons}
}

func slug(a *App) string {
	if a == nil {
		return ""
	}
	return a.Slug
}

func TestIdentifyFixtures(t *testing.T) {
	for _, c := range []struct{ file, want string }{
		{"grafana-login.html", "grafana"},
		{"radarr-login.html", "radarr"},
		{"immich.html", "immich"}, // no title: the body marker
		{"fastapi-docs.html", ""}, // a generic API page is no app
	} {
		if got := slug(Identify(pageOf(t, c.file, "http://10.0.0.5:3000/login"))); got != c.want {
			t.Errorf("%s: got %q, want %q", c.file, got, c.want)
		}
	}
	plex := pageOf(t, "plex-401.html", "https://10.0.0.6:32400/")
	plex.Status = 401
	if got := slug(Identify(plex)); got != "" {
		t.Errorf("plex without its header: got %q", got)
	}
	plex.Header.Set("X-Plex-Protocol", "1.0")
	if got := slug(Identify(plex)); got != "plex" {
		t.Errorf("plex: got %q", got)
	}
}

func TestIdentifyRules(t *testing.T) {
	h := func(kv ...string) http.Header {
		x := http.Header{}
		for i := 0; i+1 < len(kv); i += 2 {
			x.Set(kv[i], kv[i+1])
		}
		return x
	}
	for _, c := range []struct {
		name string
		p    Page
		want string
	}{
		{"realm", Page{Status: 401, Header: h("WWW-Authenticate", `Basic realm="Sonarr"`)}, "sonarr"},
		{"json body", Page{Header: h(), Body: `{"msg": "FlareSolverr is ready!", "version": "3.3.21"}`}, "flaresolverr"},
		{"pbs before pve", Page{Header: h(), Title: "pbs-01 - Proxmox Backup Server"}, "proxmox-backup"},
		{"pve", Page{Header: h(), Title: "pve-01 - Proxmox Virtual Environment"}, "proxmox"},
		{"bitwarden not vault", Page{Header: h(), Title: "Bitwarden Web Vault"}, "bitwarden"},
		{"jellyseerr not seerr", Page{Header: h(), Title: "Jellyseerr"}, "jellyseerr"},
		{"seerr", Page{Header: h(), Title: "Seerr"}, "seerr"},
		{"node exporter", Page{Header: h(), Title: "Node Exporter"}, "node-exporter"},
		{"other exporter", Page{Header: h(), Title: "Blackbox Exporter"}, "exporter"},
		{"plex word only", Page{Header: h(), Title: "Complex Dashboard"}, ""},
		{"title wins over body", Page{Header: h(), Title: "Homepage", Body: "Ollama is running"}, "homepage"},
		{"unknown", Page{Header: h(), Title: "corner-shop"}, ""},
	} {
		if got := slug(Identify(c.p)); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
	if a := AppBySlug("node-exporter"); a == nil || !a.Hidden {
		t.Error("node exporter should start hidden")
	}
}

// The apps of decision 0165, by what their own source sends before any script runs.
func TestIdentifyMoreApps(t *testing.T) {
	for title, want := range map[string]string{
		"Hermes Agent - Dashboard":                     "hermes-agent",
		"PegaProx • Cluster Management for Proxmox VE": "pegaprox",
		"PatchMon - Linux Patch Management Dashboard":  "patchmon",
		"Paperless-AI":                         "paperless-ai", // not Paperless-ngx
		"Paperless-ngx":                        "paperless",
		"Proxmox Datacenter Manager":           "proxmox-datacenter-manager",
		"mail-01 - Proxmox Mail Gateway":       "proxmox-mail-gateway",
		"pve-01 - Proxmox Virtual Environment": "proxmox",
		"PVE-UPS":                              "pve-ups",
		"PROXCENTER":                           "proxcenter",
		"Login - Network Optimizer":            "network-optimizer",
		"Authentication - GLPI":                "glpi",
		"BentoPDF - Free Online PDF Tools | Privacy-First PDF Toolkit": "bentopdf",
		"netboot.xyz Configuration":                                    "netbootxyz",
		"Joplin Server - Login":                                        "joplin-server",
		"Home · TeslaMate":                                             "teslamate",
		"Radicale Web Interface":                                       "radicale",
		"Zerobyte - Open Source Backup Solution":                       "zerobyte",
		"Statistics Report for HAProxy":                                "haproxy",
		"Login - Music Assistant":                                      "music-assistant",
		"Home Assistant":                                               "home-assistant",
		"ZITADEL • Management Console":                                 "zitadel",
		"Login - Kanidm":                                               "kanidm",
		"AnythingLLM | Your personal LLM trained on anything":          "anythingllm",
		"Access Authorization - SiYuan":                                "siyuan",
		"Login | Umami":                                                "umami",
		"Plausible · Simple, privacy-friendly alternative to Google Analytics": "plausible",
		"Sign in - Matomo":                                "matomo",
		"Welcome to wallabag! – wallabag":                 "wallabag",
		"DocuSeal | Open Source Document Signing":         "docuseal",
		"Sign In - Documenso":                             "documenso",
		"Open source Observability platform | SigNoz":     "signoz",
		"Sign in | OpenProject":                           "openproject",
		"Papra - Document archiving and sharing platform": "papra",
		"FreePBX Administration":                          "freepbx",
		"Log in | ArchiveBox":                             "archivebox",
		"Nginx UI":                                        "nginx-ui",
		"Welcome to nginx!":                               "nginx",
		// Everyday words: a title alone names nothing.
		"Are you sure?":      "",
		"Star Trek episodes": "",
		"Portal":             "",
		"Admin":              "",
	} {
		if got := slug(Identify(Page{Header: http.Header{}, Title: title})); got != want {
			t.Errorf("title %q: got %q, want %q", title, got, want)
		}
	}
	for body, want := range map[string]string{
		`<img src="/icon.svg" width="100" alt="NPMplus" />`:                               "npmplus",
		`<meta name="grv_csrf_token" content="abc" /><title></title>`:                     "teleport",
		`<meta name="oauth-client-id" content="webui" /><title>Portal</title>`:            "stalwart",
		`<meta name="description" content="admin - ioBroker" /><title>Admin</title>`:      "iobroker",
		`<title></title><script>$('title').text('SFTPGo WebClient - '+$.t('x'))</script>`: "sftpgo",
		`<meta property="og:site_name" content="NocoDB">`:                                 "nocodb",
		`<meta property="og:platform" content="PeerTube">`:                                "peertube",
		`<meta name="generator" content="Odoo"/>`:                                         "odoo",
		`<title>TREK</title>`: "trek",
		`<meta name="apple-mobile-web-app-title" content="Sure">`:         "sure",
		`<meta name="apple-mobile-web-app-title" content="DiscoPanel" />`: "discopanel",
		`bg = localStorage.getItem('comfy-splash-bg')`:                    "comfyui",
	} {
		if got := slug(Identify(Page{Header: http.Header{}, Body: body})); got != want {
			t.Errorf("page %q: got %q, want %q", body, got, want)
		}
	}
}

func TestAppsAreWellFormed(t *testing.T) {
	seen := map[string]bool{}
	cats := map[string]bool{}
	for _, c := range Categories {
		cats[c] = true
	}
	for _, a := range Apps {
		if a.Slug == "" || a.Name == "" || seen[a.Slug] {
			t.Errorf("bad or duplicate app %+v", a)
		}
		seen[a.Slug] = true
		if !cats[a.Category] {
			t.Errorf("%s: unknown category %q", a.Slug, a.Category)
		}
		if len(a.Titles)+len(a.Realms)+len(a.Headers)+len(a.Body) == 0 {
			t.Errorf("%s: nothing to recognise it by", a.Slug)
		}
	}
	for kind, s := range SourceApps {
		if AppBySlug(s) == nil {
			t.Errorf("source kind %s maps to unknown app %s", kind, s)
		}
	}
	for _, m := range []map[string]string{AppSources, AppMedia} { // decision 0079
		for app := range m {
			if AppBySlug(app) == nil {
				t.Errorf("unknown app %s read as a source or media app", app)
			}
		}
	}
}

func TestByGuestName(t *testing.T) {
	for name, want := range map[string]string{
		"sonarr": "sonarr", "Sonarr-4K": "sonarr", "lxc-grafana": "grafana", "actualbudget": "actual",
		"immich": "immich", "media-01": "", "shop-site": "", "pve": "proxmox",
		"wud": "whats-up-docker", "watchtower": "watchtower", "gluetun": "gluetun", "argocd": "argo-cd", // decision 0078
		"paperless-ai": "paperless-ai", "pve-ups": "pve-ups", "nginx-ui": "nginx-ui", "pmg": "proxmox-mail-gateway", "netboot.xyz": "netbootxyz", // decision 0165
	} {
		if got := slug(ByGuestName(name)); got != want {
			t.Errorf("%s: got %q, want %q", name, got, want)
		}
	}
}

// A link added by hand is recognised by its name, else its host name; never by an address alone.
func TestByLink(t *testing.T) {
	for _, c := range []struct{ name, url, want string }{
		{"Home Assistant", "http://10.0.0.20:8123", "home-assistant"},
		{"My Home Assistant", "http://10.0.0.20:8123", "home-assistant"},
		{"HA", "http://10.0.0.20:8123", "home-assistant"},
		{"House", "http://homeassistant.lan:8123", "home-assistant"},
		{"House", "https://ha.example.com", "home-assistant"},
		{"Shows", "http://sonarr-4k.lan", "sonarr"},
		{"House", "http://10.0.0.20:8123", ""},
		{"HA Proxy", "http://10.0.0.21", ""},
		{"Router admin", "https://10.0.0.1", ""},
		{"", "::bad", ""},
	} {
		if got := slug(ByLink(c.name, c.url)); got != c.want {
			t.Errorf("%q %q: got %q, want %q", c.name, c.url, got, c.want)
		}
	}
}

func TestNameFromTitle(t *testing.T) {
	for in, want := range map[string]string{
		"corner-shop":          "corner-shop",
		"Login - Bookshelf":    "Bookshelf",
		"Recipes | Sign in":    "Recipes",
		"Login":                "",
		"Bad Request (400)":    "",
		"404 Not Found":        "",
		"Index of /":           "",
		"10.0.0.5":             "",
		"":                     "",
		"FastAPI - Swagger UI": "",
	} {
		if got := NameFromTitle(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

func TestParseHTMLIcons(t *testing.T) {
	p := pageOf(t, "grafana-login.html", "http://10.0.0.5:3000/login")
	if p.Title != "Grafana" {
		t.Errorf("title %q", p.Title)
	}
	// <base href="/">, apple-touch-icon first, mask-icon ignored.
	want := []string{"http://10.0.0.5:3000/public/build/img/apple-touch-icon.png", "http://10.0.0.5:3000/public/build/img/fav32.png"}
	if len(p.Icons) != len(want) || p.Icons[0] != want[0] || p.Icons[1] != want[1] {
		t.Errorf("icons %v, want %v", p.Icons, want)
	}
	im := pageOf(t, "immich.html", "http://10.0.0.7:2283/")
	if len(im.Icons) == 0 || im.Icons[0] != "http://10.0.0.7:2283/icon.svg" {
		t.Errorf("immich icons %v (svg first)", im.Icons)
	}
	// An icon on another host is never fetched.
	if fa := pageOf(t, "fastapi-docs.html", "http://10.0.0.8:8191/docs"); len(fa.Icons) != 0 {
		t.Errorf("off-host icon kept: %v", fa.Icons)
	}
}

func TestImageType(t *testing.T) {
	for in, want := range map[string]string{
		"\x89PNG\r\n\x1a\nrest": "image/png",
		"\x00\x00\x01\x00ico":   "image/x-icon",
		"GIF89a..":              "image/gif",
		"<svg xmlns='http://www.w3.org/2000/svg'>": "image/svg+xml",
		"<?xml version='1.0'?>\n<svg>":             "image/svg+xml",
		"<!doctype html><html>":                    "",
		"{\"json\": true}":                         "",
	} {
		if got := ImageType([]byte(in)); got != want {
			t.Errorf("%q: got %q, want %q", in[:min(len(in), 12)], got, want)
		}
	}
}
