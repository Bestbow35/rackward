// Package all links every collector kind into the registry. Import it for
// side effects: import _ ".../internal/collector/all".
package all

import (
	_ "github.com/Bestbow35/rackward/internal/collector/backupapps"   // Duplicati, Kopia, Backrest, UrBackup (decision 0157), Zerobyte, Healthchecks (decision 0212)
	_ "github.com/Bestbow35/rackward/internal/collector/backupfile"   // restic / Borg / Rackward status files (M18)
	_ "github.com/Bestbow35/rackward/internal/collector/crowdsec"     // CrowdSec (decision 0211)
	_ "github.com/Bestbow35/rackward/internal/collector/cups"         // CUPS print servers (decision 0202)
	_ "github.com/Bestbow35/rackward/internal/collector/dns"          // Pi-hole, AdGuard Home, Technitium, TelltaleDNS, Kea (M15)
	_ "github.com/Bestbow35/rackward/internal/collector/docker"       // Docker Engine API, Portainer (M14), Komodo, Arcane, Dockhand
	_ "github.com/Bestbow35/rackward/internal/collector/easysmart"    // TP-Link Easy Smart switches (decision 0188)
	_ "github.com/Bestbow35/rackward/internal/collector/headscale"    // Headscale (decision 0178)
	_ "github.com/Bestbow35/rackward/internal/collector/ilo"          // HP iLO 3 (decision 0197)
	_ "github.com/Bestbow35/rackward/internal/collector/kubernetes"   // Kubernetes / K3s REST API
	_ "github.com/Bestbow35/rackward/internal/collector/mikrotik"     // RouterOS v7 REST
	_ "github.com/Bestbow35/rackward/internal/collector/msa"          // HP P2000 / MSA arrays (decision 0197)
	_ "github.com/Bestbow35/rackward/internal/collector/netbird"      // NetBird (decision 0179)
	_ "github.com/Bestbow35/rackward/internal/collector/nodeexporter" // plain Linux hosts (decision 0156)
	_ "github.com/Bestbow35/rackward/internal/collector/nut"          // Network UPS Tools (M21)
	_ "github.com/Bestbow35/rackward/internal/collector/omada"        // TP-Link Omada (decision 0175)
	_ "github.com/Bestbow35/rackward/internal/collector/pbs"          // Proxmox Backup Server (M18)
	_ "github.com/Bestbow35/rackward/internal/collector/plug"         // Shelly, Tasmota smart plugs (M21)
	_ "github.com/Bestbow35/rackward/internal/collector/proxmox"
	_ "github.com/Bestbow35/rackward/internal/collector/proxy"      // Caddy, Nginx Proxy Manager, Traefik, Cloudflare Tunnel (M11), Pangolin
	_ "github.com/Bestbow35/rackward/internal/collector/qnap"       // QNAP NAS (decision 0187)
	_ "github.com/Bestbow35/rackward/internal/collector/redfish"    // server BMCs over Redfish (M21)
	_ "github.com/Bestbow35/rackward/internal/collector/router"     // OpenWrt, OPNsense, pfSense (M13), EdgeOS
	_ "github.com/Bestbow35/rackward/internal/collector/snmp"       // generic SNMP v1/v2c/v3
	_ "github.com/Bestbow35/rackward/internal/collector/storwize"   // IBM Storwize (decision 0197)
	_ "github.com/Bestbow35/rackward/internal/collector/swos"       // MikroTik SwitchOS
	_ "github.com/Bestbow35/rackward/internal/collector/synology"   // Synology DSM Web API (M12)
	_ "github.com/Bestbow35/rackward/internal/collector/truenas"    // TrueNAS (JSON-RPC)
	_ "github.com/Bestbow35/rackward/internal/collector/unifi"      // UniFi Network
	_ "github.com/Bestbow35/rackward/internal/collector/unifidrive" // UniFi NAS (decision 0096)
	_ "github.com/Bestbow35/rackward/internal/collector/unraid"     // Unraid GraphQL API (M12)
)
