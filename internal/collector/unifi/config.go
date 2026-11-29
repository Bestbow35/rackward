package unifi

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/configs"
	"github.com/Bestbow35/rackward/internal/model"
)

// M20 (decision 0035): the site's settings, read with the same View Only
// account. A View Only account doesn't get UniFi's secret fields (x_*);
// they're masked anyway.
const (
	FileWLANs            = "rest/wlanconf.json"
	FileFirewallRules    = "rest/firewallrule.json"
	FileFirewallGroups   = "rest/firewallgroup.json"
	FileRouting          = "rest/routing.json"
	FileDynamicDNS       = "rest/dynamicdns.json"
	FileRadius           = "rest/radiusprofile.json"
	FileFirewallPolicies = "v2/firewall-policies.json" // zone-based firewall (Network 9+)
)

// Config names.
const (
	ConfigSite   = "UniFi site settings"
	ConfigDevice = "UniFi device settings"
)

// siteSections are the site config's parts, in order: raw file → section.
var siteSections = []struct{ file, section string }{
	{FileNetworks, "network"},
	{FileWLANs, "wifi"},
	{FilePortProfiles, "port profile"},
	{FileForwards, "port forward"},
	{FileFirewallRules, "firewall rule"},
	{FileFirewallGroups, "firewall group"},
	{FileFirewallPolicies, "firewall policy"},
	{FileRouting, "route"},
	{FileDynamicDNS, "dynamic dns"},
	{FileRadius, "radius profile"},
	{FileSettings, "setting"},
}

// runtime are fields that change without anyone changing a setting.
var runtime = map[string]bool{"hits": true, "last_hit": true, "last_hit_ts": true}

func dropRuntime(k string) bool { return runtime[k] }

// siteConfig renders the site's settings: one [section "name"] per item.
func siteConfig(raw collector.Raw) (string, error) {
	var b strings.Builder
	read := false
	for _, s := range siteSections {
		body, ok := raw[s.file]
		if !ok {
			continue
		}
		read = true
		v, err := configs.Decode(body)
		if err != nil {
			return "", fmt.Errorf("unifi %s: %w", s.file, err)
		}
		items, _ := v.([]any)
		if m, ok := v.(map[string]any); ok {
			items, _ = m["data"].([]any)
		}
		type entry struct {
			name string
			v    any
		}
		var es []entry
		for _, it := range items {
			m, ok := it.(map[string]any)
			if !ok {
				continue
			}
			es = append(es, entry{itemName(m), m})
		}
		sort.SliceStable(es, func(i, j int) bool { return es[i].name < es[j].name })
		for _, e := range es {
			text, _ := configs.JSON(e.v, dropRuntime)
			fmt.Fprintf(&b, "[%s %q]\n%s", s.section, e.name, text)
		}
	}
	if !read {
		return "", nil
	}
	return b.String(), nil
}

func itemName(m map[string]any) string {
	for _, k := range []string{"name", "key", "_id"} {
		if s, ok := m[k].(string); ok && s != "" {
			if id, ok := m["_id"].(string); ok && k != "_id" && k != "key" {
				return s + " " + id
			}
			return s
		}
	}
	return ""
}

// deviceSettings are the fields of a device's record that are settings (the
// rest of it is state).
var deviceSettings = []string{
	"name", "config_network", "config_network_lan", "mgmt_network_id", "ethernet_overrides",
	"led_override", "led_override_color", "led_override_color_brightness", "outdoor_mode_override",
	"snmp_contact", "snmp_location", "stp_priority", "stp_version", "jumboframe_enabled", "flowctrl_enabled",
	"dot1x_portctrl_enabled", "lcm_brightness_override", "lcm_night_mode_begins", "lcm_night_mode_ends",
	"lcm_orientation_override", "atf_enabled", "mesh_sta_vap_enabled",
}

// radioSettings are a radio's settings.
var radioSettings = map[string]bool{
	"radio": true, "name": true, "channel": true, "ht": true, "tx_power_mode": true, "tx_power": true,
	"min_rssi_enabled": true, "min_rssi": true, "antenna_gain": true, "antenna_id": true, "vwire_enabled": true,
}

// deviceConfigs renders each device's settings: [settings], one [port N]
// per port override, one [radio X] per radio.
func deviceConfigs(snap *collector.Snapshot, raw collector.Raw) error {
	body, ok := raw[FileDevices]
	if !ok {
		return nil
	}
	v, err := configs.Decode(body)
	if err != nil {
		return fmt.Errorf("unifi %s: %w", FileDevices, err)
	}
	m, _ := v.(map[string]any)
	data, _ := m["data"].([]any)
	for _, it := range data {
		d, ok := it.(map[string]any)
		if !ok {
			continue
		}
		mac, _ := d["mac"].(string)
		mac = model.MustMAC(mac)
		if mac == "" {
			continue
		}
		set := map[string]any{}
		for _, k := range deviceSettings {
			if x, ok := d[k]; ok {
				set[k] = x
			}
		}
		var b strings.Builder
		text, _ := configs.JSON(set, nil)
		b.WriteString("[settings]\n" + text)
		if po, ok := d["port_overrides"].([]any); ok {
			sort.SliceStable(po, func(i, j int) bool { return portIdx(po[i]) < portIdx(po[j]) })
			for _, p := range po {
				text, _ := configs.JSON(p, func(k string) bool { return k == "port_idx" })
				fmt.Fprintf(&b, "[port %d]\n%s", portIdx(p), text)
			}
		}
		if rt, ok := d["radio_table"].([]any); ok {
			for _, r := range rt {
				rm, ok := r.(map[string]any)
				if !ok {
					continue
				}
				text, _ := configs.JSON(rm, func(k string) bool { return !radioSettings[k] })
				name, _ := rm["radio"].(string)
				fmt.Fprintf(&b, "[radio %s]\n%s", name, text)
			}
		}
		content := b.String()
		snap.Configs = append(snap.Configs, model.ConfigFile{DeviceKey: "mac:" + mac, Source: snap.Collector, Name: ConfigDevice,
			Format: "ini", Ext: ".txt", Content: content, Masked: strings.Count(content, configs.MaskPrefix)})
	}
	return nil
}

func portIdx(p any) int {
	m, _ := p.(map[string]any)
	switch n := m["port_idx"].(type) {
	case json.Number:
		i, _ := n.Int64()
		return int(i)
	case float64:
		return int(n)
	}
	return 0
}

// parseConfigs adds the site's and every device's settings.
func parseConfigs(snap *collector.Snapshot, raw collector.Raw, gwKey string) error {
	if err := deviceConfigs(snap, raw); err != nil {
		return err
	}
	site, err := siteConfig(raw)
	if err != nil || site == "" {
		return err
	}
	snap.Configs = append(snap.Configs, model.ConfigFile{DeviceKey: gwKey, Source: snap.Collector, Name: ConfigSite,
		Format: "ini", Ext: ".txt", Content: site, Masked: strings.Count(site, configs.MaskPrefix)})
	return nil
}
