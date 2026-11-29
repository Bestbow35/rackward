package config

import (
	"strings"
	"testing"
)

func parseActions(t *testing.T, doc string) (*Result, error) {
	t.Helper()
	return Parse([]byte(doc), func(k string) (string, bool) {
		return map[string]string{"RACKWARD_ACTION_X": "s3cret"}[k], k == "RACKWARD_ACTION_X"
	})
}

// A fresh config has no actions, and a disabled section is accepted as it is
// and warns about nothing (decision 0023).
func TestActionsOffByDefault(t *testing.T) {
	for _, doc := range []string{"", "actions:\n  wol: {enabled: true}\n  upgrade: true\n"} {
		res, err := parseActions(t, doc)
		if err != nil {
			t.Fatal(err)
		}
		a := res.Config.Actions
		if a.Enabled || a.Timeout.Seconds() != 60 {
			t.Errorf("%q: %+v", doc, a)
		}
		for _, w := range res.Warnings {
			if strings.HasPrefix(w, "actions") {
				t.Errorf("%q: warning %q", doc, w)
			}
		}
	}
}

const allActions = `
server: {auth: password}
collectors:
  proxmox: [{name: pve, enabled: true, url: "https://10.0.0.2:8006", token_id: "ro@pve!read", token_secret: a}]
  docker: [{name: dock, enabled: true, url: "tcp://10.0.0.3:2375"}]
  unifi: [{name: unifi, enabled: true, url: "https://10.0.0.1", username: viewer, password: a}]
  portainer: [{name: portainer, enabled: true, url: "https://10.0.0.4:9443", api_key: readkey}]
actions:
  enabled: true
  wol: {enabled: true, broadcast: [10.0.20.255]}
  proxmox:
    pve: {allow: [guest_power], url: "https://10.0.0.2:8006", token_id: "act@pve!power", token_secret: "${RACKWARD_ACTION_X}"}
  docker:
    dock: {allow: [container_restart], url: "tcp://10.0.0.3:2376"}
  portainer:
    portainer: {allow: [container_restart], url: "https://10.0.0.4:9443", api_key: writekey}
  unifi:
    unifi: {allow: [ap_reboot, port_cycle], url: "https://10.0.0.1", username: actor, password: b}
  qbittorrent:
    qbit: {allow: [download_pause], url: "http://10.0.0.5:8080", username: u, password: p}
  ssh:
    web:
      allow: [service_restart]
      address: 10.0.0.6
      user: rackward
      key_file: /etc/rackward/ssh/actions
      host_key: "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
      units: [nginx.service, "wg-quick@wg0"]
  upgrade: true
`

// Every enabled kind is named in a warning (check-config and every start).
func TestActionsWarnPerKind(t *testing.T) {
	res, err := parseActions(t, allActions)
	if err != nil {
		t.Fatal(err)
	}
	all := strings.Join(res.Warnings, "\n")
	for _, kind := range []string{ActionKindWoL, ActionKindGuestPower, ActionKindContainerRestart, ActionKindServiceRestart,
		ActionKindAPReboot, ActionKindPortCycle, ActionKindDownloadPause, ActionKindUpgrade} {
		if !strings.Contains(all, kind+" is enabled") {
			t.Errorf("no warning for %s in:\n%s", kind, all)
		}
	}
	a := res.Config.Actions
	if a.Proxmox["pve"].TokenSecret != "s3cret" || a.UniFi["unifi"].Flavor != "unifi-os" || a.UniFi["unifi"].Site != "default" {
		t.Errorf("expanded and defaulted: %+v", a)
	}
	if !a.SSH["web"].SudoOn() || (ActionSSH{User: "root"}).SudoOn() {
		t.Error("sudo: default on, off for root")
	}
}

func TestActionsRefused(t *testing.T) {
	for _, c := range []struct{ name, from, to, want string }{
		{"no login", "auth: password", "auth: none", "actions need a login"},
		{"proxmox read token", `"act@pve!power"`, `"ro@pve!read"`, "need a token of their own"},
		{"docker read address", `"tcp://10.0.0.3:2376"`, `"http://10.0.0.3:2375"`, "socket proxy of their own"},
		{"portainer read token", "api_key: writekey", "api_key: readkey", "need a token of their own"},
		{"unifi read account", "username: actor", "username: Viewer", "need an account of their own"},
		{"kind for another entry", "allow: [guest_power]", "allow: [port_cycle]", "not something this entry can do"},
		{"no address", `url: "http://10.0.0.5:8080", `, "", "never reuse a source's address"},
		{"no host key", "host_key:", "host_key: \"\" #", "ssh-keyscan"},
		{"unit with a shell character", "nginx.service", `"nginx;reboot"`, "not a unit name"},
		{"unit as an option", "nginx.service", `"--now"`, "not a unit name"},
		{"user with a space", "user: rackward", `user: "a b"`, "must be a user name"},
		{"broadcast", "10.0.20.255", "nowhere", "IPv4 broadcast address"},
		{"timeout", "enabled: true\n  wol", "enabled: true\n  timeout: 1s\n  wol", "between 5s and 10m"},
		{"unknown key", "upgrade: true", "upgrade: true\n  reboot_everything: true", "reboot_everything"},
	} {
		doc := strings.Replace(allActions, c.from, c.to, 1)
		if doc == allActions {
			t.Fatalf("%s: nothing replaced", c.name)
		}
		_, err := parseActions(t, doc)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: want %q, got %v", c.name, c.want, err)
		}
	}
}
