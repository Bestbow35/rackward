package config

import (
	"os"
	"strings"
	"testing"
	"time"
)

func env(m map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
}

func mustParse(t *testing.T, yml string, e map[string]string) *Result {
	t.Helper()
	r, err := Parse([]byte(yml), env(e))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	return r
}

func TestEmptyFileGivesDefaults(t *testing.T) {
	c := mustParse(t, "", nil).Config
	if c.Server.Listen != ":8080" || c.Storage.Path != "./data/rackward.db" {
		t.Errorf("server/storage defaults: %+v %+v", c.Server, c.Storage)
	}
	if c.Schedule.Collectors != 5*time.Minute || c.Schedule.Checks != time.Minute ||
		c.Schedule.Health != 15*time.Minute || c.Schedule.GoneAfterCycles != 2 {
		t.Errorf("schedule defaults (plan §7): %+v", c.Schedule)
	}
	if c.Retention.CheckResults != 7*24*time.Hour {
		t.Errorf("retention default: %v", c.Retention.CheckResults)
	}
	if c.Faceplates.Online {
		t.Error("faceplates.online must default to false")
	}
}

func TestEnvReferenceExpansion(t *testing.T) {
	yml := `
collectors:
  mikrotik:
    - name: sw
      enabled: true
      url: https://10.0.0.2
      username: rackward
      password: ${MT_PASS}
`
	// A password that YAML would otherwise read as a bool/number must stay a string.
	c := mustParse(t, yml, map[string]string{"MT_PASS": "true"}).Config
	if got := c.Collectors.MikroTik[0].Password; got != "true" {
		t.Errorf("password = %q, want %q", got, "true")
	}
	c = mustParse(t, yml, map[string]string{"MT_PASS": "p@$$w0rd${x"}).Config
	if got := c.Collectors.MikroTik[0].Password; got != "p@$$w0rd${x" {
		t.Errorf("expanded value must not be re-expanded: %q", got)
	}
}

func TestMissingSecretNamesFieldAndEnvVar(t *testing.T) {
	yml := `
collectors:
  proxmox:
    - name: pve
      enabled: true
      url: https://10.0.0.10:8006
      token_id: "rackward@pve!rackward"
      token_secret: ${PVE_SECRET}
`
	_, err := Parse([]byte(yml), env(nil))
	if err == nil || !IsValidation(err) {
		t.Fatalf("want validation error, got %v", err)
	}
	msg := err.Error()
	for _, want := range []string{"collectors.proxmox[0].token_secret: required", "PVE_SECRET"} {
		if !strings.Contains(msg, want) {
			t.Errorf("error %q should mention %q", msg, want)
		}
	}
}

func TestDisabledCollectorNeedsNoSecrets(t *testing.T) {
	yml := `
collectors:
  proxmox:
    - name: pve
      enabled: false
      token_secret: ${PVE_SECRET}
`
	mustParse(t, yml, nil)
}

func TestUnknownKeyIsRejected(t *testing.T) {
	_, err := Parse([]byte("server:\n  lisen: \":9000\"\n"), env(nil))
	if err == nil || !strings.Contains(err.Error(), "lisen") {
		t.Fatalf("want error naming the unknown key, got %v", err)
	}
}

func TestAllProblemsReportedTogether(t *testing.T) {
	yml := `
server: { listen: "nonsense" }
log: { level: loud }
schedule: { collectors: 30s, collector_timeout: 1m }
collectors:
  mikrotik:
    - { name: a, enabled: true, url: "ftp://x" }
    - { name: a, enabled: false }
alerts:
  rules:
    - { name: r, notify: [nowhere] }
`
	_, err := Parse([]byte(yml), env(nil))
	if err == nil {
		t.Fatal("want error")
	}
	for _, want := range []string{
		"server.listen", "log.level", "schedule.collector_timeout",
		"collectors.mikrotik[0].url", "collectors.mikrotik[0].username",
		"collectors.mikrotik[1].name: duplicate", "alerts.rules[0].match.kind",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("missing %q in:\n%v", want, err)
		}
	}
}

func TestRackwardEnvOverlay(t *testing.T) {
	c := mustParse(t, "server: { listen: \":8080\" }\n", map[string]string{
		"RACKWARD_SERVER_LISTEN":              "127.0.0.1:9999",
		"RACKWARD_SCHEDULE_COLLECTOR_TIMEOUT": "20s",
		"RACKWARD_SCHEDULE_GONE_AFTER_CYCLES": "3",
		"RACKWARD_FACEPLATES_ONLINE":          "true",
		"RACKWARD_UNIFI_PASSWORD":             "not-a-section, ignored",
	}).Config
	if c.Server.Listen != "127.0.0.1:9999" || c.Schedule.CollectorTimeout != 20*time.Second ||
		c.Schedule.GoneAfterCycles != 3 || !c.Faceplates.Online {
		t.Errorf("overlay not applied: %+v %+v %+v", c.Server, c.Schedule, c.Faceplates)
	}
	_, err := Parse(nil, env(map[string]string{"RACKWARD_SCHEDULE_CHECKS": "soon"}))
	if err == nil || !strings.Contains(err.Error(), "RACKWARD_SCHEDULE_CHECKS") {
		t.Errorf("bad overlay value should name the env var, got %v", err)
	}
}

func TestInsecureAndPlainHTTPWarn(t *testing.T) {
	yml := `
collectors:
  unifi:
    - { name: u, enabled: true, url: "https://10.0.0.1", api_key: k, insecure: true }
  mikrotik:
    - { name: m, enabled: true, url: "http://10.0.0.2", username: a, password: b }
`
	w := strings.Join(mustParse(t, yml, nil).Warnings, "\n")
	if !strings.Contains(w, "collectors.unifi[0].insecure") || !strings.Contains(w, "collectors.mikrotik[0].url: plain http") {
		t.Errorf("warnings: %s", w)
	}
}

// A remembered certificate takes the place of insecure (decision 0204).
func TestRememberedCertificate(t *testing.T) {
	fp := strings.Repeat("0A:", 31) + "0A"
	yml := func(url, pin string) string {
		return `
collectors:
  unifi:
    - { name: u, enabled: true, url: "https://10.0.0.1", api_key: k, cert_sha256: "` + fp + `" }
  mikrotik:
    - { name: m, enabled: true, url: "` + url + `", username: a, password: b, insecure: true, cert_sha256: "` + pin + `" }
`
	}
	r := mustParse(t, yml("https://10.0.0.2", strings.ReplaceAll(fp, ":", "")), nil)
	w := strings.Join(r.Warnings, "\n")
	if r.Config.Collectors.UniFi[0].CertSHA256 != fp || strings.Contains(w, "verification is disabled") || strings.Contains(w, "unifi[0]") {
		t.Errorf("a remembered certificate is verification: %q", w)
	}
	if !strings.Contains(w, "collectors.mikrotik[0].insecure: not used") {
		t.Errorf("insecure beside cert_sha256: %q", w)
	}
	if w := strings.Join(mustParse(t, yml("http://10.0.0.2", fp), nil).Warnings, "\n"); !strings.Contains(w, "collectors.mikrotik[0].cert_sha256: not used") {
		t.Errorf("cert_sha256 without https: %q", w)
	}
	if _, err := Parse([]byte(yml("https://10.0.0.2", "AB:CD")), env(nil)); err == nil || !strings.Contains(err.Error(), "collectors.mikrotik[0].cert_sha256: must be") {
		t.Errorf("not a fingerprint: %v", err)
	}
}

func TestSwOSAndSNMPv1(t *testing.T) {
	yml := `
collectors:
  swos:
    - { name: crs, enabled: true, url: "http://10.0.0.2", password: "${SW}" }
  snmp:
    - { name: crs-snmp, enabled: true, target: 10.0.0.2, version: v1, community: public }
`
	r := mustParse(t, yml, map[string]string{"SW": "pw"})
	if got := r.Config.Collectors.SwOS[0].Username; got != "admin" {
		t.Errorf("swos username default = %q, want admin", got)
	}
	if w := strings.Join(r.Warnings, "\n"); !strings.Contains(w, "collectors.swos[0].url: SwitchOS supports only plain HTTP") {
		t.Errorf("want plain-HTTP warning, got %q", w)
	}
	// SwitchOS's default admin password is blank, so empty is allowed but warned about.
	r = mustParse(t, yml, nil)
	if w := strings.Join(r.Warnings, "\n"); !strings.Contains(w, "collectors.swos[0].password: empty") {
		t.Errorf("empty swos password should warn, got %q", w)
	}
	_, err := Parse([]byte("collectors:\n  snmp:\n    - { name: s, enabled: true, target: x, version: v1 }\n"), env(nil))
	if err == nil || !strings.Contains(err.Error(), "collectors.snmp[0].community: required") {
		t.Errorf("v1 without community should fail, got %v", err)
	}
	_, err = Parse([]byte("collectors:\n  snmp:\n    - { name: s, enabled: true, target: x, version: v3, username: u, auth_protocol: SHA, auth_password: short }\n"), env(nil))
	if err == nil || !strings.Contains(err.Error(), "collectors.snmp[0].auth_password: must be at least 8 characters") {
		t.Errorf("a v3 password under 8 characters should fail, got %v", err)
	}
}

// The committed example must always stay valid.
func TestExampleConfigIsValid(t *testing.T) {
	data, err := os.ReadFile("../../config.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	secrets := map[string]string{}
	for _, k := range []string{
		"RACKWARD_UNIFI_PASSWORD", "RACKWARD_MIKROTIK_PASSWORD", "RACKWARD_SWOS_PASSWORD", "RACKWARD_PROXMOX_TOKEN_SECRET",
		"RACKWARD_TRUENAS_API_KEY", "RACKWARD_ADMIN_PASSWORD_HASH", "RACKWARD_SNMP_AUTH", "RACKWARD_SNMP_PRIV", "RACKWARD_NOTIFY_NTFY",
	} {
		secrets[k] = "x"
	}
	secrets["RACKWARD_ADMIN_PASSWORD_HASH"] = testHash
	r, err := Parse(data, env(secrets))
	if err != nil {
		t.Fatalf("config.example.yaml: %v", err)
	}
	if len(r.Config.Collectors.Proxmox) != 1 || len(r.Config.Alerts.Rules) != 3 || !r.Config.Alerts.Rules[0].Immediate ||
		r.Config.Alerts.Rules[2].CooldownOrDefault() != 30*time.Minute {
		t.Errorf("example not fully decoded: %+v", r.Config.Collectors)
	}
}

func TestSampleConfigIsValid(t *testing.T) {
	data, err := os.ReadFile("../../testdata/config/sample.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Parse(data, env(nil)); err != nil {
		t.Fatalf("testdata/config/sample.yaml: %v", err)
	}
}

const testHash = "$2a$04$pEqzSPuk1Al3VttS3XJL1.l31IXHABxwd3JgX3HZCXj3dFrFAPVf2" // "correct horse"

func TestAuthDefaultsToPassword(t *testing.T) {
	c := mustParse(t, "", nil).Config
	if c.Server.Auth != AuthPassword || c.Server.SessionTTL != 7*24*time.Hour {
		t.Errorf("auth defaults: %+v", c.Server)
	}
	// Without a hash it's still servable: the first visit creates the account (decision 0027).
	if err := c.RequireAuthReady(); err != nil {
		t.Errorf("password mode without a hash: %v", err)
	}
	c = mustParse(t, "", map[string]string{"RACKWARD_SERVER_ADMIN_PASSWORD_HASH": testHash}).Config
	if err := c.RequireAuthReady(); err != nil {
		t.Errorf("hash from env: %v", err)
	}
}

func TestAuthValidation(t *testing.T) {
	_, err := Parse([]byte("server: { auth: magic, admin_password_hash: plain }\n"), env(nil))
	if err == nil || !strings.Contains(err.Error(), "server.auth: must be one of") {
		t.Errorf("bad mode: %v", err)
	}
	_, err = Parse([]byte("server: { admin_password_hash: hunter2 }\n"), env(nil))
	if err == nil || !strings.Contains(err.Error(), "server.admin_password_hash: must be a bcrypt hash") {
		t.Errorf("plain-text password must be rejected: %v", err)
	}
	_, err = Parse([]byte("server: { auth: proxy, trusted_proxies: [\"10.0.0.1\", \"nope\"] }\n"), env(nil))
	if err == nil || !strings.Contains(err.Error(), "server.trusted_proxies[1]") {
		t.Errorf("bad proxy CIDR: %v", err)
	}
}

func TestAuthProxyDefaultsAndEnv(t *testing.T) {
	c := mustParse(t, "", map[string]string{
		"RACKWARD_SERVER_AUTH":            "proxy",
		"RACKWARD_SERVER_TRUSTED_PROXIES": "10.0.0.0/24, 10.0.1.5",
	}).Config
	if c.Server.ProxyHeader != "Remote-User" || len(c.Server.TrustedProxies) != 2 || c.Server.TrustedProxies[1] != "10.0.1.5" {
		t.Errorf("proxy settings: %+v", c.Server)
	}
	if err := c.RequireAuthReady(); err != nil {
		t.Errorf("proxy mode needs no password: %v", err)
	}
	c = mustParse(t, "server: { auth: proxy }\n", nil).Config
	if len(c.Server.TrustedProxies) != 2 || c.Server.TrustedProxies[0] != "127.0.0.1" {
		t.Errorf("proxy default trusts loopback only: %v", c.Server.TrustedProxies)
	}
}

// Groups for auth: proxy (decision 0145): both settings or neither.
func TestProxyGroupSettings(t *testing.T) {
	c := mustParse(t, "server: { auth: proxy, proxy_groups_header: Remote-Groups, proxy_admin_groups: [admins, home lab] }\n", nil).Config
	if c.Server.ProxyGroupsHeader != "Remote-Groups" || len(c.Server.ProxyAdminGroups) != 2 {
		t.Errorf("groups: %+v", c.Server)
	}
	for in, want := range map[string]string{
		"proxy_groups_header: Remote-Groups":                                "server.proxy_admin_groups",
		"proxy_admin_groups: [admins]":                                      "server.proxy_groups_header",
		"proxy_groups_header: Remote-Groups, proxy_admin_groups: [\"a,b\"]": "server.proxy_admin_groups[0]",
	} {
		if _, err := Parse([]byte("server: { auth: proxy, "+in+" }\n"), env(nil)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %s", in, err, want)
		}
	}
}

func TestAuthNoneWarns(t *testing.T) {
	w := strings.Join(mustParse(t, "server: { auth: none }\n", nil).Warnings, "\n")
	if !strings.Contains(w, "server.auth: none") {
		t.Errorf("auth none must warn: %q", w)
	}
}

func TestParsePrefix(t *testing.T) {
	for in, want := range map[string]string{"10.0.0.5": "10.0.0.5/32", "10.0.0.7/24": "10.0.0.0/24", "::1": "::1/128"} {
		p, err := ParsePrefix(in)
		if err != nil || p.String() != want {
			t.Errorf("ParsePrefix(%q) = %v, %v; want %s", in, p, err, want)
		}
	}
}

func TestServicesDefaultsAndEnv(t *testing.T) {
	c := mustParse(t, "", nil).Config
	sv := c.Services
	if !sv.DiscoverOn() || sv.Rescan != 24*time.Hour || sv.Retry != 20*time.Second || sv.Timeout != 5*time.Second {
		t.Errorf("services defaults (decision 0011): %+v", sv)
	}
	c = mustParse(t, "", map[string]string{"RACKWARD_SERVICES_DISCOVER": "false", "RACKWARD_SERVICES_RETRY": "10s"}).Config
	if c.Services.DiscoverOn() || c.Services.Retry != 10*time.Second {
		t.Errorf("env overlay: %+v", c.Services)
	}
	c = mustParse(t, "services:\n  discover: false\n  manual:\n    - {name: ping, kind: icmp, target: 10.0.0.1}\n", nil).Config
	if c.Services.DiscoverOn() || c.Services.Manual[0].Interval != time.Minute || c.Services.Manual[0].Timeout != 5*time.Second {
		t.Errorf("yaml: %+v", c.Services)
	}
}

// M30: services.checks: false turns discovery and page reads off with the
// checks, and says so (twice when manual services are listed in vain).
func TestServicesChecksOff(t *testing.T) {
	if c := mustParse(t, "", nil).Config; !c.Services.ChecksOn() || !c.Services.IdentifyOn() {
		t.Errorf("checks are on by default: %+v", c.Services)
	}
	r := mustParse(t, "services:\n  checks: false\n  discover: true\n  identify: true\n  manual:\n    - {name: ping, kind: icmp, target: 10.0.0.1}\n", nil)
	sv := r.Config.Services
	if sv.ChecksOn() || sv.DiscoverOn() || sv.IdentifyOn() {
		t.Errorf("checks off must turn discovery and page reads off: %+v", sv)
	}
	w := strings.Join(r.Warnings, "\n")
	for _, want := range []string{"services.checks: false: no service checks", "services.manual: 1 listed, none checked"} {
		if !strings.Contains(w, want) {
			t.Errorf("missing warning %q in:\n%s", want, w)
		}
	}
	if c := mustParse(t, "", map[string]string{"RACKWARD_SERVICES_CHECKS": "false"}).Config; c.Services.ChecksOn() {
		t.Error("RACKWARD_SERVICES_CHECKS=false is not read")
	}
}

func TestServicesValidation(t *testing.T) {
	_, err := Parse([]byte(`
services:
  timeout: 2m
  extra_ports: [0, 8080]
  manual:
    - {name: a, kind: tcp, target: "10.0.0.1"}
    - {name: a, kind: http, target: "ftp://x", expect: "abc"}
    - {name: c, kind: icmp, target: "10.0.0.1", expect: "200", interval: 1s}
`), env(nil))
	if err == nil {
		t.Fatal("expected problems")
	}
	for _, want := range []string{
		"services.timeout: must be shorter than schedule.checks",
		"services.extra_ports[0]: must be a TCP port",
		"services.manual[0].target: tcp needs host:port",
		"services.manual[1].name: duplicate service name",
		"services.manual[1].target: http needs an http(s) URL",
		"services.manual[1].expect: status codes or ranges",
		"services.manual[2].expect: only for kind http",
		"services.manual[2].interval: must be at least 5s",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("missing %q in:\n%v", want, err)
		}
	}
	r := mustParse(t, "services:\n  manual:\n    - {name: x, kind: http, target: \"https://10.0.0.1/\", insecure: true}\n", nil)
	if !strings.Contains(strings.Join(r.Warnings, "\n"), "services.manual[0].insecure") {
		t.Errorf("insecure warning missing: %v", r.Warnings)
	}
}

func TestOneCollector(t *testing.T) {
	c, probs, warns, err := OneCollector("unifi", map[string]any{"name": "gw", "enabled": true, "url": "https://10.0.0.1",
		"username": "ro", "password": "${RACKWARD_ADMIN_PASSWORD_HASH}", "insecure": true})
	if err != nil || len(probs) != 0 {
		t.Fatalf("%v %v", probs, err)
	}
	u := c.Collectors.UniFi[0]
	if u.Password != "${RACKWARD_ADMIN_PASSWORD_HASH}" || u.Flavor != "unifi-os" || u.Site != "default" {
		t.Fatalf("got %+v (a UI value must not be env-expanded; defaults applied)", u)
	}
	if len(warns) != 1 || warns[0].Field != "insecure" {
		t.Fatalf("warnings %v", warns)
	}
	_, probs, _, _ = OneCollector("proxmox", map[string]any{"name": "pve", "enabled": true, "url": "ftp://x", "token_id": "bad"})
	fields := map[string]bool{}
	for _, p := range probs {
		fields[p.Field] = true
	}
	if !fields["url"] || !fields["token_id"] || !fields["token_secret"] {
		t.Fatalf("problems %v", probs)
	}
	if _, _, _, err := OneCollector("unifi", map[string]any{"name": "x", "nope": 1}); err == nil {
		t.Fatal("unknown field accepted")
	}
}

// metrics.public (M28) is off by default, can be set in the file or the
// environment, and check-config warns when it's on.
func TestMetricsPublic(t *testing.T) {
	r := mustParse(t, "", nil)
	if r.Config.Metrics.Public || strings.Contains(strings.Join(r.Warnings, "\n"), "metrics") {
		t.Errorf("metrics.public is on by default or warns: %+v %v", r.Config.Metrics, r.Warnings)
	}
	for name, r := range map[string]*Result{
		"file": mustParse(t, "metrics: { public: true }\n", nil),
		"env":  mustParse(t, "", map[string]string{"RACKWARD_METRICS_PUBLIC": "true"}),
	} {
		if !r.Config.Metrics.Public {
			t.Errorf("%s: not set", name)
		}
		if w := strings.Join(r.Warnings, "\n"); !strings.Contains(w, "metrics.public: true: /metrics answers anyone") {
			t.Errorf("%s: no warning in %q", name, w)
		}
	}
}
