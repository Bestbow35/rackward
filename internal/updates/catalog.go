package updates

import "strings"

// Product is something Rackward knows how to look up (decision 0034): where
// its newest release is published and its name in NVD's CPE dictionary.
type Product struct {
	ID   string
	Name string
	// OS names a device reports (Device.OS), media app kinds, DNS server kinds,
	// and web apps by their slug on the start page (home.Apps, decision 0147).
	OS, Media, DNS, Web []string
	// Feed is where the newest release is read when online checks are on:
	// "github:<owner>/<repo>" (latest release), "mikrotik:routeros",
	// "openwrt", "plex:server", "codeberg:<owner>/<repo>". "" when only the system itself knows (Proxmox, TrueNAS,
	// UniFi report their own updates) or nobody publishes one.
	Feed string
	// Lines: every major version is a product of its own, kept up to date next
	// to the others (InfluxDB 2 and 3): only its own line's releases are newer.
	Lines bool
	// From: the first version that is this product. An older one had another
	// name and releases of its own (Overseerr before Seerr 3).
	From string
	// CPE is "<part>:<vendor>:<product>" in NVD's dictionary ("" = not there).
	// Checked against NVD on 2026-11-26, the web apps on 2026-12-27.
	CPE string
}

// Products is every product Rackward looks up. Systems that report their own
// updates need no feed; products not listed are shown with the version they
// run and "not known" for the newest.
var Products = []Product{
	{ID: "routeros", Name: "RouterOS", OS: []string{"RouterOS"}, Feed: "mikrotik:routeros", CPE: "o:mikrotik:routeros"},
	{ID: "swos", Name: "SwitchOS", OS: []string{"SwOS"}},
	{ID: "openwrt", Name: "OpenWrt", OS: []string{"OpenWrt"}, Feed: "openwrt", CPE: "o:openwrt:openwrt"},
	{ID: "opnsense", Name: "OPNsense", OS: []string{"OPNsense"}, Feed: "github:opnsense/core", CPE: "a:opnsense:opnsense"},
	{ID: "pfsense", Name: "pfSense", OS: []string{"pfSense"}, CPE: "a:netgate:pfsense"},
	{ID: "fritzos", Name: "FRITZ!OS", OS: []string{"FRITZ!OS"}},                 // the box reports its own updates (decision 0080)
	{ID: "linksys", Name: "Linksys firmware", OS: []string{"Linksys firmware"}}, // each node reports its own (decision 0137)
	{ID: "edgeos", Name: "EdgeOS", OS: []string{"EdgeOS"}},                      // it reports its own updates (decision 0180)
	{ID: "proxmox-ve", Name: "Proxmox VE", OS: []string{"Proxmox VE"}, CPE: "a:proxmox:virtual_environment"},
	{ID: "truenas", Name: "TrueNAS", OS: []string{"TrueNAS"}},
	{ID: "dsm", Name: "Synology DSM", OS: []string{"DSM"}, CPE: "o:synology:diskstation_manager"},
	{ID: "unraid", Name: "Unraid", OS: []string{"Unraid"}, CPE: "o:unraid:unraid"},
	{ID: "unifi-os", Name: "UniFi OS", OS: []string{"UniFi OS"}},
	{ID: "sonarr", Name: "Sonarr", Media: []string{"sonarr"}, Feed: "github:Sonarr/Sonarr", CPE: "a:sonarr:sonarr"},
	{ID: "radarr", Name: "Radarr", Media: []string{"radarr"}, Feed: "github:Radarr/Radarr"},
	{ID: "holyarrs", Name: "HolyArrs", Media: []string{"holyarrs"}, Feed: "github:HolyArrs/HolyArrs"},
	{ID: "lidarr", Name: "Lidarr", Media: []string{"lidarr"}, Feed: "github:Lidarr/Lidarr"},
	{ID: "navidrome", Name: "Navidrome", Media: []string{"navidrome"}, Feed: "github:navidrome/navidrome", CPE: "a:navidrome:navidrome"},
	{ID: "chaptarr", Name: "Chaptarr", Media: []string{"chaptarr"}, Feed: "github:Chaptarr/chaptarr"},
	{ID: "audiobookshelf", Name: "Audiobookshelf", Media: []string{"audiobookshelf"}, Web: []string{"audiobookshelf"}, Feed: "github:advplyr/audiobookshelf", CPE: "a:audiobookshelf:audiobookshelf"},
	{ID: "prowlarr", Name: "Prowlarr", Media: []string{"prowlarr"}, Feed: "github:Prowlarr/Prowlarr"},
	{ID: "flaresolverr", Name: "FlareSolverr", Media: []string{"flaresolverr"}, Web: []string{"flaresolverr"}, Feed: "github:FlareSolverr/FlareSolverr"},
	{ID: "qbittorrent", Name: "qBittorrent", Media: []string{"qbittorrent"}, CPE: "a:qbittorrent:qbittorrent"},
	{ID: "sabnzbd", Name: "SABnzbd", Media: []string{"sabnzbd"}, Web: []string{"sabnzbd"}, Feed: "github:sabnzbd/sabnzbd", CPE: "a:sabnzbd:sabnzbd"},
	{ID: "bazarr", Name: "Bazarr", Media: []string{"bazarr"}, Feed: "github:morpheus65535/bazarr", CPE: "a:bazarr:bazarr"},
	{ID: "plex", Name: "Plex Media Server", Media: []string{"plex"}, Web: []string{"plex"}, Feed: "plex:server", CPE: "a:plex:media_server"},
	{ID: "jellyfin", Name: "Jellyfin", Media: []string{"jellyfin"}, Web: []string{"jellyfin"}, Feed: "github:jellyfin/jellyfin", CPE: "a:jellyfin:jellyfin"},
	{ID: "emby", Name: "Emby", Media: []string{"emby"}, Web: []string{"emby"}, Feed: "github:MediaBrowser/Emby.Releases", CPE: "a:emby:emby"},
	{ID: "tofa", Name: "Tofa", Media: []string{"tofa"}}, // no public list of releases: Tofa says itself when there is one
	{ID: "pihole", Name: "Pi-hole", DNS: []string{"pihole"}, CPE: "a:pi-hole:pi-hole"},
	{ID: "adguard", Name: "AdGuard Home", DNS: []string{"adguard"}, Feed: "github:AdguardTeam/AdGuardHome", CPE: "a:adguard:adguardhome"},
	{ID: "technitium", Name: "Technitium DNS", DNS: []string{"technitium"}, Feed: "github:TechnitiumSoftware/DnsServer", CPE: "a:technitium:dnsserver"},
	{ID: "telltaledns", Name: "TelltaleDNS", DNS: []string{"telltaledns"}, Feed: "github:paimonsoror/telltaledns"},
	// Web apps that say their version themselves, or to the login of their Home widget (decision 0147).
	{ID: "actual", Name: "Actual Budget", Web: []string{"actual"}, Feed: "github:actualbudget/actual", CPE: "a:actualbudget:actual"},
	{ID: "alertmanager", Name: "Alertmanager", Web: []string{"alertmanager"}, Feed: "github:prometheus/alertmanager"},
	{ID: "evcc", Name: "evcc", Web: []string{"evcc"}, Feed: "github:evcc-io/evcc"},
	{ID: "forgejo", Name: "Forgejo", Web: []string{"forgejo"}, Feed: "codeberg:forgejo/forgejo", CPE: "a:forgejo:forgejo"},
	{ID: "frigate", Name: "Frigate", Web: []string{"frigate"}, Feed: "github:blakeblackshear/frigate", CPE: "a:frigate:frigate"},
	{ID: "gitea", Name: "Gitea", Web: []string{"gitea"}, Feed: "github:go-gitea/gitea", CPE: "a:gitea:gitea"},
	{ID: "gotify", Name: "Gotify", Web: []string{"gotify"}, Feed: "github:gotify/server", CPE: "a:gotify:server"},
	{ID: "grafana", Name: "Grafana", Web: []string{"grafana"}, Feed: "github:grafana/grafana", CPE: "a:grafana:grafana"},
	{ID: "home-assistant", Name: "Home Assistant", Web: []string{"home-assistant"}, Feed: "github:home-assistant/core", CPE: "a:home-assistant:home-assistant"},
	{ID: "immich", Name: "Immich", Web: []string{"immich"}, Feed: "github:immich-app/immich", CPE: "a:futo:immich"},
	{ID: "influxdb", Name: "InfluxDB", Web: []string{"influxdb"}, Feed: "github:influxdata/influxdb", Lines: true, CPE: "a:influxdata:influxdb"},
	{ID: "linkding", Name: "Linkding", Web: []string{"linkding"}, Feed: "github:sissbruecker/linkding"},
	{ID: "mealie", Name: "Mealie", Web: []string{"mealie"}, Feed: "github:mealie-recipes/mealie", CPE: "a:mealie:mealie"},
	{ID: "nextcloud", Name: "Nextcloud", Web: []string{"nextcloud"}, Feed: "github:nextcloud/server", CPE: "a:nextcloud:nextcloud_server"},
	{ID: "ollama", Name: "Ollama", Web: []string{"ollama"}, Feed: "github:ollama/ollama", CPE: "a:ollama:ollama"},
	{ID: "open-webui", Name: "Open WebUI", Web: []string{"open-webui"}, Feed: "github:open-webui/open-webui", CPE: "a:openwebui:open_webui"},
	{ID: "paperless", Name: "Paperless-ngx", Web: []string{"paperless"}, Feed: "github:paperless-ngx/paperless-ngx"},
	{ID: "portainer", Name: "Portainer", Web: []string{"portainer"}, Feed: "github:portainer/portainer", CPE: "a:portainer:portainer"},
	{ID: "prometheus", Name: "Prometheus", Web: []string{"prometheus"}, Feed: "github:prometheus/prometheus", CPE: "a:prometheus:prometheus"},
	{ID: "romm", Name: "RomM", Web: []string{"romm"}, Feed: "github:rommapp/romm", CPE: "a:romm.app:romm"},
	{ID: "seerr", Name: "Seerr", Media: []string{"seerr"}, Web: []string{"seerr"}, Feed: "github:seerr-team/seerr", From: "3", CPE: "a:seerr:seerr"},
	{ID: "stirling-pdf", Name: "Stirling-PDF", Web: []string{"stirling-pdf"}, Feed: "github:Stirling-Tools/Stirling-PDF", CPE: "a:stirling:stirling_pdf"},
	{ID: "syncthing", Name: "Syncthing", Web: []string{"syncthing"}, Feed: "github:syncthing/syncthing"},
	{ID: "vaultwarden", Name: "Vaultwarden", Web: []string{"vaultwarden"}, Feed: "github:dani-garcia/vaultwarden", CPE: "a:dani-garcia:vaultwarden"},
	{ID: "vikunja", Name: "Vikunja", Web: []string{"vikunja"}, Feed: "github:go-vikunja/vikunja", CPE: "a:vikunja:vikunja"},
}

// KindWeb is a web app that said its version itself (internal/appver).
const KindWeb = "web"

// FeedFor is where the newest release for a running version is read: Feed,
// for a product with Lines with "@<major>" behind it.
func (p *Product) FeedFor(version string) string {
	if p.Feed == "" || (p.From != "" && Compare(version, p.From) < 0) {
		return ""
	}
	if !p.Lines {
		return p.Feed
	}
	if m := Major(version); m != "" {
		return p.Feed + "@" + m
	}
	return ""
}

// Major is a version's first number: "2.10.3" → "2".
func Major(version string) string {
	if n := parts(version); len(n) > 0 && isNum(n[0]) {
		return n[0]
	}
	return ""
}

// ProductFor returns the product a version belongs to: kind is
// diff's version kind ("os", "app"), "media" or KindWeb, name the OS, the DNS
// kind, the media kind or the web app's slug.
func ProductFor(kind, name string) *Product {
	for i := range Products {
		p := &Products[i]
		var list []string
		switch kind {
		case "os":
			list = p.OS
		case "app":
			list = p.DNS
		case "media":
			list = p.Media
		case KindWeb:
			list = p.Web
		}
		for _, n := range list {
			if strings.EqualFold(n, name) {
				return p
			}
		}
	}
	return nil
}

// FeedKey is the cache key of a product's newest-release lookup.
func FeedKey(feed string) string { return "feed:" + feed }

// CVEKey is the cache key of a product's CVE list.
func CVEKey(cpe string) string { return "cve:" + cpe }

// ImageKey is the cache key of an image's registry lookup.
func ImageKey(im Image) string { return "image:" + im.Ref() }
