package mikrotik

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/configs"
	"github.com/Bestbow35/rackward/internal/model"
)

// ConfigName names the device's config (M20, decision 0035).
const ConfigName = "RouterOS configuration"

// configMenus are the menus the config is made of, in /export order. Each is
// a GET of /rest/<menu>; the ones getFiles already reads aren't read twice.
// A menu the device doesn't have (a package not installed) is left out.
var configMenus = []string{
	"system/identity", "system/clock", "system/ntp/client", "system/logging", "user/group",
	"interface", "interface/ethernet", "interface/bridge", "interface/bridge/port", "interface/bridge/vlan",
	"interface/bonding", "interface/vlan", "interface/wireguard", "interface/wireguard/peers",
	"interface/list", "interface/list/member",
	"ip/address", "ip/pool", "ip/dhcp-server", "ip/dhcp-server/network", "ip/dhcp-server/lease",
	"ip/dhcp-client", "ip/dns", "ip/dns/static", "ip/route", "ip/firewall/filter", "ip/firewall/nat",
	"ip/firewall/mangle", "ip/service", "ipv6/address", "ipv6/firewall/filter",
	"snmp", "snmp/community", "tool/romon",
}

// singletons are menus that are one object (`set`), not a list (`add`).
var singletons = map[string]bool{"system/identity": true, "system/clock": true, "system/ntp/client": true,
	"ip/dns": true, "snmp": true, "tool/romon": true}

// rosRuntime are properties that are state, not configuration.
var rosRuntime = map[string]bool{
	".id": true, ".nextid": true, ".dead": true, ".about": true, "running": true, "dynamic": true, "invalid": true,
	"inactive": true, "active": true, "actual-mtu": true, "last-link-up-time": true, "last-link-down-time": true,
	"link-downs": true, "bytes": true, "packets": true, "status": true, "gateway-status": true, "immediate-gw": true,
	"uptime": true, "time": true, "date": true, "dst-active": true, "gmt-offset": true, "cache-used": true,
	"active-address": true, "active-mac-address": true, "active-client-id": true, "active-server": true,
	"host-name": true, "expires-after": true, "last-seen": true, "age": true, "blocked": true, "slave": true,
	"hw-offload": true, "debug-info": true, "current-rx-rate": true, "last-handshake": true,
	"current-endpoint-address": true, "current-endpoint-port": true, "rx": true, "tx": true,
	"freq-drift": true, "last-update-from": true, "last-update-before": true, "last-bad-packet-from": true,
	"last-bad-packet-before": true, "last-bad-packet-reason": true, "used-server": true, "synced-server": true,
	"synced-stratum": true, "system-offset": true, "session-key": true, "servers-used": true, "dynamic-servers": true,
	"contribution": true,
}

// menuRuntime are properties that are state in one menu only (elsewhere the name could be a setting): what the menu's GET shows and
// `/export verbose` doesn't. Without them a busy port or a spanning tree event would be a new version of the configuration.
var menuRuntime = map[string]map[string]bool{
	"interface/bridge/port": set("actual-path-cost", "declared-vlan-ids", "designated-bridge-id", "designated-cost", "designated-port-id",
		"discard-transitions", "edge-port", "edge-port-discovery", "external-fdb-status", "forward-transitions", "forwarding", "host-moves",
		"hw-offload-group", "internal-root-path-cost", "last-topology-change", "learning", "parent", "point-to-point-port", "port-id",
		"registered-vlan-ids", "role", "root-path-cost", "sending-rstp", "topology-changes"),
	"interface/bridge/vlan": set("current-tagged", "current-untagged"),
	"interface/ethernet":    set("loop-protect-status"),
	"interface/vlan":        set("loop-protect-status"),
	"ip/address":            set("actual-interface"),
	"ip/dhcp-client": set("address", "caps-managers", "cmr-address", "dhcp-server", "gateway", "netmask", "primary-dns", "primary-ntp",
		"reconfigure-key", "reconfigure-last-counter", "secondary-dns", "secondary-ntp"),
	"ip/pool": set("available", "total", "used"),
}

func set(names ...string) map[string]bool {
	m := make(map[string]bool, len(names))
	for _, n := range names {
		m[n] = true
	}
	return m
}

// counterPrefixes start the names of traffic counters, except for the settings in counterLike.
var (
	counterPrefixes = []string{"rx-", "tx-", "fp-", "driver-rx-", "driver-tx-"}
	counterLike     = set("rx-flow-control", "tx-flow-control")
)

// isState: a property of a menu's item that is state or a counter, not configuration.
func isState(menu, k string) bool {
	return rosRuntime[k] || menuRuntime[menu][k] ||
		!counterLike[k] && slices.ContainsFunc(counterPrefixes, func(p string) bool { return strings.HasPrefix(k, p) })
}

// secretProps are properties that hold secrets beyond configs.IsSecret: an
// SNMP community's name is the community string.
var secretProps = map[string]map[string]bool{"snmp/community": {"name": true}}

// renderConfig renders the menus read as an /export-like text: a /menu
// header, then `add k=v …` per static item (`set …` for one-object menus),
// properties sorted, state left out, secrets masked.
func renderConfig(raw collector.Raw) (string, error) {
	var b strings.Builder
	for _, menu := range configMenus {
		body, ok := raw[menu+".json"]
		if !ok {
			continue
		}
		var items []map[string]any
		if singletons[menu] {
			var one map[string]any
			if err := json.Unmarshal(body, &one); err != nil {
				return "", fmt.Errorf("mikrotik %s: %w", menu, err)
			}
			items = []map[string]any{one}
		} else if err := json.Unmarshal(body, &items); err != nil {
			return "", fmt.Errorf("mikrotik %s: %w", menu, err)
		}
		var lines []string
		for _, it := range items {
			if it["dynamic"] == "true" || it["dynamic"] == true {
				continue // made by RouterOS (connected routes, DHCP leases, dynamic interfaces)
			}
			keys := make([]string, 0, len(it))
			for k := range it {
				if !isState(menu, k) {
					keys = append(keys, k)
				}
			}
			sort.Strings(keys)
			parts := make([]string, 0, len(keys))
			for _, k := range keys {
				v := fmt.Sprint(it[k])
				if v != "" && (configs.IsSecret(k) || secretProps[menu][k]) {
					v = configs.Mask(menu+"."+k, v)
				}
				parts = append(parts, k+"="+rosQuote(v))
			}
			verb := "add"
			if singletons[menu] {
				verb = "set"
			}
			lines = append(lines, verb+" "+strings.Join(parts, " "))
		}
		if len(lines) == 0 {
			continue
		}
		fmt.Fprintf(&b, "/%s\n", strings.ReplaceAll(menu, "/", " "))
		for _, l := range lines {
			b.WriteString(l + "\n")
		}
	}
	return b.String(), nil
}

// rosQuote quotes a value the way /export does when it needs it.
func rosQuote(v string) string {
	if v == "" || strings.ContainsAny(v, " \t\"\\;=$[]{}") {
		return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(v) + `"`
	}
	return v
}

// parseConfig adds the device's configuration, when the menus were read.
func parseConfig(snap *collector.Snapshot, raw collector.Raw, key string) error {
	if _, ok := raw["system/identity.json"]; !ok {
		return nil
	}
	read := 0
	for _, m := range configMenus {
		if _, ok := raw[m+".json"]; ok {
			read++
		}
	}
	if read < 3 { // an old recording, without the config menus
		return nil
	}
	text, err := renderConfig(raw)
	if err != nil || text == "" {
		return err
	}
	snap.Configs = append(snap.Configs, model.ConfigFile{DeviceKey: key, Source: snap.Collector, Name: ConfigName,
		Format: "routeros", Ext: ".rsc", Content: text, Masked: strings.Count(text, configs.MaskPrefix)})
	return nil
}
