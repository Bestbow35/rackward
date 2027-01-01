package scrub

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/netip"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/backupapps"
	"github.com/Bestbow35/rackward/internal/collector/crowdsec"
	"github.com/Bestbow35/rackward/internal/collector/cups"
	"github.com/Bestbow35/rackward/internal/collector/dns"
	"github.com/Bestbow35/rackward/internal/collector/docker"
	"github.com/Bestbow35/rackward/internal/collector/easysmart"
	"github.com/Bestbow35/rackward/internal/collector/headscale"
	"github.com/Bestbow35/rackward/internal/collector/kubernetes"
	"github.com/Bestbow35/rackward/internal/collector/mikrotik"
	"github.com/Bestbow35/rackward/internal/collector/netbird"
	"github.com/Bestbow35/rackward/internal/collector/omada"
	"github.com/Bestbow35/rackward/internal/collector/proxmox"
	"github.com/Bestbow35/rackward/internal/collector/proxy"
	"github.com/Bestbow35/rackward/internal/collector/qnap"
	"github.com/Bestbow35/rackward/internal/collector/router"
	"github.com/Bestbow35/rackward/internal/collector/snmp"
	"github.com/Bestbow35/rackward/internal/collector/swos"
	"github.com/Bestbow35/rackward/internal/collector/synology"
	"github.com/Bestbow35/rackward/internal/collector/truenas"
	"github.com/Bestbow35/rackward/internal/collector/unifi"
	"github.com/Bestbow35/rackward/internal/collector/unifidrive"
	"github.com/Bestbow35/rackward/internal/collector/unraid"
	"github.com/Bestbow35/rackward/internal/configs"
	"github.com/Bestbow35/rackward/internal/media"
)

// mediaWireTypes: a media recording names each app's kind in apps.json, and
// every file is <app>/<endpoint> (decision 0012).
func mediaWireTypes(raw collector.Raw) (func(string) any, error) {
	var m struct {
		Apps []media.App `json:"apps"`
	}
	if err := json.Unmarshal(raw["apps.json"], &m); err != nil {
		return nil, fmt.Errorf("scrub: media apps.json: %w", err)
	}
	kinds := map[string]string{}
	for _, a := range m.Apps {
		kinds[a.Name] = a.Kind
	}
	return func(file string) any {
		if file == "apps.json" {
			return &struct {
				At   any         `json:"at"`
				Apps []media.App `json:"apps"`
			}{}
		}
		app, rest, ok := strings.Cut(file, "/")
		if !ok || kinds[app] == "" {
			return nil
		}
		return media.WireType(kinds[app], rest) // .txt files: nil here, scrubbed as free text below
	}, nil
}

// wireTypes maps a collector kind to its fixture wire types.
var wireTypes = map[string]func(file string) any{
	unifi.Kind:      unifi.WireType,
	headscale.Kind:  headscale.WireType,
	crowdsec.Kind:   crowdsec.WireType,
	netbird.Kind:    netbird.WireType,
	omada.Kind:      omada.WireType,
	proxmox.Kind:    proxmox.WireType,
	mikrotik.Kind:   mikrotik.WireType,
	truenas.Kind:    truenas.WireType,
	unraid.Kind:     unraid.WireType,
	synology.Kind:   synology.WireType,
	unifidrive.Kind: unifidrive.WireType,
	qnap.Kind:       qnap.WireType,
	cups.Kind:       cups.WireType,
	// Routers (M13): their _host.txt, _at.txt and _missing.txt are handled after the JSON files.
	router.KindOpenWrt:  router.OpenWrtWireType,
	router.KindOPNsense: router.OPNsenseWireType,
	router.KindPfSense:  router.PfSenseWireType,
	router.KindFritzBox: router.FritzBoxWireType,
	router.KindVelop:    router.VelopWireType,
	router.KindEdgeOS:   router.EdgeOSWireType,
	router.KindGenieACS: router.GenieACSWireType,
	// Docker hosts and Portainer (M14): _host.txt (one per environment) and _missing.txt after the JSON files.
	docker.Kind:          docker.WireType,
	docker.KindPortainer: docker.WireType,
	kubernetes.Kind:      kubernetes.WireType,
	// Komodo, Arcane and Dockhand (decision 0158): _host.txt and _missing.txt as Portainer's.
	docker.KindKomodo:   docker.ManagerWireType(docker.KindKomodo),
	docker.KindArcane:   docker.ManagerWireType(docker.KindArcane),
	docker.KindDockhand: docker.ManagerWireType(docker.KindDockhand),
	proxy.KindPangolin:  proxy.PangolinWireType,
	// DNS / DHCP servers (M15): _url.txt, _at.txt and _missing.txt after the JSON files.
	dns.KindPihole:     dns.PiholeWireType,
	easysmart.Kind:     easysmart.WireType,
	dns.KindAdGuard:    dns.AdGuardWireType,
	dns.KindTechnitium: dns.TechnitiumWireType,
	dns.KindTelltale:   dns.TelltaleWireType,
	dns.KindKea:        dns.KeaWireType,
	// Backup programs (decision 0157).
	backupapps.KindDuplicati: backupapps.WireType,
	backupapps.KindKopia:     backupapps.WireType,
	backupapps.KindBackrest:  backupapps.WireType,
	backupapps.KindUrBackup:  backupapps.WireType,
	backupapps.KindZerobyte:  backupapps.WireType,

	backupapps.KindHealthchecks: backupapps.WireType,
}

// Files scrubs one collector's raw capture. Files the parser does not read
// are dropped (listed in the returned skipped slice), never copied.
func (m *Map) Files(kind string, raw collector.Raw) (out collector.Raw, skipped []string, err error) {
	out = collector.Raw{}
	if kind == snmp.Kind {
		for _, f := range raw.Files() {
			if f == snmp.TargetFile {
				m.CollectText(string(raw[f]))
				out[f] = []byte(m.Text(string(raw[f])))
				continue
			}
			if !snmp.IsWalk(f) {
				skipped = append(skipped, f)
				continue
			}
			w, err := snmp.ParseWalk(raw[f])
			if err != nil {
				return nil, nil, err
			}
			out[f] = snmp.Scrub(w, m).Encode()
		}
		return out, skipped, nil
	}
	if kind == swos.Kind {
		for _, f := range raw.Files() {
			if f == swos.FileBackup { // M20: the data files in one document, secrets masked at fetch
				v, err := swos.ParseBackup(raw[f])
				if err != nil {
					return nil, nil, fmt.Errorf("%s: %w", f, err)
				}
				m.swosValue(&v, "")
				out[f] = swos.EncodeBackup(&v)
				continue
			}
			if !strings.HasSuffix(f, ".b") {
				skipped = append(skipped, f)
				continue
			}
			v, err := swos.ParseB(raw[f])
			if err != nil {
				return nil, nil, fmt.Errorf("%s: %w", f, err)
			}
			m.swosValue(&v, "")
			out[f] = v.Encode()
		}
		return out, skipped, nil
	}
	wt, ok := wireTypes[kind]
	if kind == media.Kind {
		var err error
		if wt, err = mediaWireTypes(raw); err != nil {
			return nil, nil, err
		}
		ok = true
	}
	if !ok {
		return nil, nil, fmt.Errorf("scrub: unknown collector kind %q", kind)
	}
	type doc struct {
		file string
		v    any
	}
	var docs []doc
	for _, f := range raw.Files() {
		v := wt(f)
		if v == nil {
			skipped = append(skipped, f)
			continue
		}
		if err := json.Unmarshal(raw[f], v); err != nil {
			return nil, nil, fmt.Errorf("%s: %w", f, err)
		}
		docs = append(docs, doc{f, v})
	}
	// Pass 0: root folders (kept inside paths). Pass 1: register names/serials
	// (typed) and MACs/IPs (text) before any replacement, so paths and
	// cross-file references map consistently.
	for _, d := range docs {
		m.CollectRoots(d.v)
	}
	for _, d := range docs {
		b, err := json.Marshal(d.v)
		if err != nil {
			return nil, nil, err
		}
		m.CollectText(string(b))
		m.Struct(d.v)
	}
	for _, d := range docs {
		b, err := json.MarshalIndent(d.v, "", "  ")
		if err != nil {
			return nil, nil, err
		}
		out[m.Path(d.file)] = append([]byte(m.Text(string(b))), '\n')
	}
	if kind == router.KindOpenWrt || kind == router.KindOPNsense || kind == router.KindPfSense || kind == router.KindFritzBox || kind == router.KindVelop || kind == router.KindEdgeOS || kind == router.KindGenieACS {
		var rest []string
		for _, f := range skipped {
			switch f {
			case router.FileHost: // an address
				m.CollectText(string(raw[f]))
				out[f] = []byte(m.Text(string(raw[f])))
			case router.FileAt: // a time
				out[f] = raw[f]
			case router.FileMissing: // why parts weren't read
				out[f] = []byte(m.FreeText(string(raw[f])))
			default:
				rest = append(rest, f)
			}
		}
		skipped = rest
	}
	if slices.Contains([]string{dns.KindPihole, dns.KindAdGuard, dns.KindTechnitium, dns.KindTelltale, dns.KindKea}, kind) {
		var rest []string
		for _, f := range skipped {
			switch f {
			case dns.FileURL: // the server's address
				m.CollectText(string(raw[f]))
				out[f] = []byte(m.Text(string(raw[f])))
			case dns.FileAt:
				out[f] = raw[f]
			case dns.FileMissing:
				out[f] = []byte(m.FreeText(string(raw[f])))
			default:
				rest = append(rest, f)
			}
		}
		skipped = rest
	}
	if slices.Contains([]string{docker.Kind, docker.KindPortainer, docker.KindKomodo, docker.KindArcane, docker.KindDockhand}, kind) {
		var rest []string
		for _, f := range skipped {
			switch path.Base(f) {
			case docker.FileHost: // addresses
				m.CollectText(string(raw[f]))
				out[m.Path(f)] = []byte(m.Text(string(raw[f])))
			case docker.FileMissing: // why parts weren't read (environment names in it)
				out[f] = []byte(m.FreeText(string(raw[f])))
			default:
				rest = append(rest, f)
			}
		}
		skipped = rest
	}
	if kind == media.Kind { // versions, errors, warnings: free text
		var rest []string
		for _, f := range skipped {
			if strings.HasSuffix(f, ".txt") {
				out[m.Path(f)] = []byte(m.FreeText(string(raw[f])))
				continue
			}
			rest = append(rest, f)
		}
		skipped = rest
	}
	return out, skipped, nil
}

// swosValue scrubs a SwitchOS document in place, by key.
func (m *Map) swosValue(v *swos.Value, key string) {
	switch v.Kind {
	case swos.KindObject:
		for i := range v.Fields {
			m.swosValue(&v.Fields[i].Value, v.Fields[i].Key)
		}
	case swos.KindArray:
		for i := range v.Items {
			m.swosValue(&v.Items[i], key)
		}
	case swos.KindString:
		switch key {
		case "mac", "rmac", "adr":
			if mac := v.MAC(); mac != "" && mac != "00:00:00:00:00:00" {
				b, _ := hex.DecodeString(strings.ReplaceAll(m.MAC(mac), ":", ""))
				v.Str = b
			}
		case "id", "ci", "loc", "com":
			if t := v.Text(); t != "" && !strings.HasPrefix(t, configs.MaskPrefix) {
				v.Str = []byte(m.Name(t))
			}
		case "sid", "ser":
			if t := v.Text(); t != "" {
				v.Str = []byte(m.Serial(t))
			}
		case "nm":
			if t := v.Text(); t != "" {
				v.Str = []byte(m.Label(t))
			}
		}
	case swos.KindInt:
		switch key {
		case "cip", "ip", "gw", "dns", "cgw", "cdns":
			if s := v.IPv4LE(); s != "" {
				a, err := netip.ParseAddr(m.IP(s))
				if err == nil {
					b := a.As4()
					v.Int = uint64(binary.LittleEndian.Uint32(b[:]))
				}
			}
		}
	}
}

// Leaks searches scrubbed output (contents and file names) for any real
// value in the mapping, in every encoding we know of.
func (m *Map) Leaks(out collector.Raw) []string {
	type needle struct{ what, s string }
	var ns []needle
	for real := range m.MACs {
		h := strings.ReplaceAll(real, ":", "")
		ns = append(ns, needle{"MAC " + real, real}, needle{"MAC " + real, h},
			needle{"MAC " + real, strings.ReplaceAll(real, ":", "-")})
		if b, err := hex.DecodeString(h); err == nil && len(b) == 6 {
			// An SNMP table index (MAC table rows: ".<b0>.<b1>….<b5> ").
			ns = append(ns, needle{"MAC " + real + " (OID index)",
				fmt.Sprintf(".%d.%d.%d.%d.%d.%d ", b[0], b[1], b[2], b[3], b[4], b[5])})
		}
	}
	for real := range m.IPv4 {
		a, err := netip.ParseAddr(real)
		if err != nil {
			continue
		}
		b := a.As4()
		ns = append(ns, needle{"IPv4 " + real + " (OID index)", "." + real + " "},
			needle{"IPv4 " + real + " (little-endian hex)", fmt.Sprintf("%08x", binary.LittleEndian.Uint32(b[:]))},
			needle{"IPv4 " + real + " (big-endian hex)", fmt.Sprintf("%08x", binary.BigEndian.Uint32(b[:]))})
	}
	allowed := map[string]bool{}
	for _, a := range m.Allow {
		allowed[strings.ToLower(a)] = true
	}
	words := func(tbl map[string]string, what string) {
		for real := range tbl {
			// Root-folder segments are kept in paths on purpose (mount names
			// such as "Movies"); a library titled the same is no leak.
			if len(real) < 3 || allowed[strings.ToLower(real)] || m.roots[real] {
				continue
			}
			ns = append(ns, needle{what + " " + real, real},
				needle{what + " " + real + " (hex-encoded)", hex.EncodeToString([]byte(real))})
		}
	}
	words(m.Names, "name")
	words(m.Labels, "label")
	words(m.Serials, "serial")
	words(m.IDs, "ID")

	ip4 := map[string]bool{}
	for r := range m.IPv4 {
		ip4[r] = true
	}
	ip6 := map[string]bool{}
	for r := range m.IPv6 {
		ip6[r] = true
	}

	var found []string
	for _, f := range out.Files() {
		hay := append([]byte(f+"\n"), out[f]...)
		low := bytes.ToLower(hay)
		for _, n := range ns {
			needleLow := []byte(strings.ToLower(n.s))
			if len(n.s) <= 4 {
				// Short names: whole words only.
				re := regexp.MustCompile(`(?i)\b` + regexp.QuoteMeta(n.s) + `\b`)
				if re.Match(hay) {
					found = append(found, f+": "+n.what)
				}
				continue
			}
			if bytes.Contains(low, needleLow) {
				found = append(found, f+": "+n.what)
			}
		}
		for _, x := range reIPv4.FindAll(hay, -1) {
			if ip4[string(x)] && !allowed[string(x)] {
				found = append(found, f+": IPv4 "+string(x))
			}
		}
		for _, x := range reIPv6.FindAll(hay, -1) {
			if a, err := netip.ParseAddr(string(x)); err == nil && ip6[a.String()] {
				found = append(found, f+": IPv6 "+string(x))
			}
		}
	}
	sort.Strings(found)
	return dedupe(found)
}

func dedupe(xs []string) []string {
	var out []string
	for i, x := range xs {
		if i == 0 || x != xs[i-1] {
			out = append(out, x)
		}
	}
	return out
}
