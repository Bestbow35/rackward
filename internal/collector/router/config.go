package router

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/configs"
	"github.com/Bestbow35/rackward/internal/model"
)

// Config files (M20, decision 0035), masked when fetched.
const (
	// OwConfig is OpenWrt's UCI configuration, rendered like `uci export`,
	// from the `uci get` reads (the ACL names each package).
	OwConfig = "config.uci"
	// OpnConfig is OPNsense's config.xml (core/backup/download/this), read
	// only if the user was given "Diagnostics: Configuration History".
	OpnConfig = "config.xml"
)

// Config names.
const (
	ConfigOpenWrt  = "OpenWrt configuration"
	ConfigOPNsense = "OPNsense config.xml"
)

// owConfigPackages are the UCI packages kept in the config, in order. rpcd
// is left out: it holds the login's password hash.
var owConfigPackages = []string{"system", "network", "wireless", "dhcp", "firewall", "dropbear", "uhttpd", "upnpd"}

// owSecretOptions are UCI options that hold secrets beyond configs.IsSecret.
var owSecretOptions = map[string]bool{"key": true, "auth_secret": true, "acct_secret": true, "sae_password": true}

// renderUCI renders one package's `uci get` answer like `uci export`:
// sections in config order, options sorted, secrets masked.
func renderUCI(pkg string, data []byte) (string, error) {
	var doc struct {
		Values map[string]map[string]any `json:"values"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return "", fmt.Errorf("uci %s: %w", pkg, err)
	}
	type sec struct {
		name, typ string
		anon      bool
		index     float64
		opts      map[string]any
	}
	var secs []sec
	for name, s := range doc.Values {
		x := sec{name: name, opts: map[string]any{}}
		for k, v := range s {
			switch k {
			case ".type":
				x.typ, _ = v.(string)
			case ".anonymous":
				x.anon, _ = v.(bool)
			case ".index":
				x.index, _ = v.(float64)
			case ".name":
			default:
				x.opts[k] = v
			}
		}
		secs = append(secs, x)
	}
	sort.SliceStable(secs, func(i, j int) bool { return secs[i].index < secs[j].index })
	var b strings.Builder
	fmt.Fprintf(&b, "package %s\n", pkg)
	for _, s := range secs {
		if s.anon {
			fmt.Fprintf(&b, "\nconfig %s\n", s.typ)
		} else {
			fmt.Fprintf(&b, "\nconfig %s '%s'\n", s.typ, s.name)
		}
		keys := make([]string, 0, len(s.opts))
		for k := range s.opts {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			secret := configs.IsSecret(k) || owSecretOptions[k]
			val := func(v any) string {
				t := fmt.Sprint(v)
				if secret {
					t = configs.Mask(pkg+"."+k, t)
				}
				return "'" + strings.ReplaceAll(t, "'", `'\''`) + "'"
			}
			switch v := s.opts[k].(type) {
			case []any:
				for _, e := range v {
					fmt.Fprintf(&b, "\tlist %s %s\n", k, val(e))
				}
			default:
				fmt.Fprintf(&b, "\toption %s %s\n", k, val(v))
			}
		}
	}
	return b.String(), nil
}

// owConfig joins the packages read into one file.
func owConfig(parts map[string][]byte) ([]byte, error) {
	var out []string
	for _, pkg := range owConfigPackages {
		data, ok := parts[pkg]
		if !ok {
			continue
		}
		t, err := renderUCI(pkg, data)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	if len(out) == 0 {
		return nil, nil
	}
	return []byte(strings.Join(out, "\n")), nil
}

// xmlElem is an element holding only text: <name>text</name>.
var xmlElem = regexp.MustCompile(`<([A-Za-z0-9_.:-]+)>([^<]+)</([A-Za-z0-9_.:-]+)>`)

// xmlSecrets are config.xml elements holding secrets beyond
// configs.IsSecret: API keys, certificate private keys, OpenVPN static
// keys, TOTP seeds, SNMP communities, LDAP bind passwords.
var xmlSecrets = map[string]bool{"key": true, "prv": true, "tls": true, "otp_seed": true, "rocommunity": true,
	"ldap_bindpw": true, "shared_key": true, "privatekey": true, "authorizedkeys": true, "radius_secret": true,
	"pre-shared-key": true, "ipsecpsk": true, "pass": true, "bcrypt-hash": true}

// MaskXML masks the text of every secret element of an XML config.
func MaskXML(b []byte) ([]byte, int) {
	n := 0
	out := xmlElem.ReplaceAllFunc(b, func(m []byte) []byte {
		g := xmlElem.FindSubmatch(m)
		name := string(g[1])
		if name != string(g[3]) || (!xmlSecrets[strings.ToLower(name)] && !configs.IsSecret(name)) {
			return m
		}
		if strings.HasPrefix(string(g[2]), configs.MaskPrefix) {
			return m
		}
		n++
		return []byte("<" + name + ">" + configs.Mask(name, string(g[2])) + "</" + name + ">")
	})
	return out, n
}

// fetchOPNsenseConfig reads config.xml. A 403 means the user wasn't given
// the privilege, which is the default (it can also revert the config): not
// a part missing.
func fetchOPNsenseConfig(ctx context.Context, hc *http.Client, base string) ([]byte, string) {
	body, err := httpx.Get(ctx, hc, base+"/api/core/backup/download/this")
	if err != nil {
		var se *httpx.StatusError
		if errors.As(err, &se) && (se.Code == http.StatusForbidden || se.Code == http.StatusUnauthorized || se.Code == http.StatusNotFound) {
			return nil, ""
		}
		return nil, "configuration: " + err.Error()
	}
	if !strings.Contains(string(body[:min(len(body), 200)]), "<opnsense") {
		return nil, "configuration: the answer isn't a config.xml"
	}
	masked, _ := MaskXML(body)
	return masked, ""
}

// addConfig adds a raw config file to the router's snapshot.
func addConfig(snap *collector.Snapshot, raw collector.Raw, kind string) {
	var c model.ConfigFile
	switch kind {
	case KindOpenWrt:
		c = model.ConfigFile{Name: ConfigOpenWrt, Format: "uci", Ext: ".txt", Content: string(raw[OwConfig])}
	case KindOPNsense:
		c = model.ConfigFile{Name: ConfigOPNsense, Format: "xml", Ext: ".xml", Content: string(raw[OpnConfig])}
	default:
		return
	}
	if c.Content == "" {
		return
	}
	c.DeviceKey, c.Source = deviceKey, snap.Collector
	c.Masked = strings.Count(c.Content, configs.MaskPrefix)
	snap.Configs = append(snap.Configs, c)
}
