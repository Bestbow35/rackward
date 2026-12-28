// Package icons holds the app icons bundled into the binary (M32, decision
// 0065): homarr-labs/dashboard-icons (Apache-2.0) at ICONS_REF, only for the
// apps Rackward recognises, written by `make icons` (tools/icons). Icons are
// never fetched at run time.
package icons

import (
	"bytes"
	"embed"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
)

// Ref is the dashboard-icons commit the set comes from (ICONS_REF); it
// versions the icons' URLs.
const Ref = "a3b1928c"

// MaxSVG: a bigger SVG is bundled as the PNG instead.
const MaxSVG = 256 << 10

// Names maps a recognised app (internal/home) to its dashboard-icons name
// where the two differ.
var Names = map[string]string{
	"pihole":         "pi-hole",
	"adguard":        "adguard-home",
	"uptimekuma":     "uptime-kuma",
	"proxmox-backup": "proxmox-backup-server",
	"esxi":           "vmware-esxi",
	"routeros":       "mikrotik",
	"swos":           "mikrotik",
	"wg-easy":        "wireguard",
	"tubearchivist":  "tube-archivist",
	"zwave-js-ui":    "z-wave-js-ui",
	"actual":         "actual-budget",
	"tandoor":        "tandoor-recipes",
	"woodpecker":     "woodpecker-ci",
	"crafty":         "crafty-controller",
	"docker":         "docker-engine", // the blue whale
	"pelican":        "pelican-panel",
	// Decision 0165. Proxmox's other two products have no icon of their own in the set.
	"hermes-agent":               "hermes-agent-alt", // with a variant for dark backgrounds
	"anythingllm":                "anything-llm",
	"openobserve":                "open-observe",
	"joplin-server":              "joplin",
	"rocketchat":                 "rocket-chat",
	"proxmox-datacenter-manager": "proxmox",
	"proxmox-mail-gateway":       "proxmox",
}

// Extra are icons of what a custom media app usually is (decision 0138): a chat service's bot, or a script. No app
// Rackward recognises, so only the picker offers them.
var Extra = []string{"discord", "matrix", "python", "signal", "slack", "telegram", "whatsapp"}

// Cluster are icons of what runs in a Kubernetes cluster beside the apps: databases, queues, its own parts (decision 0143).
// The picker offers them too.
var Cluster = []string{"ceph", "cert-manager", "cilium", "clickhouse", "cloudflared", "coredns", "couchdb", "elasticsearch", "etcd", "flux-cd", "garage",
	"haproxy", "infisical", "istio", "kafka", "kong", "kubernetes", "kyverno", "loki", "longhorn", "mailhog", "mailpit", "mariadb", "meilisearch", "metallb",
	"mongodb", "mosquitto", "mysql", "neo4j", "nvidia", "opensearch", "postfix", "postgresql", "qdrant", "rabbitmq", "redis", "renovate", "rook", "tailscale", //nolint:misspell // the MQTT broker is called that
	"tempo", "thanos", "typesense", "valkey", "velero", "victoriametrics"}

// Sources are icons of what Rackward reads that is no app of its own on Home (decision 0144).
var Sources = []string{"caddy", "cisco", "docker", "linksys", "nut", "unifi-drive"}

// Icon is one bundled icon.
type Icon struct {
	App     string   `json:"app"`               // the recognised app's slug, or one of Extra, Cluster or Sources
	Name    string   `json:"name"`              // dashboard-icons name
	Aliases []string `json:"aliases,omitempty"` // for the picker's search
	Type    string   `json:"type"`              // svg | png
	// OnDark: a separate variant for dark backgrounds (the main one is for
	// light backgrounds).
	OnDark bool `json:"on_dark,omitempty"`
}

// File is an icon's file name; dark = the variant for dark backgrounds.
func (i Icon) File(dark bool) string {
	if dark && i.OnDark {
		return i.App + ".ondark." + i.Type
	}
	return i.App + "." + i.Type
}

//go:embed bundled
var files embed.FS

var (
	once  sync.Once
	index []Icon
	byApp map[string]Icon
)

func load() {
	once.Do(func() {
		byApp = map[string]Icon{}
		b, err := files.ReadFile("bundled/index.json")
		if err != nil {
			return
		}
		if json.Unmarshal(b, &index) != nil {
			index = nil
			return
		}
		for _, i := range index {
			byApp[i.App] = i
		}
	})
}

// All lists the bundled icons, sorted by app.
func All() []Icon { load(); return slices.Clone(index) }

// ForApp returns an app's bundled icon.
func ForApp(app string) (Icon, bool) { load(); i, ok := byApp[app]; return i, ok }

// Data returns an app's icon bytes and content type; dark asks for the
// variant for dark backgrounds (the main one when there's none).
func Data(app string, dark bool) ([]byte, string, error) {
	i, ok := ForApp(app)
	if !ok {
		return nil, "", errors.New("no bundled icon")
	}
	b, err := files.ReadFile("bundled/" + i.File(dark))
	if err != nil {
		return nil, "", err
	}
	return b, ContentType(i.Type), nil
}

// ContentType of an icon type.
func ContentType(t string) string {
	if t == "svg" {
		return "image/svg+xml"
	}
	return "image/" + t
}

// Search finds icons by app, name or alias (the picker).
func Search(q string, limit int) []Icon {
	load()
	q = strings.ToLower(strings.TrimSpace(q))
	var exact, rest []Icon
	for _, i := range index {
		hay := append([]string{i.App, i.Name}, i.Aliases...)
		hit, first := false, false
		for _, h := range hay {
			h = strings.ToLower(h)
			if q == "" || strings.Contains(h, q) {
				hit = true
				first = first || strings.HasPrefix(h, q)
			}
		}
		switch {
		case first:
			exact = append(exact, i)
		case hit:
			rest = append(rest, i)
		}
	}
	out := append(exact, rest...)
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

// CheckSVG refuses an SVG that could run or load anything: scripts, event
// handlers, foreignObject, references outside the file, DTDs and entities.
// Bundled icons are checked by a test; uploads when they're stored.
func CheckSVG(b []byte) error {
	d := xml.NewDecoder(bytes.NewReader(b))
	d.Strict = true
	root := true
	for {
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("not a well-formed SVG: %w", err)
		}
		switch t := tok.(type) {
		case xml.Directive:
			return errors.New("an SVG with a DTD or entities")
		case xml.ProcInst:
			if t.Target != "xml" {
				return errors.New("an SVG with a processing instruction")
			}
		case xml.StartElement:
			name := strings.ToLower(t.Name.Local)
			if root && name != "svg" {
				return errors.New("not an SVG")
			}
			root = false
			switch name {
			case "script", "foreignobject", "iframe", "embed", "object", "handler", "listener":
				return fmt.Errorf("an SVG with <%s>", t.Name.Local)
			}
			for _, a := range t.Attr {
				an := strings.ToLower(a.Name.Local)
				v := strings.ToLower(strings.TrimSpace(a.Value))
				switch {
				case strings.HasPrefix(an, "on"):
					return fmt.Errorf("an SVG with an event handler (%s)", a.Name.Local)
				case an == "href" || an == "src":
					if !strings.HasPrefix(v, "#") && !strings.HasPrefix(v, "data:image/png") && !strings.HasPrefix(v, "data:image/jpeg") {
						return fmt.Errorf("an SVG that refers outside itself (%s)", short(a.Value))
					}
				case externalURL(v):
					return fmt.Errorf("an SVG that refers outside itself (%s)", short(a.Value))
				}
			}
		case xml.CharData:
			if externalURL(strings.ToLower(string(t))) || strings.Contains(strings.ToLower(string(t)), "@import") {
				return errors.New("an SVG style that loads something")
			}
		}
	}
	if root {
		return errors.New("not an SVG")
	}
	return nil
}

// externalURL: a url(...) that isn't a fragment or an inline image.
func externalURL(v string) bool {
	for {
		i := strings.Index(v, "url(")
		if i < 0 {
			return strings.Contains(v, "javascript:")
		}
		v = v[i+4:]
		u := strings.TrimLeft(v, " '\"")
		if !strings.HasPrefix(u, "#") && !strings.HasPrefix(u, "data:image/png") && !strings.HasPrefix(u, "data:image/jpeg") {
			return true
		}
	}
}

func short(s string) string {
	if len(s) > 40 {
		return s[:40] + "…"
	}
	return s
}
