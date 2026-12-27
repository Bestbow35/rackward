package updates

import "strings"

// Product is something Rackward knows how to look up (decision 0034): where
// its newest release is published and its name in NVD's CPE dictionary.
type Product struct {
	ID   string
	Name string
	// OS names a device reports (Device.OS), media app kinds, DNS server kinds.
	OS, Media, DNS []string
	// Feed is where the newest release is read when online checks are on:
	// "github:<owner>/<repo>" (latest release), "mikrotik:routeros",
	// "openwrt", "plex:server". "" when only the system itself knows (Proxmox, TrueNAS,
	// UniFi report their own updates) or nobody publishes one.
	Feed string
	// CPE is "<part>:<vendor>:<product>" in NVD's dictionary ("" = not there).
	// Checked against NVD on 2026-11-26.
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
	{ID: "audiobookshelf", Name: "Audiobookshelf", Media: []string{"audiobookshelf"}, Feed: "github:advplyr/audiobookshelf", CPE: "a:audiobookshelf:audiobookshelf"},
	{ID: "prowlarr", Name: "Prowlarr", Media: []string{"prowlarr"}, Feed: "github:Prowlarr/Prowlarr"},
	{ID: "flaresolverr", Name: "FlareSolverr", Media: []string{"flaresolverr"}, Feed: "github:FlareSolverr/FlareSolverr"},
	{ID: "qbittorrent", Name: "qBittorrent", Media: []string{"qbittorrent"}, CPE: "a:qbittorrent:qbittorrent"},
	{ID: "sabnzbd", Name: "SABnzbd", Media: []string{"sabnzbd"}, Feed: "github:sabnzbd/sabnzbd", CPE: "a:sabnzbd:sabnzbd"},
	{ID: "bazarr", Name: "Bazarr", Media: []string{"bazarr"}, Feed: "github:morpheus65535/bazarr", CPE: "a:bazarr:bazarr"},
	{ID: "plex", Name: "Plex Media Server", Media: []string{"plex"}, Feed: "plex:server", CPE: "a:plex:media_server"},
	{ID: "jellyfin", Name: "Jellyfin", Media: []string{"jellyfin"}, Feed: "github:jellyfin/jellyfin", CPE: "a:jellyfin:jellyfin"},
	{ID: "emby", Name: "Emby", Media: []string{"emby"}, Feed: "github:MediaBrowser/Emby.Releases", CPE: "a:emby:emby"},
	{ID: "tofa", Name: "Tofa", Media: []string{"tofa"}}, // no public list of releases: Tofa says itself when there is one
	{ID: "pihole", Name: "Pi-hole", DNS: []string{"pihole"}, CPE: "a:pi-hole:pi-hole"},
	{ID: "adguard", Name: "AdGuard Home", DNS: []string{"adguard"}, Feed: "github:AdguardTeam/AdGuardHome", CPE: "a:adguard:adguardhome"},
	{ID: "technitium", Name: "Technitium DNS", DNS: []string{"technitium"}, Feed: "github:TechnitiumSoftware/DnsServer", CPE: "a:technitium:dnsserver"},
}

// ProductFor returns the product a version belongs to: kind is
// diff's version kind ("os", "app") or "media", name the OS, the DNS kind
// or the media kind.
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
