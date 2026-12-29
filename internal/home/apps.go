package home

import (
	"net"
	"net/url"
	"regexp"
	"strings"
)

// Categories group tiles on the start page, in this order.
const (
	CatMedia        = "Media"
	CatDownloads    = "Downloads"
	CatHome         = "Home & IoT"
	CatFiles        = "Files & photos"
	CatProductivity = "Productivity"
	CatNetwork      = "Network"
	CatInfra        = "Infrastructure"
	CatMonitoring   = "Monitoring"
	CatSecurity     = "Security"
	CatDev          = "Development"
	CatGames        = "Games"
	CatOther        = "Other"
)

// Categories lists every category in display order.
var Categories = []string{CatMedia, CatDownloads, CatHome, CatFiles, CatProductivity, CatNetwork, CatInfra,
	CatMonitoring, CatSecurity, CatDev, CatGames, CatOther}

// App is a fingerprint: how a common homelab app is recognised from what its
// web page answers (decision 0024). Never from a port alone.
type App struct {
	Slug     string
	Name     string
	Category string
	// Path is appended to the service's base URL to open the app (Plex: "/web").
	Path string
	// Hidden: a metrics endpoint, not something to open; hidden by default.
	Hidden bool

	Titles  []string // whole words in the page title, any case
	Realms  []string // in a WWW-Authenticate realm, any case
	Headers []string // "Name" (present) or "Name=value part" (any case)
	Body    []string // exact substrings of the page
	Names   []string // guest names (tokens) that mean this app; default the slug
}

// Apps are the fingerprints, most specific first within each kind of match.
var Apps = []App{
	// Infrastructure
	{Slug: "proxmox-backup", Name: "Proxmox Backup Server", Category: CatInfra, Titles: []string{"Proxmox Backup Server"}, Names: []string{"pbs"}},
	{Slug: "proxmox", Name: "Proxmox VE", Category: CatInfra, Titles: []string{"Proxmox Virtual Environment"}, Names: []string{"pve", "proxmox"}},
	{Slug: "truenas", Name: "TrueNAS", Category: CatInfra, Titles: []string{"TrueNAS"}},
	{Slug: "unraid", Name: "Unraid", Category: CatInfra, Body: []string{"/webGui/"}},
	{Slug: "synology", Name: "Synology DSM", Category: CatInfra, Titles: []string{"Synology DiskStation", "Synology"}, Body: []string{"SYNO.SDS"}, Names: []string{"dsm"}},
	{Slug: "qnap", Name: "QNAP QTS", Category: CatInfra, Titles: []string{"QTS", "QuTS hero"}},
	{Slug: "openmediavault", Name: "openmediavault", Category: CatInfra, Titles: []string{"openmediavault"}, Names: []string{"omv"}},
	{Slug: "xen-orchestra", Name: "Xen Orchestra", Category: CatInfra, Titles: []string{"Xen Orchestra"}, Names: []string{"xo"}},
	{Slug: "esxi", Name: "VMware ESXi", Category: CatInfra, Titles: []string{"VMware ESXi", "ESXi"}},
	{Slug: "portainer", Name: "Portainer", Category: CatInfra, Titles: []string{"Portainer"}},
	{Slug: "dockge", Name: "Dockge", Category: CatInfra, Titles: []string{"Dockge"}},
	{Slug: "komodo", Name: "Komodo", Category: CatInfra, Titles: []string{"Komodo"}},
	{Slug: "rancher", Name: "Rancher", Category: CatInfra, Titles: []string{"Rancher"}},
	{Slug: "cockpit", Name: "Cockpit", Category: CatInfra, Titles: []string{"Cockpit"}, Body: []string{"cockpit/static"}},
	{Slug: "webmin", Name: "Webmin", Category: CatInfra, Titles: []string{"Webmin"}},
	{Slug: "idrac", Name: "iDRAC", Category: CatInfra, Titles: []string{"iDRAC", "Integrated Dell Remote Access Controller"}},
	{Slug: "ilo", Name: "iLO", Category: CatInfra, Titles: []string{"iLO"}},
	{Slug: "guacamole", Name: "Guacamole", Category: CatInfra, Titles: []string{"Guacamole"}, Names: []string{"guac"}},
	{Slug: "meshcentral", Name: "MeshCentral", Category: CatInfra, Titles: []string{"MeshCentral"}},
	{Slug: "kasm", Name: "Kasm Workspaces", Category: CatInfra, Titles: []string{"Kasm Workspaces", "Kasm"}},
	{Slug: "duplicati", Name: "Duplicati", Category: CatInfra, Titles: []string{"Duplicati"}},
	{Slug: "kopia", Name: "Kopia", Category: CatInfra, Titles: []string{"Kopia", "KopiaUI"}},
	{Slug: "urbackup", Name: "UrBackup", Category: CatInfra, Titles: []string{"UrBackup"}},
	{Slug: "backrest", Name: "Backrest", Category: CatInfra, Titles: []string{"Backrest"}},
	{Slug: "cups", Name: "CUPS", Category: CatInfra, Titles: []string{"CUPS"}},

	// Network
	{Slug: "pihole", Name: "Pi-hole", Category: CatNetwork, Titles: []string{"Pi-hole"}, Names: []string{"pihole", "pi-hole"}},
	{Slug: "adguard", Name: "AdGuard Home", Category: CatNetwork, Titles: []string{"AdGuard Home"}, Names: []string{"adguard", "adguardhome"}},
	{Slug: "technitium", Name: "Technitium DNS", Category: CatNetwork, Titles: []string{"Technitium DNS Server", "Technitium"}},
	{Slug: "telltaledns", Name: "TelltaleDNS", Category: CatNetwork, Titles: []string{"TelltaleDNS"}, Names: []string{"telltaledns", "telltale"}},
	{Slug: "nginx-proxy-manager", Name: "Nginx Proxy Manager", Category: CatNetwork, Titles: []string{"Nginx Proxy Manager"}, Names: []string{"npm", "nginxproxymanager"}},
	{Slug: "traefik", Name: "Traefik", Category: CatNetwork, Titles: []string{"Traefik"}},
	{Slug: "zoraxy", Name: "Zoraxy", Category: CatNetwork, Titles: []string{"Zoraxy"}},
	{Slug: "opnsense", Name: "OPNsense", Category: CatNetwork, Titles: []string{"OPNsense"}},
	{Slug: "pfsense", Name: "pfSense", Category: CatNetwork, Titles: []string{"pfSense"}},
	{Slug: "openwrt", Name: "OpenWrt", Category: CatNetwork, Titles: []string{"LuCI", "OpenWrt"}, Body: []string{"/luci-static/"}},
	{Slug: "edgeos", Name: "EdgeRouter", Category: CatNetwork, Titles: []string{"EdgeOS"}},
	{Slug: "unifi", Name: "UniFi", Category: CatNetwork, Titles: []string{"UniFi OS", "UniFi Network", "UniFi"}},
	{Slug: "omada", Name: "Omada Controller", Category: CatNetwork, Titles: []string{"Omada Controller", "Omada"}},
	{Slug: "routeros", Name: "MikroTik RouterOS", Category: CatNetwork, Titles: []string{"RouterOS"}},
	{Slug: "swos", Name: "MikroTik SwitchOS", Category: CatNetwork, Titles: []string{"SwOS", "SwitchOS"}},
	{Slug: "wg-easy", Name: "WireGuard", Category: CatNetwork, Titles: []string{"WireGuard"}, Names: []string{"wireguard", "wg"}},
	{Slug: "headscale", Name: "Headscale", Category: CatNetwork, Titles: []string{"Headscale", "headplane"}},
	{Slug: "netbox", Name: "NetBox", Category: CatNetwork, Titles: []string{"NetBox"}},
	{Slug: "phpipam", Name: "phpIPAM", Category: CatNetwork, Titles: []string{"phpIPAM"}},
	{Slug: "speedtest-tracker", Name: "Speedtest Tracker", Category: CatNetwork, Titles: []string{"Speedtest Tracker"}},
	{Slug: "librespeed", Name: "LibreSpeed", Category: CatNetwork, Titles: []string{"LibreSpeed"}},
	{Slug: "myspeed", Name: "MySpeed", Category: CatNetwork, Titles: []string{"MySpeed"}},
	{Slug: "rackward", Name: "Rackward", Category: CatNetwork, Titles: []string{"Rackward"}},
	{Slug: "nginx", Name: "nginx", Category: CatOther, Titles: []string{"Welcome to nginx"}},
	{Slug: "apache", Name: "Apache", Category: CatOther, Titles: []string{"Apache2 Ubuntu Default Page", "Apache2 Debian Default Page", "Apache HTTP Server Test Page"}},

	// Media
	{Slug: "plex", Name: "Plex", Category: CatMedia, Path: "/web", Headers: []string{"X-Plex-Protocol"}, Titles: []string{"Plex"}},
	{Slug: "jellyfin", Name: "Jellyfin", Category: CatMedia, Titles: []string{"Jellyfin"}},
	{Slug: "emby", Name: "Emby", Category: CatMedia, Titles: []string{"Emby"}},
	{Slug: "tofa", Name: "Tofa", Category: CatMedia, Titles: []string{"Tofa"}},
	{Slug: "jellyseerr", Name: "Jellyseerr", Category: CatMedia, Titles: []string{"Jellyseerr"}},
	{Slug: "overseerr", Name: "Overseerr", Category: CatMedia, Titles: []string{"Overseerr"}},
	{Slug: "seerr", Name: "Seerr", Category: CatMedia, Titles: []string{"Seerr"}},
	{Slug: "ombi", Name: "Ombi", Category: CatMedia, Titles: []string{"Ombi"}},
	{Slug: "tautulli", Name: "Tautulli", Category: CatMedia, Titles: []string{"Tautulli"}},
	{Slug: "jellystat", Name: "Jellystat", Category: CatMedia, Titles: []string{"Jellystat"}},
	{Slug: "tracearr", Name: "Tracearr", Category: CatMedia, Titles: []string{"Tracearr"}},
	{Slug: "wizarr", Name: "Wizarr", Category: CatMedia, Titles: []string{"Wizarr"}},
	{Slug: "maintainerr", Name: "Maintainerr", Category: CatMedia, Titles: []string{"Maintainerr"}},
	{Slug: "audiobookshelf", Name: "Audiobookshelf", Category: CatMedia, Titles: []string{"audiobookshelf"}, Names: []string{"abs"}},
	{Slug: "navidrome", Name: "Navidrome", Category: CatMedia, Titles: []string{"Navidrome"}},
	{Slug: "kavita", Name: "Kavita", Category: CatMedia, Titles: []string{"Kavita"}},
	{Slug: "komga", Name: "Komga", Category: CatMedia, Titles: []string{"Komga"}},
	{Slug: "calibre-web", Name: "Calibre-Web", Category: CatMedia, Titles: []string{"Calibre-Web"}, Names: []string{"calibre", "calibreweb"}},
	{Slug: "stash", Name: "Stash", Category: CatMedia, Titles: []string{"Stash"}},
	{Slug: "tdarr", Name: "Tdarr", Category: CatMedia, Titles: []string{"Tdarr"}},
	{Slug: "fileflows", Name: "FileFlows", Category: CatMedia, Titles: []string{"FileFlows"}},
	{Slug: "owncast", Name: "Owncast", Category: CatMedia, Titles: []string{"Owncast"}},

	// Downloads
	{Slug: "holyarrs", Name: "HolyArrs", Category: CatDownloads, Titles: []string{"HolyArrs"}},
	{Slug: "sonarr", Name: "Sonarr", Category: CatDownloads, Titles: []string{"Sonarr"}, Realms: []string{"Sonarr"}},
	{Slug: "radarr", Name: "Radarr", Category: CatDownloads, Titles: []string{"Radarr"}, Realms: []string{"Radarr"}},
	{Slug: "lidarr", Name: "Lidarr", Category: CatDownloads, Titles: []string{"Lidarr"}, Realms: []string{"Lidarr"}},
	{Slug: "readarr", Name: "Readarr", Category: CatDownloads, Titles: []string{"Readarr"}, Realms: []string{"Readarr"}},
	{Slug: "chaptarr", Name: "Chaptarr", Category: CatDownloads, Titles: []string{"Chaptarr"}, Realms: []string{"Chaptarr"}},
	{Slug: "prowlarr", Name: "Prowlarr", Category: CatDownloads, Titles: []string{"Prowlarr"}, Realms: []string{"Prowlarr"}},
	{Slug: "whisparr", Name: "Whisparr", Category: CatDownloads, Titles: []string{"Whisparr"}, Realms: []string{"Whisparr"}},
	{Slug: "bazarr", Name: "Bazarr", Category: CatDownloads, Titles: []string{"Bazarr"}},
	{Slug: "mylar", Name: "Mylar3", Category: CatDownloads, Titles: []string{"Mylar", "Mylar3"}},
	{Slug: "jackett", Name: "Jackett", Category: CatDownloads, Titles: []string{"Jackett"}},
	{Slug: "flaresolverr", Name: "FlareSolverr", Category: CatDownloads, Body: []string{"FlareSolverr is ready"}},
	{Slug: "byparr", Name: "Byparr", Category: CatDownloads, Titles: []string{"Byparr"}},
	{Slug: "autobrr", Name: "autobrr", Category: CatDownloads, Titles: []string{"autobrr"}},
	{Slug: "qbittorrent", Name: "qBittorrent", Category: CatDownloads, Titles: []string{"qBittorrent Web UI", "qBittorrent WebUI", "qBittorrent"}, Names: []string{"qbit", "qbt"}},
	{Slug: "transmission", Name: "Transmission", Category: CatDownloads, Titles: []string{"Transmission Web Interface", "Transmission"}, Realms: []string{"Transmission"}},
	{Slug: "deluge", Name: "Deluge", Category: CatDownloads, Titles: []string{"Deluge"}},
	{Slug: "rutorrent", Name: "ruTorrent", Category: CatDownloads, Titles: []string{"ruTorrent"}},
	{Slug: "flood", Name: "Flood", Category: CatDownloads, Titles: []string{"Flood"}},
	{Slug: "sabnzbd", Name: "SABnzbd", Category: CatDownloads, Titles: []string{"SABnzbd"}, Names: []string{"sab"}},
	{Slug: "nzbget", Name: "NZBGet", Category: CatDownloads, Titles: []string{"NZBGet"}, Realms: []string{"NZBGet"}},
	{Slug: "metube", Name: "MeTube", Category: CatDownloads, Titles: []string{"MeTube"}},
	{Slug: "pinchflat", Name: "Pinchflat", Category: CatDownloads, Titles: []string{"Pinchflat"}},
	{Slug: "tubearchivist", Name: "Tube Archivist", Category: CatDownloads, Titles: []string{"TubeArchivist", "Tube Archivist"}},
	{Slug: "jdownloader", Name: "JDownloader", Category: CatDownloads, Titles: []string{"JDownloader"}},
	{Slug: "notifiarr", Name: "Notifiarr", Category: CatDownloads, Titles: []string{"Notifiarr"}},

	// Home & IoT
	{Slug: "home-assistant", Name: "Home Assistant", Category: CatHome, Titles: []string{"Home Assistant"}, Names: []string{"homeassistant", "hass", "ha"}},
	{Slug: "node-red", Name: "Node-RED", Category: CatHome, Titles: []string{"Node-RED"}, Names: []string{"nodered"}},
	{Slug: "zigbee2mqtt", Name: "Zigbee2MQTT", Category: CatHome, Titles: []string{"Zigbee2MQTT"}, Names: []string{"z2m"}},
	{Slug: "zwave-js-ui", Name: "Z-Wave JS UI", Category: CatHome, Titles: []string{"Z-Wave JS UI", "ZwaveJS2Mqtt"}, Names: []string{"zwave", "zwavejs"}},
	{Slug: "esphome", Name: "ESPHome", Category: CatHome, Titles: []string{"ESPHome"}},
	{Slug: "homebridge", Name: "Homebridge", Category: CatHome, Titles: []string{"Homebridge"}},
	{Slug: "openhab", Name: "openHAB", Category: CatHome, Titles: []string{"openHAB"}},
	{Slug: "domoticz", Name: "Domoticz", Category: CatHome, Titles: []string{"Domoticz"}},
	{Slug: "phoscon", Name: "Phoscon", Category: CatHome, Titles: []string{"Phoscon", "deCONZ"}},
	{Slug: "frigate", Name: "Frigate", Category: CatHome, Titles: []string{"Frigate"}},
	{Slug: "scrypted", Name: "Scrypted", Category: CatHome, Titles: []string{"Scrypted"}},
	{Slug: "go2rtc", Name: "go2rtc", Category: CatHome, Titles: []string{"go2rtc"}},
	{Slug: "motioneye", Name: "motionEye", Category: CatHome, Titles: []string{"motionEye"}},
	{Slug: "shinobi", Name: "Shinobi", Category: CatHome, Titles: []string{"Shinobi"}},
	{Slug: "zoneminder", Name: "ZoneMinder", Category: CatHome, Titles: []string{"ZoneMinder"}},
	{Slug: "octoprint", Name: "OctoPrint", Category: CatHome, Titles: []string{"OctoPrint"}},
	{Slug: "mainsail", Name: "Mainsail", Category: CatHome, Titles: []string{"Mainsail"}},
	{Slug: "fluidd", Name: "Fluidd", Category: CatHome, Titles: []string{"Fluidd"}},
	{Slug: "valetudo", Name: "Valetudo", Category: CatHome, Titles: []string{"Valetudo"}},
	{Slug: "evcc", Name: "evcc", Category: CatHome, Titles: []string{"evcc"}},

	// Files & photos
	{Slug: "nextcloud", Name: "Nextcloud", Category: CatFiles, Titles: []string{"Nextcloud"}, Names: []string{"nc"}},
	{Slug: "opencloud", Name: "OpenCloud", Category: CatFiles, Titles: []string{"OpenCloud"}},
	{Slug: "owncloud", Name: "ownCloud", Category: CatFiles, Titles: []string{"ownCloud"}},
	{Slug: "immich", Name: "Immich", Category: CatFiles, Titles: []string{"Immich"}, Body: []string{"immich-ui-theme", "To use Immich"}},
	{Slug: "photoprism", Name: "PhotoPrism", Category: CatFiles, Titles: []string{"PhotoPrism"}},
	{Slug: "seafile", Name: "Seafile", Category: CatFiles, Titles: []string{"Seafile"}},
	{Slug: "syncthing", Name: "Syncthing", Category: CatFiles, Titles: []string{"Syncthing"}},
	{Slug: "filebrowser", Name: "File Browser", Category: CatFiles, Titles: []string{"File Browser", "FileBrowser"}},
	{Slug: "paperless-ai", Name: "Paperless-AI", Category: CatFiles, Titles: []string{"Paperless-AI"}, Names: []string{"paperlessai"}}, // before Paperless: its title has that word too
	{Slug: "paperless", Name: "Paperless-ngx", Category: CatFiles, Titles: []string{"Paperless-ngx", "Paperless"}, Names: []string{"paperless-ngx", "paperlessngx"}},
	{Slug: "minio", Name: "MinIO", Category: CatFiles, Titles: []string{"MinIO Console", "MinIO"}},
	{Slug: "pingvin-share", Name: "Pingvin Share", Category: CatFiles, Titles: []string{"Pingvin Share"}},
	{Slug: "pairdrop", Name: "PairDrop", Category: CatFiles, Titles: []string{"PairDrop"}},
	{Slug: "copyparty", Name: "copyparty", Category: CatFiles, Titles: []string{"copyparty"}},
	{Slug: "stirling-pdf", Name: "Stirling-PDF", Category: CatFiles, Titles: []string{"Stirling PDF", "Stirling-PDF"}, Names: []string{"stirling", "stirlingpdf"}},

	// Productivity
	{Slug: "homepage", Name: "Homepage", Category: CatProductivity, Titles: []string{"Homepage"}},
	{Slug: "homarr", Name: "Homarr", Category: CatProductivity, Titles: []string{"Homarr"}},
	{Slug: "heimdall", Name: "Heimdall", Category: CatProductivity, Titles: []string{"Heimdall"}},
	{Slug: "dashy", Name: "Dashy", Category: CatProductivity, Titles: []string{"Dashy"}},
	{Slug: "organizr", Name: "Organizr", Category: CatProductivity, Titles: []string{"Organizr"}},
	{Slug: "glance", Name: "Glance", Category: CatProductivity, Titles: []string{"Glance"}},
	{Slug: "actual", Name: "Actual Budget", Category: CatProductivity, Titles: []string{"Actual"}, Names: []string{"actualbudget", "actual-budget"}},
	{Slug: "firefly", Name: "Firefly III", Category: CatProductivity, Titles: []string{"Firefly III"}, Names: []string{"firefly-iii", "fireflyiii"}},
	{Slug: "mealie", Name: "Mealie", Category: CatProductivity, Titles: []string{"Mealie"}},
	{Slug: "tandoor", Name: "Tandoor Recipes", Category: CatProductivity, Titles: []string{"Tandoor"}},
	{Slug: "grocy", Name: "Grocy", Category: CatProductivity, Titles: []string{"grocy"}},
	{Slug: "bookstack", Name: "BookStack", Category: CatProductivity, Titles: []string{"BookStack"}},
	{Slug: "wikijs", Name: "Wiki.js", Category: CatProductivity, Titles: []string{"Wiki.js"}, Names: []string{"wiki-js"}},
	{Slug: "outline", Name: "Outline", Category: CatProductivity, Titles: []string{"Outline"}},
	{Slug: "docmost", Name: "Docmost", Category: CatProductivity, Titles: []string{"Docmost"}},
	{Slug: "trilium", Name: "Trilium Notes", Category: CatProductivity, Titles: []string{"Trilium Notes", "TriliumNext"}},
	{Slug: "memos", Name: "Memos", Category: CatProductivity, Titles: []string{"Memos"}},
	{Slug: "hedgedoc", Name: "HedgeDoc", Category: CatProductivity, Titles: []string{"HedgeDoc"}},
	{Slug: "vikunja", Name: "Vikunja", Category: CatProductivity, Titles: []string{"Vikunja"}},
	{Slug: "planka", Name: "Planka", Category: CatProductivity, Titles: []string{"Planka"}},
	{Slug: "linkwarden", Name: "Linkwarden", Category: CatProductivity, Titles: []string{"Linkwarden"}},
	{Slug: "karakeep", Name: "Karakeep", Category: CatProductivity, Titles: []string{"Karakeep", "Hoarder"}, Names: []string{"hoarder"}},
	{Slug: "freshrss", Name: "FreshRSS", Category: CatProductivity, Titles: []string{"FreshRSS"}},
	{Slug: "miniflux", Name: "Miniflux", Category: CatProductivity, Titles: []string{"Miniflux"}},
	{Slug: "searxng", Name: "SearXNG", Category: CatProductivity, Titles: []string{"SearXNG"}, Names: []string{"searx"}},
	{Slug: "homebox", Name: "Homebox", Category: CatProductivity, Titles: []string{"Homebox"}},
	{Slug: "wallos", Name: "Wallos", Category: CatProductivity, Titles: []string{"Wallos"}},
	{Slug: "excalidraw", Name: "Excalidraw", Category: CatProductivity, Titles: []string{"Excalidraw"}},
	{Slug: "it-tools", Name: "IT Tools", Category: CatProductivity, Titles: []string{"IT Tools"}, Names: []string{"ittools"}},
	{Slug: "changedetection", Name: "changedetection.io", Category: CatProductivity, Titles: []string{"Change Detection", "changedetection.io"}},
	{Slug: "n8n", Name: "n8n", Category: CatProductivity, Titles: []string{"n8n.io", "n8n"}},
	{Slug: "open-webui", Name: "Open WebUI", Category: CatProductivity, Titles: []string{"Open WebUI"}, Names: []string{"openwebui"}},
	{Slug: "ollama", Name: "Ollama", Category: CatProductivity, Body: []string{"Ollama is running"}},
	{Slug: "ghost", Name: "Ghost", Category: CatProductivity, Titles: []string{"Ghost Admin"}},
	{Slug: "linkding", Name: "Linkding", Category: CatProductivity, Titles: []string{"Linkding"}},
	{Slug: "dawarich", Name: "Dawarich", Category: CatProductivity, Titles: []string{"Dawarich"}},
	{Slug: "wordpress", Name: "WordPress", Category: CatProductivity, Body: []string{"/wp-content/", "/wp-includes/"}, Names: []string{"wp"}},

	// Monitoring
	{Slug: "grafana", Name: "Grafana", Category: CatMonitoring, Titles: []string{"Grafana"}},
	{Slug: "prometheus", Name: "Prometheus", Category: CatMonitoring, Titles: []string{"Prometheus Time Series Collection and Processing Server", "Prometheus"}, Names: []string{"prom"}},
	{Slug: "victoriametrics", Name: "VictoriaMetrics", Category: CatMonitoring, Titles: []string{"vmui"}, Body: []string{"<h2>Single-node VictoriaMetrics</h2>"}},
	{Slug: "alertmanager", Name: "Alertmanager", Category: CatMonitoring, Titles: []string{"Alertmanager"}},
	{Slug: "uptime-kuma", Name: "Uptime Kuma", Category: CatMonitoring, Titles: []string{"Uptime Kuma"}, Names: []string{"uptimekuma", "kuma"}},
	{Slug: "gatus", Name: "Gatus", Category: CatMonitoring, Titles: []string{"Gatus"}},
	{Slug: "beszel", Name: "Beszel", Category: CatMonitoring, Titles: []string{"Beszel"}},
	{Slug: "netdata", Name: "Netdata", Category: CatMonitoring, Titles: []string{"Netdata", "netdata dashboard"}},
	{Slug: "glances", Name: "Glances", Category: CatMonitoring, Titles: []string{"Glances"}},
	{Slug: "dozzle", Name: "Dozzle", Category: CatMonitoring, Titles: []string{"Dozzle"}},
	{Slug: "scrutiny", Name: "Scrutiny", Category: CatMonitoring, Titles: []string{"Scrutiny"}},
	{Slug: "healthchecks", Name: "Healthchecks", Category: CatMonitoring, Titles: []string{"Healthchecks.io", "Healthchecks"}},
	{Slug: "influxdb", Name: "InfluxDB", Category: CatMonitoring, Titles: []string{"InfluxDB"}, Names: []string{"influx"}},
	{Slug: "zabbix", Name: "Zabbix", Category: CatMonitoring, Titles: []string{"Zabbix"}},
	{Slug: "librenms", Name: "LibreNMS", Category: CatMonitoring, Titles: []string{"LibreNMS"}},
	{Slug: "checkmk", Name: "Checkmk", Category: CatMonitoring, Titles: []string{"Checkmk"}},
	{Slug: "ntopng", Name: "ntopng", Category: CatMonitoring, Titles: []string{"ntopng"}},
	{Slug: "graylog", Name: "Graylog", Category: CatMonitoring, Titles: []string{"Graylog Web Interface", "Graylog"}},
	{Slug: "kibana", Name: "Kibana", Category: CatMonitoring, Titles: []string{"Kibana", "Elastic"}},
	{Slug: "smokeping", Name: "SmokePing", Category: CatMonitoring, Titles: []string{"SmokePing"}},
	{Slug: "gotify", Name: "Gotify", Category: CatMonitoring, Titles: []string{"Gotify"}},
	{Slug: "ntfy", Name: "ntfy", Category: CatMonitoring, Titles: []string{"ntfy"}},
	{Slug: "node-exporter", Name: "Node Exporter", Category: CatMonitoring, Hidden: true, Titles: []string{"Node Exporter"}},
	{Slug: "cadvisor", Name: "cAdvisor", Category: CatMonitoring, Hidden: true, Titles: []string{"cAdvisor"}},
	{Slug: "exporter", Name: "Metrics exporter", Category: CatMonitoring, Hidden: true, Titles: []string{"Exporter"}},

	// Security
	{Slug: "vaultwarden", Name: "Vaultwarden", Category: CatSecurity, Titles: []string{"Vaultwarden Web", "Vaultwarden"}, Names: []string{"vw", "bitwarden"}},
	{Slug: "bitwarden", Name: "Bitwarden", Category: CatSecurity, Titles: []string{"Bitwarden Web Vault", "Bitwarden"}},
	{Slug: "authentik", Name: "authentik", Category: CatSecurity, Titles: []string{"authentik"}},
	{Slug: "authelia", Name: "Authelia", Category: CatSecurity, Titles: []string{"Authelia"}},
	{Slug: "keycloak", Name: "Keycloak", Category: CatSecurity, Titles: []string{"Keycloak"}},
	{Slug: "pocket-id", Name: "Pocket ID", Category: CatSecurity, Titles: []string{"Pocket ID"}, Names: []string{"pocketid"}},
	{Slug: "lldap", Name: "LLDAP", Category: CatSecurity, Titles: []string{"LLDAP Administration", "LLDAP"}},
	{Slug: "crowdsec", Name: "CrowdSec", Category: CatSecurity, Titles: []string{"CrowdSec"}},
	{Slug: "wazuh", Name: "Wazuh", Category: CatSecurity, Titles: []string{"Wazuh"}},
	{Slug: "vault", Name: "HashiCorp Vault", Category: CatSecurity, Titles: []string{"Vault"}},
	{Slug: "passbolt", Name: "Passbolt", Category: CatSecurity, Titles: []string{"Passbolt"}},
	{Slug: "2fauth", Name: "2FAuth", Category: CatSecurity, Titles: []string{"2FAuth"}},

	// Development
	{Slug: "forgejo", Name: "Forgejo", Category: CatDev, Titles: []string{"Forgejo"}},
	{Slug: "gitea", Name: "Gitea", Category: CatDev, Titles: []string{"Gitea"}},
	{Slug: "gitlab", Name: "GitLab", Category: CatDev, Titles: []string{"GitLab"}},
	{Slug: "jenkins", Name: "Jenkins", Category: CatDev, Titles: []string{"Jenkins"}},
	{Slug: "woodpecker", Name: "Woodpecker CI", Category: CatDev, Titles: []string{"Woodpecker"}},
	{Slug: "drone", Name: "Drone", Category: CatDev, Titles: []string{"Drone"}},
	{Slug: "code-server", Name: "code-server", Category: CatDev, Titles: []string{"code-server"}, Names: []string{"codeserver", "vscode"}},
	{Slug: "jupyter", Name: "Jupyter", Category: CatDev, Titles: []string{"JupyterLab", "Jupyter Notebook", "Jupyter Server", "Jupyter"}},
	{Slug: "harbor", Name: "Harbor", Category: CatDev, Titles: []string{"Harbor"}},
	{Slug: "semaphore", Name: "Semaphore", Category: CatDev, Titles: []string{"Semaphore UI", "Ansible Semaphore"}},
	{Slug: "coolify", Name: "Coolify", Category: CatDev, Titles: []string{"Coolify"}},
	{Slug: "dokploy", Name: "Dokploy", Category: CatDev, Titles: []string{"Dokploy"}},
	{Slug: "coder", Name: "Coder", Category: CatDev, Titles: []string{"Coder"}},

	// Games
	{Slug: "crafty", Name: "Crafty Controller", Category: CatGames, Titles: []string{"Crafty Controller", "Crafty"}},
	{Slug: "pterodactyl", Name: "Pterodactyl", Category: CatGames, Titles: []string{"Pterodactyl"}},
	{Slug: "pelican", Name: "Pelican Panel", Category: CatGames, Titles: []string{"Pelican"}},

	// Apps a Home widget reads, recognised from decision 0078. Titles as each project's own page sets them
	// (checked in its source); an app with only an API (Watchtower, Gluetun) is mostly known by its guest's name.
	{Slug: "arcane", Name: "Arcane", Category: CatInfra, Titles: []string{"Arcane"}, Body: []string{"'arcane-appearance'"}},
	{Slug: "dockhand", Name: "Dockhand", Category: CatInfra, Titles: []string{"Dockhand"}, Body: []string{"'dockhand-theme'"}},
	{Slug: "whats-up-docker", Name: "What's up Docker", Category: CatInfra, Titles: []string{"What's up Docker", "WUD"}, Names: []string{"wud", "whatsupdocker"}},
	{Slug: "watchtower", Name: "Watchtower", Category: CatInfra, Titles: []string{"Watchtower"}},
	{Slug: "peanut", Name: "PeaNUT", Category: CatInfra, Titles: []string{"PeaNUT"}},
	{Slug: "pulse", Name: "Pulse", Category: CatMonitoring, Titles: []string{"Pulse"}},
	{Slug: "argo-cd", Name: "Argo CD", Category: CatDev, Titles: []string{"Argo CD"}, Names: []string{"argocd", "argo"}},
	{Slug: "fritzbox", Name: "FRITZ!Box", Category: CatNetwork, Titles: []string{"FRITZ!Box"}, Names: []string{"fritz", "fritzbox"}},
	{Slug: "gluetun", Name: "Gluetun", Category: CatNetwork, Titles: []string{"Gluetun"}},
	{Slug: "netbird", Name: "NetBird", Category: CatNetwork, Titles: []string{"NetBird"}},
	{Slug: "pangolin", Name: "Pangolin", Category: CatNetwork, Titles: []string{"Pangolin"}},
	{Slug: "netalertx", Name: "NetAlertX", Category: CatNetwork, Titles: []string{"NetAlertX", "NetAlert X"}, Names: []string{"netalert"}},
	{Slug: "swag-dashboard", Name: "SWAG dashboard", Category: CatNetwork, Titles: []string{"SWAG Dashboard"}, Names: []string{"swag"}},
	{Slug: "develancacheui", Name: "DeveLanCacheUI", Category: CatNetwork, Titles: []string{"DeveLanCacheUI", "DeveLanCacheUI_Frontend"}},
	{Slug: "channels-dvr", Name: "Channels DVR", Category: CatMedia, Titles: []string{"Channels DVR"}, Names: []string{"channels", "channelsdvr"}},
	{Slug: "hdhomerun", Name: "HDHomeRun", Category: CatMedia, Titles: []string{"HDHomeRun"}},
	{Slug: "dispatcharr", Name: "Dispatcharr", Category: CatMedia, Titles: []string{"Dispatcharr"}},
	{Slug: "xteve", Name: "xTeVe", Category: CatMedia, Titles: []string{"xTeVe"}},
	{Slug: "unmanic", Name: "Unmanic", Category: CatMedia, Titles: []string{"Unmanic"}},
	{Slug: "your-spotify", Name: "Your Spotify", Category: CatMedia, Titles: []string{"Your Spotify"}, Names: []string{"yourspotify", "your_spotify"}},
	{Slug: "booklore", Name: "BookLore", Category: CatMedia, Titles: []string{"BookLore"}},
	{Slug: "bookorbit", Name: "BookOrbit", Category: CatMedia, Titles: []string{"BookOrbit"}},
	{Slug: "atsumeru", Name: "Atsumeru", Category: CatMedia, Titles: []string{"Atsumeru"}},
	{Slug: "suwayomi", Name: "Suwayomi", Category: CatMedia, Titles: []string{"Suwayomi"}, Names: []string{"tachidesk"}},
	{Slug: "medusa", Name: "Medusa", Category: CatDownloads, Titles: []string{"Medusa"}},
	{Slug: "pyload", Name: "pyLoad", Category: CatDownloads, Titles: []string{"pyLoad"}},
	{Slug: "qui", Name: "qui", Category: CatDownloads, Titles: []string{"qui"}},
	{Slug: "slskd", Name: "slskd", Category: CatDownloads, Titles: []string{"slskd"}},
	{Slug: "sportarr", Name: "Sportarr", Category: CatDownloads, Titles: []string{"Sportarr"}},
	{Slug: "ghostfolio", Name: "Ghostfolio", Category: CatProductivity, Titles: []string{"Ghostfolio"}},
	{Slug: "lubelogger", Name: "LubeLogger", Category: CatProductivity, Titles: []string{"LubeLogger"}, Names: []string{"lubelog"}},
	{Slug: "mailcow", Name: "mailcow", Category: CatProductivity, Titles: []string{"mailcow UI", "mailcow"}},
	{Slug: "sparky-fitness", Name: "SparkyFitness", Category: CatProductivity, Titles: []string{"SparkyFitness"}, Names: []string{"sparkyfitness"}},
	{Slug: "mastodon", Name: "Mastodon", Category: CatOther, Titles: []string{"Mastodon"}, Body: []string{"id='mastodon'", `id="mastodon"`}},
	{Slug: "opendtu", Name: "OpenDTU", Category: CatHome, Titles: []string{"OpenDTU"}},
	{Slug: "spoolman", Name: "Spoolman", Category: CatHome, Titles: []string{"Spoolman"}},
	{Slug: "plant-it", Name: "Plant-it", Category: CatHome, Titles: []string{"Plant-it", "plant_it"}, Names: []string{"plantit"}},
	{Slug: "romm", Name: "RomM", Category: CatGames, Titles: []string{"RomM"}},

	// The apps people install most that weren't known yet (decision 0165). What each is told by was read in its own source:
	// the title as the server sends it, or a line only its page has when a script writes the title later. A name that is an
	// everyday word (Sure, TREK) is never looked for in a title.
	{Slug: "hermes-agent", Name: "Hermes Agent", Category: CatProductivity, Titles: []string{"Hermes Agent"}},
	{Slug: "comfyui", Name: "ComfyUI", Category: CatProductivity, Titles: []string{"ComfyUI"}, Body: []string{"comfy-splash-bg"}, Names: []string{"comfy"}},
	{Slug: "localai", Name: "LocalAI", Category: CatProductivity, Titles: []string{"LocalAI"}, Names: []string{"local-ai"}},
	{Slug: "librechat", Name: "LibreChat", Category: CatProductivity, Titles: []string{"LibreChat"}},
	{Slug: "anythingllm", Name: "AnythingLLM", Category: CatProductivity, Titles: []string{"AnythingLLM"}, Names: []string{"anything-llm"}},
	{Slug: "proxmox-datacenter-manager", Name: "Proxmox Datacenter Manager", Category: CatInfra, Titles: []string{"Proxmox Datacenter Manager"}, Names: []string{"pdm"}},
	{Slug: "proxmox-mail-gateway", Name: "Proxmox Mail Gateway", Category: CatInfra, Titles: []string{"Proxmox Mail Gateway"}, Names: []string{"pmg"}},
	{Slug: "pve-ups", Name: "PVE-UPS", Category: CatInfra, Titles: []string{"PVE-UPS"}},
	{Slug: "pegaprox", Name: "PegaProx", Category: CatInfra, Titles: []string{"PegaProx"}},
	{Slug: "proxcenter", Name: "ProxCenter", Category: CatInfra, Titles: []string{"ProxCenter"}},
	{Slug: "patchmon", Name: "PatchMon", Category: CatInfra, Titles: []string{"PatchMon"}},
	{Slug: "termix", Name: "Termix", Category: CatInfra, Titles: []string{"Termix"}},
	{Slug: "nexterm", Name: "Nexterm", Category: CatInfra, Titles: []string{"Nexterm"}},
	{Slug: "umbrel", Name: "Umbrel", Category: CatInfra, Titles: []string{"Umbrel"}, Names: []string{"umbrelos"}},
	{Slug: "casaos", Name: "CasaOS", Category: CatInfra, Titles: []string{"CasaOS"}},
	{Slug: "upsnap", Name: "UpSnap", Category: CatInfra, Titles: []string{"UpSnap"}},
	{Slug: "netbootxyz", Name: "netboot.xyz", Category: CatInfra, Titles: []string{"netboot.xyz"}, Names: []string{"netboot.xyz", "netboot-xyz", "netboot"}},
	{Slug: "zerobyte", Name: "Zerobyte", Category: CatInfra, Titles: []string{"Zerobyte"}},
	{Slug: "glpi", Name: "GLPI", Category: CatInfra, Titles: []string{"GLPI"}},
	{Slug: "snipe-it", Name: "Snipe-IT", Category: CatInfra, Titles: []string{"Snipe-IT"}, Names: []string{"snipeit"}},
	{Slug: "teleport", Name: "Teleport", Category: CatInfra, Body: []string{`name="grv_csrf_token"`}},
	{Slug: "npmplus", Name: "NPMplus", Category: CatNetwork, Body: []string{`alt="NPMplus"`}},
	{Slug: "nginx-ui", Name: "Nginx UI", Category: CatNetwork, Titles: []string{"Nginx UI"}, Names: []string{"nginxui"}},
	{Slug: "haproxy", Name: "HAProxy", Category: CatNetwork, Titles: []string{"Statistics Report for HAProxy"}},
	{Slug: "homelable", Name: "Homelable", Category: CatNetwork, Titles: []string{"Homelable"}},
	{Slug: "scanopy", Name: "Scanopy", Category: CatNetwork, Titles: []string{"Scanopy"}},
	{Slug: "watchyourlan", Name: "WatchYourLAN", Category: CatNetwork, Titles: []string{"WatchYourLAN"}},
	{Slug: "netronome", Name: "Netronome", Category: CatNetwork, Titles: []string{"Netronome"}},
	{Slug: "network-optimizer", Name: "Network Optimizer", Category: CatNetwork, Titles: []string{"Network Optimizer"}, Names: []string{"networkoptimizer"}},
	{Slug: "freepbx", Name: "FreePBX", Category: CatNetwork, Titles: []string{"FreePBX"}},
	{Slug: "camera-ui", Name: "camera.ui", Category: CatHome, Titles: []string{"camera.ui"}, Names: []string{"camera.ui", "cameraui"}},
	{Slug: "iobroker", Name: "ioBroker", Category: CatHome, Titles: []string{"ioBroker"}, Body: []string{`content="admin - ioBroker"`}},
	{Slug: "music-assistant", Name: "Music Assistant", Category: CatHome, Titles: []string{"Music Assistant"}, Names: []string{"musicassistant"}},
	{Slug: "bambuddy", Name: "Bambuddy", Category: CatHome, Titles: []string{"Bambuddy"}},
	{Slug: "teslamate", Name: "TeslaMate", Category: CatHome, Titles: []string{"TeslaMate"}},
	{Slug: "tunarr", Name: "Tunarr", Category: CatMedia, Titles: []string{"Tunarr"}},
	{Slug: "grimmory", Name: "Grimmory", Category: CatMedia, Titles: []string{"Grimmory"}},
	{Slug: "peertube", Name: "PeerTube", Category: CatMedia, Titles: []string{"PeerTube"}, Body: []string{`property="og:platform" content="PeerTube"`}},
	{Slug: "invidious", Name: "Invidious", Category: CatMedia, Titles: []string{"Invidious"}},
	{Slug: "cleanuparr", Name: "Cleanuparr", Category: CatDownloads, Titles: []string{"Cleanuparr"}},
	{Slug: "sftpgo", Name: "SFTPGo", Category: CatFiles, Titles: []string{"SFTPGo"}, Body: []string{"SFTPGo WebAdmin", "SFTPGo WebClient"}},
	{Slug: "bentopdf", Name: "BentoPDF", Category: CatFiles, Titles: []string{"BentoPDF"}},
	{Slug: "convertx", Name: "ConvertX", Category: CatFiles, Titles: []string{"ConvertX"}},
	{Slug: "papra", Name: "Papra", Category: CatFiles, Titles: []string{"Papra"}},
	{Slug: "docuseal", Name: "DocuSeal", Category: CatFiles, Titles: []string{"DocuSeal"}},
	{Slug: "documenso", Name: "Documenso", Category: CatFiles, Titles: []string{"Documenso"}},
	{Slug: "archivebox", Name: "ArchiveBox", Category: CatFiles, Titles: []string{"ArchiveBox"}, Body: []string{`<span class="branding-label">ArchiveBox</span>`}},
	{Slug: "odoo", Name: "Odoo", Category: CatProductivity, Titles: []string{"Odoo"}, Body: []string{`<meta name="generator" content="Odoo"/>`}},
	{Slug: "openproject", Name: "OpenProject", Category: CatProductivity, Titles: []string{"OpenProject"}},
	{Slug: "affine", Name: "AFFiNE", Category: CatProductivity, Titles: []string{"AFFiNE"}},
	{Slug: "joplin-server", Name: "Joplin Server", Category: CatProductivity, Titles: []string{"Joplin Server"}, Names: []string{"joplin"}},
	{Slug: "siyuan", Name: "SiYuan", Category: CatProductivity, Titles: []string{"SiYuan"}},
	{Slug: "nocodb", Name: "NocoDB", Category: CatProductivity, Titles: []string{"NocoDB"}, Body: []string{`content="NocoDB"`}},
	{Slug: "appflowy", Name: "AppFlowy", Category: CatProductivity, Titles: []string{"AppFlowy"}},
	{Slug: "radicale", Name: "Radicale", Category: CatProductivity, Titles: []string{"Radicale Web Interface"}},
	{Slug: "trek", Name: "TREK", Category: CatProductivity, Body: []string{"<title>TREK</title>"}},
	{Slug: "sure", Name: "Sure", Category: CatProductivity, Body: []string{`name="apple-mobile-web-app-title" content="Sure"`}},
	{Slug: "wallabag", Name: "wallabag", Category: CatProductivity, Titles: []string{"wallabag"}},
	{Slug: "stalwart", Name: "Stalwart", Category: CatProductivity, Body: []string{`<meta name="oauth-client-id"`}},
	{Slug: "mattermost", Name: "Mattermost", Category: CatProductivity, Titles: []string{"Mattermost"}},
	{Slug: "rocketchat", Name: "Rocket.Chat", Category: CatProductivity, Titles: []string{"Rocket.Chat"}, Names: []string{"rocket.chat", "rocket-chat"}},
	{Slug: "umami", Name: "Umami", Category: CatMonitoring, Titles: []string{"Umami"}},
	{Slug: "plausible", Name: "Plausible", Category: CatMonitoring, Titles: []string{"Plausible"}},
	{Slug: "matomo", Name: "Matomo", Category: CatMonitoring, Titles: []string{"Matomo"}, Body: []string{`content="Matomo - free/libre analytics platform"`}},
	{Slug: "metabase", Name: "Metabase", Category: CatMonitoring, Titles: []string{"Metabase"}},
	{Slug: "signoz", Name: "SigNoz", Category: CatMonitoring, Titles: []string{"SigNoz"}},
	{Slug: "openobserve", Name: "OpenObserve", Category: CatMonitoring, Titles: []string{"OpenObserve"}},
	{Slug: "glitchtip", Name: "GlitchTip", Category: CatMonitoring, Titles: []string{"GlitchTip"}},
	{Slug: "tinyauth", Name: "Tinyauth", Category: CatSecurity, Titles: []string{"Tinyauth"}},
	{Slug: "zitadel", Name: "Zitadel", Category: CatSecurity, Titles: []string{"ZITADEL"}},
	{Slug: "kanidm", Name: "Kanidm", Category: CatSecurity, Titles: []string{"Kanidm"}},
	{Slug: "cyberchef", Name: "CyberChef", Category: CatDev, Titles: []string{"CyberChef"}},
	{Slug: "discopanel", Name: "DiscoPanel", Category: CatGames, Titles: []string{"DiscoPanel"}, Body: []string{`name="apple-mobile-web-app-title" content="DiscoPanel"`}},
}

// SourceApps maps a source kind to the app its web UI is.
var SourceApps = map[string]string{
	"proxmox": "proxmox", "truenas": "truenas", "unifi": "unifi", "omada": "omada", "netbird": "netbird", "mikrotik": "routeros", "swos": "swos",
	"unifi_drive": "unifi", "qnap": "qnap",
}

// AppSources maps an app to the source kind that reads it at the address its
// web UI answers on, for a card's "Read it as a source" (decision 0079). Apps
// read at another address (ESXi over SNMP, Caddy's admin API) are left out.
var AppSources = map[string]string{
	"proxmox": "proxmox", "proxmox-backup": "pbs", "truenas": "truenas", "unraid": "unraid", "synology": "synology",
	"portainer": "portainer", "idrac": "redfish", "ilo": "redfish",
	"pihole": "pihole", "adguard": "adguard", "technitium": "technitium", "telltaledns": "telltaledns",
	"nginx-proxy-manager": "npm", "traefik": "traefik",
	"opnsense": "opnsense", "pfsense": "pfsense", "openwrt": "openwrt", "unifi": "unifi", "omada": "omada", "headscale": "headscale", "netbird": "netbird", "routeros": "mikrotik", "swos": "swos",
	"fritzbox": "fritzbox", // decision 0080
	"edgeos":   "edgeos",   // decision 0180
}

// sourceApp is the app a source's web UI is: what it says is at its address,
// even when the page itself can't be read. card: it gets a card of its own
// when nothing found there has one (SourceApps). An address two apps share a
// source kind for (iDRAC and iLO) names neither.
func sourceApp(kind string) (a *App, card bool) {
	if s, ok := SourceApps[kind]; ok {
		return AppBySlug(s), true
	}
	for slug, k := range AppSources {
		if k != kind {
			continue
		}
		if a != nil {
			return nil, false
		}
		a = AppBySlug(slug)
	}
	return a, false
}

// AppMedia maps an app to the media app kind that reads it (decision 0079).
var AppMedia = map[string]string{
	"seerr": "seerr", "overseerr": "seerr", "jellyseerr": "seerr",
	"sonarr": "sonarr", "radarr": "radarr", "prowlarr": "prowlarr", "qbittorrent": "qbittorrent",
	"sabnzbd": "sabnzbd", "bazarr": "bazarr", "lidarr": "lidarr", "navidrome": "navidrome",
	"chaptarr": "chaptarr", "audiobookshelf": "audiobookshelf",
	"flaresolverr": "flaresolverr", "byparr": "flaresolverr", "fileflows": "fileflows", "plex": "plex",
	"emby": "emby", "jellyfin": "jellyfin", "tofa": "tofa", "holyarrs": "holyarrs",
}

var (
	bySlug  = map[string]*App{}
	titleRe = map[*App][]*regexp.Regexp{}
	byName  = map[string]*App{}
)

func init() {
	for i := range Apps {
		a := &Apps[i]
		bySlug[a.Slug] = a
		for _, t := range a.Titles {
			titleRe[a] = append(titleRe[a], wordRe(t))
		}
		names := append([]string{a.Slug}, a.Names...)
		for _, n := range names {
			if _, dup := byName[n]; !dup {
				byName[n] = a
			}
		}
	}
}

// wordRe matches s as whole words in any case.
func wordRe(s string) *regexp.Regexp {
	return regexp.MustCompile(`(?i)(^|[^\pL\pN])` + regexp.QuoteMeta(s) + `($|[^\pL\pN])`)
}

// AppBySlug returns a fingerprint, nil if unknown.
func AppBySlug(slug string) *App { return bySlug[slug] }

// Identify returns the app a page is, nil if none matches. Titles are tried
// first for every app, then auth realms, headers and body markers, so a page
// whose title names an app is never mistaken for another app it mentions.
func Identify(p Page) *App {
	if p.Title != "" {
		for i := range Apps {
			for _, re := range titleRe[&Apps[i]] {
				if re.MatchString(p.Title) {
					return &Apps[i]
				}
			}
		}
	}
	if realm := realmOf(p.Header.Get("WWW-Authenticate")); realm != "" {
		for i := range Apps {
			for _, r := range Apps[i].Realms {
				if strings.EqualFold(realm, r) || wordRe(r).MatchString(realm) {
					return &Apps[i]
				}
			}
		}
	}
	for i := range Apps {
		for _, h := range Apps[i].Headers {
			name, val, hasVal := strings.Cut(h, "=")
			got := p.Header.Values(name)
			if len(got) == 0 {
				continue
			}
			if !hasVal {
				return &Apps[i]
			}
			for _, g := range got {
				if strings.Contains(strings.ToLower(g), strings.ToLower(val)) {
					return &Apps[i]
				}
			}
		}
	}
	if p.Body != "" {
		for i := range Apps {
			for _, b := range Apps[i].Body {
				if strings.Contains(p.Body, b) {
					return &Apps[i]
				}
			}
		}
	}
	return nil
}

// realmOf returns the realm of a WWW-Authenticate header ("" if none).
func realmOf(h string) string {
	i := strings.Index(strings.ToLower(h), "realm=")
	if i < 0 {
		return ""
	}
	v := strings.TrimSpace(h[i+len("realm="):])
	if strings.HasPrefix(v, `"`) {
		v = v[1:]
		if j := strings.IndexByte(v, '"'); j >= 0 {
			v = v[:j]
		}
	} else if j := strings.IndexAny(v, ", "); j >= 0 {
		v = v[:j]
	}
	return v
}

// ByLink names the app a link added by hand opens, nil if none: its name read
// like a page title ("My Home Assistant"), or as a whole short name ("HA",
// "hass"); else its address's host name ("homeassistant.lan", "ha.example.com").
// An address alone (an IP) names nothing.
func ByLink(name, rawURL string) *App {
	if a := Identify(Page{Title: name}); a != nil {
		return a
	}
	if a := byName[strings.ToLower(strings.TrimSpace(name))]; a != nil {
		return a
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil
	}
	host := u.Hostname()
	if host == "" || net.ParseIP(host) != nil {
		return nil
	}
	label, _, _ := strings.Cut(host, ".")
	return ByGuestName(label)
}

// ByGuestName returns the app a guest's name means ("sonarr", "sonarr-4k",
// "lxc-grafana"), nil if no token of it is an app's name.
func ByGuestName(name string) *App {
	name = strings.ToLower(name)
	if a := byName[name]; a != nil {
		return a
	}
	for _, tok := range strings.FieldsFunc(name, func(r rune) bool { return r == '-' || r == '_' || r == '.' || r == ' ' }) {
		if a := byName[tok]; a != nil {
			return a
		}
	}
	return nil
}
