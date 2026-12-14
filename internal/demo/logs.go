package demo

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// Logs (decision 0021): each demo source also "reads its own log" — a
// scripted set of sign-ins, SSH sessions, sudo, tasks and client activity
// that repeats every Period, in step with the Script (the VM starts when
// build-01 runs, sw-desk-01 goes offline when it loses power). The first
// read goes back over earlier periods, so the logs page has a day of history.

type logLine struct {
	at   time.Duration // offset into the period
	e    model.LogEntry
	from string // only for this source
}

func ok(e model.LogEntry) model.LogEntry   { e.Outcome = model.OutcomeSuccess; return e }
func fail(e model.LogEntry) model.LogEntry { e.Outcome = model.OutcomeFailure; return e }

var logScript = []logLine{
	// demo-proxmox: SSH, sudo, the web shell, tasks.
	{30 * time.Second, ok(model.LogEntry{Category: model.LogTask, Action: "task", Severity: model.SevInfo, Host: "pve-01", App: "pve",
		Actor: "root@pam", Message: "Backed up guests 101, 102, 103"}), "demo-proxmox"},
	{time.Minute, ok(model.LogEntry{Category: model.LogAccess, Action: "ssh_login", Severity: model.SevNotice, Host: "pve-01",
		App: "sshd", Actor: "root", Remote: "10.10.20.11", Message: "Accepted publickey for root from 10.10.20.11 port 51234 ssh2"}), "demo-proxmox"},
	{2 * time.Minute, fail(model.LogEntry{Category: model.LogAccess, Action: "ssh_failed", Severity: model.SevWarning, Host: "pve-01",
		App: "sshd", Actor: "admin", Remote: "10.10.99.66", Message: "Failed password for invalid user admin from 10.10.99.66 port 40022 ssh2"}), "demo-proxmox"},
	{2*time.Minute + 4*time.Second, fail(model.LogEntry{Category: model.LogAccess, Action: "ssh_failed", Severity: model.SevWarning, Host: "pve-01",
		App: "sshd", Actor: "oracle", Remote: "10.10.99.66", Message: "Failed password for invalid user oracle from 10.10.99.66 port 40031 ssh2"}), "demo-proxmox"},
	{2*time.Minute + 9*time.Second, fail(model.LogEntry{Category: model.LogAccess, Action: "ssh_failed", Severity: model.SevWarning, Host: "pve-01",
		App: "sshd", Actor: "root", Remote: "10.10.99.66", Message: "Failed password for root from 10.10.99.66 port 40044 ssh2"}), "demo-proxmox"},
	// Two more tries make five in 10 minutes: a login_failures alert (decision 0081).
	{2*time.Minute + 15*time.Second, fail(model.LogEntry{Category: model.LogAccess, Action: "ssh_failed", Severity: model.SevWarning, Host: "pve-01",
		App: "sshd", Actor: "ubuntu", Remote: "10.10.99.66", Message: "Failed password for invalid user ubuntu from 10.10.99.66 port 40058 ssh2"}), "demo-proxmox"},
	{2*time.Minute + 22*time.Second, fail(model.LogEntry{Category: model.LogAccess, Action: "ssh_failed", Severity: model.SevWarning, Host: "pve-01",
		App: "sshd", Actor: "root", Remote: "10.10.99.66", Message: "Failed password for root from 10.10.99.66 port 40071 ssh2"}), "demo-proxmox"},
	{4 * time.Minute, ok(model.LogEntry{Category: model.LogAccess, Action: "sudo", Severity: model.SevNotice, Host: "pve-01", App: "sudo",
		Actor: "sam", Subject: "/usr/bin/apt full-upgrade", Message: "sam : TTY=pts/0 ; PWD=/home/sam ; USER=root ; COMMAND=/usr/bin/apt full-upgrade"}), "demo-proxmox"},
	{5*time.Minute + 50*time.Second, ok(model.LogEntry{Category: model.LogTask, Action: "task", Severity: model.SevInfo, Host: "pve-01", App: "pve",
		Actor: "sam@pve", GuestID: "202", Subject: "202", Message: "Started VM 202"}), "demo-proxmox"},
	{7*time.Minute + 30*time.Second, ok(model.LogEntry{Category: model.LogAccess, Action: "shell", Severity: model.SevNotice, Host: "pve-01",
		App: "pve", Actor: "root@pam", Message: "Opened a shell on pve-01 in the web UI"}), "demo-proxmox"},
	{8*time.Minute + 55*time.Second, ok(model.LogEntry{Category: model.LogTask, Action: "task", Severity: model.SevInfo, Host: "pve-01", App: "pve",
		Actor: "sam@pve", GuestID: "202", Subject: "202", Message: "Shut down VM 202"}), "demo-proxmox"},
	{9 * time.Minute, model.LogEntry{Category: model.LogAccess, Action: "ssh_logout", Severity: model.SevInfo, Host: "pve-01", App: "sshd",
		Actor: "root", Remote: "10.10.20.11", Message: "Disconnected from user root 10.10.20.11 port 51234"}, "demo-proxmox"},

	// demo-truenas: sign-ins to the web UI, a refused one, sudo.
	{90 * time.Second, ok(model.LogEntry{Category: model.LogLogin, Action: "login", Severity: model.SevInfo, Host: "nas-01", App: "middleware",
		Actor: "nas_admin", Remote: "10.10.20.11", Message: "Signed in to TrueNAS with a password"}), "demo-truenas"},
	{8 * time.Minute, fail(model.LogEntry{Category: model.LogLogin, Action: "login_failed", Severity: model.SevWarning, Host: "nas-01",
		App: "middleware", Actor: "root", Remote: "10.10.99.66", Message: "Sign-in to TrueNAS failed: Bad username or password"}), "demo-truenas"},
	{10*time.Minute + 30*time.Second, ok(model.LogEntry{Category: model.LogAccess, Action: "sudo", Severity: model.SevNotice, Host: "nas-01",
		App: "sudo", Actor: "nas_admin", Subject: "zpool status tank", Message: "Ran with sudo: zpool status tank"}), "demo-truenas"},
	{12*time.Minute + 10*time.Second, ok(model.LogEntry{Category: model.LogConfig, Action: "config_changed", Severity: model.SevInfo, Host: "nas-01",
		App: "middleware", Actor: "nas_admin", Remote: "10.10.20.11", Subject: "disk.online", Message: "Online disk sdc"}), "demo-truenas"},
	{14 * time.Minute, ok(model.LogEntry{Category: model.LogLogin, Action: "logout", Severity: model.SevInfo, Host: "nas-01", App: "middleware",
		Actor: "nas_admin", Remote: "10.10.20.11", Message: "Signed out of TrueNAS"}), "demo-truenas"},

	// demo-unifi: admin access and changes, clients, firewall, a device offline.
	{45 * time.Second, ok(model.LogEntry{Category: model.LogLogin, Action: "login", Severity: model.SevInfo, Host: "gw-01", App: "unifi",
		Actor: "Sam Admin", Remote: "10.10.20.11", Message: "Sam Admin accessed UniFi Network using the web. Source IP: 10.10.20.11"}), "demo-unifi"},
	{3 * time.Minute, model.LogEntry{Category: model.LogClient, Action: "client_connected_wired", Severity: model.SevInfo, Host: "desktop-01",
		App: "unifi", Subject: "home", Message: "desktop-01 reconnected on sw-desk-01 Port 3. Link Speed: GbE."}, "demo-unifi"},
	{5*time.Minute + 30*time.Second, model.LogEntry{Category: model.LogConfig, Action: "config_changed", Severity: model.SevInfo, Host: "gw-01",
		App: "unifi", Actor: "Sam Admin", Remote: "10.10.20.11", Subject: "Guest WLAN", Message: "Sam Admin made 1 change to Guest WLAN settings. Source IP: 10.10.20.11"}, "demo-unifi"},
	{6*time.Minute + 20*time.Second, model.LogEntry{Category: model.LogSecurity, Action: "blocked_by_firewall", Severity: model.SevNotice, Host: "gw-01",
		App: "unifi", Remote: "10.10.20.51", Subject: "10.10.0.0", Message: "tv-lounge was blocked from accessing 10.10.0.0 by the IoT Firewall Policy."}, "demo-unifi"},
	{11 * time.Minute, model.LogEntry{Category: model.LogClient, Action: "client_disconnected_wireless", Severity: model.SevInfo, Host: "console-01",
		App: "unifi", Subject: "home", Message: "console-01 disconnected from home. Time Connected: 42m."}, "demo-unifi"},
	{11*time.Minute + 40*time.Second, model.LogEntry{Category: model.LogClient, Action: "client_connected_wireless", Severity: model.SevInfo, Host: "console-01",
		App: "unifi", Subject: "home", Message: "console-01 connected to home on ap-hall-01."}, "demo-unifi"},
	{13*time.Minute + 40*time.Second, model.LogEntry{Category: model.LogDevice, Action: "device_unreachable", Severity: model.SevWarning, Host: "sw-desk-01",
		App: "unifi", Message: "sw-desk-01 went offline."}, "demo-unifi"},

	// demo-mikrotik: a Winbox session.
	{3*time.Minute + 30*time.Second, ok(model.LogEntry{Category: model.LogLogin, Action: "login", Severity: model.SevInfo, Host: "sw-agg-01",
		App: "routeros", Actor: "admin", Remote: "10.10.20.11", Message: "user admin logged in from 10.10.20.11 via winbox"}), "demo-mikrotik"},
	{4*time.Minute + 45*time.Second, ok(model.LogEntry{Category: model.LogLogin, Action: "logout", Severity: model.SevInfo, Host: "sw-agg-01",
		App: "routeros", Actor: "admin", Remote: "10.10.20.11", Message: "user admin logged out from 10.10.20.11 via winbox"}), "demo-mikrotik"},
}

const fileLogWindow = "logs/window.txt"

// FetchLogs implements collector.LogReader: it only notes the window.
func (c *source) FetchLogs(ctx context.Context, since time.Time) (collector.Raw, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	now := c.lab.now()
	if since.IsZero() || now.Sub(since) > 24*time.Hour {
		since = now.Add(-24 * time.Hour)
	}
	return collector.Raw{fileLogWindow: fmt.Appendf(nil, "%d %d\n", since.UnixMilli(), now.UnixMilli())}, nil
}

// ParseLogs implements collector.LogReader: the script's lines in the window.
func (c *source) ParseLogs(raw collector.Raw) ([]model.LogEntry, error) {
	f := strings.Fields(string(raw[fileLogWindow]))
	if len(f) != 2 {
		return nil, fmt.Errorf("demo %s: bad window", fileLogWindow)
	}
	from, err1 := strconv.ParseInt(f[0], 10, 64)
	to, err2 := strconv.ParseInt(f[1], 10, 64)
	if err1 != nil || err2 != nil {
		return nil, fmt.Errorf("demo %s: bad window", fileLogWindow)
	}
	since, now := time.UnixMilli(from), time.UnixMilli(to)
	var out []model.LogEntry
	first := int64(since.Sub(c.lab.start) / Period)
	if since.Before(c.lab.start) {
		first--
	}
	for k := first; ; k++ {
		start := c.lab.start.Add(time.Duration(k) * Period)
		if start.After(now) {
			break
		}
		for i, l := range logScript {
			at := start.Add(l.at)
			if l.from != c.name || at.Before(since) || at.After(now) {
				continue
			}
			e := l.e
			e.TS = at.UTC()
			e.Key = fmt.Sprintf("%d:%d", k, i)
			out = append(out, e)
		}
	}
	return out, nil
}
