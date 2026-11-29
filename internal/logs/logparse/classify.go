package logparse

import (
	"regexp"
	"strings"

	"github.com/Bestbow35/rackward/internal/model"
)

// Class is what Classify makes of one log line. Empty fields are unknown.
type Class struct {
	Category model.LogCategory
	Action   string
	Severity model.Severity // "" = keep the line's own severity
	Outcome  string
	Actor    string
	Remote   string
	Subject  string
	Attrs    map[string]any
}

type rule struct {
	app  string // program name it applies to ("" = any); a prefix match
	re   *regexp.Regexp
	make func(m []string) Class
}

func re(s string) *regexp.Regexp { return regexp.MustCompile(s) }

// rules are tried in order; the first match wins. They cover what people
// look for in a homelab: who logged in where (SSH, consoles, web UIs), who
// became root, ports going up and down, services failing, disks complaining.
var rules = []rule{
	// --- sshd ---
	{"sshd", re(`^Accepted (\S+) for (\S+) from (\S+) port (\d+)`), func(m []string) Class {
		return Class{Category: model.LogAccess, Action: "ssh_login", Severity: model.SevNotice, Outcome: model.OutcomeSuccess,
			Actor: m[2], Remote: m[3], Attrs: map[string]any{"method": m[1], "port": m[4]}}
	}},
	{"sshd", re(`^Failed (\S+) for (invalid user )?(\S+) from (\S+) port (\d+)`), func(m []string) Class {
		return Class{Category: model.LogAccess, Action: "ssh_failed", Severity: model.SevWarning, Outcome: model.OutcomeFailure,
			Actor: m[3], Remote: m[4], Attrs: map[string]any{"method": m[1], "invalid_user": m[2] != ""}}
	}},
	{"sshd", re(`^Invalid user (\S*) from (\S+)`), func(m []string) Class {
		return Class{Category: model.LogAccess, Action: "ssh_invalid_user", Severity: model.SevWarning, Outcome: model.OutcomeFailure,
			Actor: m[1], Remote: m[2]}
	}},
	{"sshd", re(`maximum authentication attempts exceeded for (invalid user )?(\S+) from (\S+)`), func(m []string) Class {
		return Class{Category: model.LogAccess, Action: "ssh_failed", Severity: model.SevWarning, Outcome: model.OutcomeFailure,
			Actor: m[2], Remote: m[3]}
	}},
	{"sshd", re(`^(?:Disconnected from|Received disconnect from) user (\S+) (\S+)`), func(m []string) Class {
		return Class{Category: model.LogAccess, Action: "ssh_logout", Severity: model.SevInfo, Actor: m[1], Remote: m[2]}
	}},
	{"sshd", re(`pam_unix\(sshd:session\): session closed for user (\S+)`), func(m []string) Class {
		// "Disconnected from user …" already says it, with the address.
		return Class{Category: model.LogAccess, Action: "session_close", Severity: model.SevDebug, Actor: m[1]}
	}},
	{"sshd", re(`pam_unix\(sshd:session\): session opened for user (\S+?)(?:\(|\s|$)`), func(m []string) Class {
		return Class{Category: model.LogAccess, Action: "session_open", Severity: model.SevDebug, Actor: m[1]}
	}},
	{"sshd", re(`pam_unix\(sshd:auth\): authentication failure;.*?rhost=(\S*)(?:\s+user=(\S+))?`), func(m []string) Class {
		return Class{Category: model.LogAccess, Action: "ssh_failed", Severity: model.SevWarning, Outcome: model.OutcomeFailure,
			Actor: m[2], Remote: m[1]}
	}},
	{"sshd", re(`^Connection (?:closed|reset) by (?:authenticating|invalid) user (\S+) (\S+) port`), func(m []string) Class {
		// Gave up while signing in: a refused key, a cancelled password prompt, a scanner.
		return Class{Category: model.LogAccess, Action: "ssh_aborted", Severity: model.SevNotice, Actor: m[1], Remote: m[2]}
	}},
	{"sshd", re(`^(?:Connection (?:closed|reset) by|Disconnected from|Received disconnect from|error: kex_exchange_identification|banner exchange)`), func([]string) Class {
		return Class{Category: model.LogAccess, Action: "ssh_connection", Severity: model.SevDebug}
	}},

	// --- dropbear (OpenWrt and other small systems' SSH server) ---
	{"dropbear", re(`^(Password|Pubkey) auth succeeded for '([^']*)'.* from (\S+?):(\d+)$`), func(m []string) Class {
		return Class{Category: model.LogAccess, Action: "ssh_login", Severity: model.SevNotice, Outcome: model.OutcomeSuccess,
			Actor: m[2], Remote: strings.Trim(m[3], "[]"), Attrs: map[string]any{"method": strings.ToLower(m[1]), "port": m[4]}}
	}},
	{"dropbear", re(`^Bad (?:password|PAM password) attempt for '([^']*)' from (\S+?):(\d+)$`), func(m []string) Class {
		return Class{Category: model.LogAccess, Action: "ssh_failed", Severity: model.SevWarning, Outcome: model.OutcomeFailure,
			Actor: m[1], Remote: strings.Trim(m[2], "[]")}
	}},
	{"dropbear", re(`^Login attempt for nonexistent user(?: '([^']*)')? from (\S+?):(\d+)$`), func(m []string) Class {
		return Class{Category: model.LogAccess, Action: "ssh_invalid_user", Severity: model.SevWarning, Outcome: model.OutcomeFailure,
			Actor: m[1], Remote: strings.Trim(m[2], "[]")}
	}},
	{"dropbear", re(`^Exit \(([^)]*)\) from <(\S+?):(\d+)>`), func(m []string) Class {
		return Class{Category: model.LogAccess, Action: "ssh_logout", Severity: model.SevInfo, Actor: m[1], Remote: strings.Trim(m[2], "[]")}
	}},
	{"dropbear", re(`^(?:Child connection from|Exit before auth|Early exit)`), func([]string) Class {
		return Class{Category: model.LogAccess, Action: "ssh_connection", Severity: model.SevDebug}
	}},
	// --- OpenWrt: LuCI web logins (logged by rpcd / uhttpd as "luci: …"), netifd links ---
	{"", re(`(?:^|luci: )accepted login on \S+ for (\S+) from (\S+)`), func(m []string) Class {
		return Class{Category: model.LogLogin, Action: "login", Severity: model.SevInfo, Outcome: model.OutcomeSuccess, Actor: m[1], Remote: m[2]}
	}},
	{"", re(`(?:^|luci: )failed login on \S+ for (\S+) from (\S+)`), func(m []string) Class {
		return Class{Category: model.LogLogin, Action: "login_failed", Severity: model.SevWarning, Outcome: model.OutcomeFailure, Actor: m[1], Remote: m[2]}
	}},
	{"netifd", re(`^Network device '([^']+)' link is (up|down)`), func(m []string) Class { return portClass(m[1], m[2], "") }},
	{"netifd", re(`^Interface '([^']+)' is now (up|down)`), func(m []string) Class {
		c := Class{Category: model.LogNetwork, Action: "interface_" + m[2], Severity: model.SevInfo, Subject: m[1]}
		if m[2] == "down" {
			c.Severity = model.SevNotice
		}
		return c
	}},

	// --- sudo / su / console login ---
	{"sudo", re(`^\s*(\S+) : (?:.*?; )?TTY=(\S+) ; PWD=(\S+) ; USER=(\S+) ; COMMAND=(.*)$`), func(m []string) Class {
		c := Class{Category: model.LogAccess, Action: "sudo", Severity: model.SevNotice, Outcome: model.OutcomeSuccess,
			Actor: m[1], Subject: m[5], Attrs: map[string]any{"as": m[4], "tty": m[2], "pwd": m[3]}}
		if strings.Contains(m[0], "incorrect password") || strings.Contains(m[0], "NOT in sudoers") || strings.Contains(m[0], "not allowed") {
			c.Action, c.Severity, c.Outcome = "sudo_failed", model.SevWarning, model.OutcomeFailure
		}
		return c
	}},
	{"sudo", re(`pam_unix\(sudo:auth\): authentication failure;.*?ruser=(\S*)`), func(m []string) Class {
		return Class{Category: model.LogAccess, Action: "sudo_failed", Severity: model.SevWarning, Outcome: model.OutcomeFailure, Actor: m[1]}
	}},
	{"sudo", re(`pam_unix\(sudo(?:-i)?:session\)`), func([]string) Class {
		return Class{Category: model.LogAccess, Action: "session", Severity: model.SevDebug}
	}},
	{"su", re(`^(?:FAILED su for (\S+) by (\S+)|pam_unix\(su(?:-l)?:auth\): authentication failure;.*?ruser=(\S*))`), func(m []string) Class {
		return Class{Category: model.LogAccess, Action: "su_failed", Severity: model.SevWarning, Outcome: model.OutcomeFailure,
			Actor: first(m[2], m[3]), Attrs: map[string]any{"as": m[1]}}
	}},
	{"su", re(`^(?:\(to (\S+)\) (\S+) on|Successful su for (\S+) by (\S+))`), func(m []string) Class {
		return Class{Category: model.LogAccess, Action: "su", Severity: model.SevNotice, Outcome: model.OutcomeSuccess,
			Actor: first(m[2], m[4]), Attrs: map[string]any{"as": first(m[1], m[3])}}
	}},
	{"su", re(`pam_unix\(su(?:-l)?:session\)`), func([]string) Class {
		return Class{Category: model.LogAccess, Action: "session", Severity: model.SevDebug}
	}},
	{"login", re(`^(?:ROOT LOGIN|LOGIN) ON (\S+)(?: BY (\S+))?`), func(m []string) Class {
		return Class{Category: model.LogAccess, Action: "console_login", Severity: model.SevNotice, Outcome: model.OutcomeSuccess,
			Actor: first(m[2], "root"), Subject: m[1]}
	}},
	{"login", re(`^FAILED LOGIN (?:\(\d+\) )?ON (\S+) FROM (\S+) FOR (\S+)`), func(m []string) Class {
		return Class{Category: model.LogAccess, Action: "console_login_failed", Severity: model.SevWarning, Outcome: model.OutcomeFailure,
			Actor: m[3], Remote: m[2], Subject: m[1]}
	}},
	{"systemd-logind", re(`^(?:New session|Removed session|Session \S+ logged out)`), func([]string) Class {
		return Class{Category: model.LogAccess, Action: "session", Severity: model.SevDebug}
	}},

	// --- Proxmox web UI / API ---
	{"pve", re(`authentication (?:failure|verification failure); rhost=(\S+) user=(\S+)`), func(m []string) Class {
		return Class{Category: model.LogLogin, Action: "login_failed", Severity: model.SevWarning, Outcome: model.OutcomeFailure,
			Remote: strings.Trim(m[1], "[]"), Actor: m[2]}
	}},
	{"pve", re(`successful auth for user '([^']+)'`), func(m []string) Class {
		// PVE logs this for every ticket renewal (every 15 min per open browser tab),
		// so it can't tell a sign-in from a tab left open: debug. Failures are kept.
		return Class{Category: model.LogLogin, Action: "login", Severity: model.SevDebug, Outcome: model.OutcomeSuccess, Actor: m[1]}
	}},
	{"pve", re(`(?:starting|end) task UPID:`), func([]string) Class {
		return Class{Category: model.LogTask, Action: "task", Severity: model.SevDebug}
	}},

	// --- cron (very chatty, kept only with keep_debug) ---
	{"cron", re(`.`), func([]string) Class {
		return Class{Category: model.LogSystem, Action: "cron", Severity: model.SevDebug}
	}},
	{"CRON", re(`.`), func([]string) Class {
		return Class{Category: model.LogSystem, Action: "cron", Severity: model.SevDebug}
	}},

	// --- kernel: NIC and bond link state ---
	{"", re(`(?:^|\s)(\S+?):? (?:NIC )?Link is (Up|Down)[\s,-]*(\d+(?:\.\d+)? ?[GM]b(?:ps|/s))?`), func(m []string) Class {
		return portClass(m[1], m[2], m[3])
	}},
	{"", re(`\(slave (\S+)\): (?:link status definitely|link status) (up|down)`), func(m []string) Class {
		return portClass(m[1], m[2], "")
	}},
	{"", re(`\(slave (\S+)\): (?:Enslaving|Releasing)`), func(m []string) Class {
		return Class{Category: model.LogPort, Action: "bond_member", Severity: model.SevNotice, Subject: m[1]}
	}},
	{"kernel", re(`: port \d+\((\S+)\) entered (\S+) state`), func(m []string) Class {
		return Class{Category: model.LogPort, Action: "bridge_port", Severity: model.SevDebug, Subject: m[1], Attrs: map[string]any{"state": m[2]}}
	}},

	// --- RouterOS / SwitchOS-style and other network gear ---
	{"", re(`(?i)\buser (\S+) logged in from (\S+?)(?: via (\S+))?$`), func(m []string) Class {
		return loginClass(m[3], m[1], m[2], true)
	}},
	{"", re(`(?i)\blogin failure for user (\S+) from (\S+?)(?: via (\S+))?$`), func(m []string) Class {
		return loginClass(m[3], m[1], m[2], false)
	}},
	{"", re(`(?i)\buser (\S+) logged out from (\S+?)(?: via (\S+))?$`), func(m []string) Class {
		c := loginClass(m[3], m[1], m[2], true)
		c.Action, c.Severity = "logout", model.SevInfo
		return c
	}},
	{"", re(`(?i)^(\S+) link (up|down)(?: \(speed (\S+?),)?`), func(m []string) Class { return portClass(m[1], m[2], m[3]) }},
	{"", re(`(?i)\b(?:changed|added|removed) by (\S+?)(?: \(.*\))?$`), func(m []string) Class {
		return Class{Category: model.LogConfig, Action: "config_changed", Severity: model.SevNotice, Actor: strings.TrimRight(m[1], ",")}
	}},

	// --- firewall ---
	{"", re(`\bIN=\S* OUT=\S* .*?SRC=(\S+) DST=(\S+).*?(?:DPT=(\d+))?`), func(m []string) Class {
		return Class{Category: model.LogSecurity, Action: "firewall", Severity: model.SevInfo, Remote: m[1], Subject: m[2],
			Attrs: map[string]any{"dst_port": m[3]}}
	}},

	// --- health and system trouble ---
	{"smartd", re(`(?i)(FAILED|Prefailure|Currently unreadable|Offline uncorrectable|failed self-test)`), func([]string) Class {
		return Class{Category: model.LogHealth, Action: "smart", Severity: model.SevWarning}
	}},
	{"zed", re(`.`), func([]string) Class { return Class{Category: model.LogHealth, Action: "zfs"} }},
	{"", re(`(?i)Out of memory: Killed process (\d+) \(([^)]+)\)`), func(m []string) Class {
		return Class{Category: model.LogSystem, Action: "oom_kill", Severity: model.SevError, Subject: m[2]}
	}},
	{"", re(`(?i)\bsegfault at\b`), func([]string) Class {
		return Class{Category: model.LogSystem, Action: "crash", Severity: model.SevWarning}
	}},
	{"systemd", re(`^(\S+)\.(service|timer|mount|socket): (?:Failed with result|Main process exited, code=(?:killed|dumped))`), func(m []string) Class {
		return Class{Category: model.LogService, Action: "unit_failed", Severity: model.SevWarning, Outcome: model.OutcomeFailure, Subject: m[1] + "." + m[2]}
	}},
	// A failing unit also logs these two; "Failed with result" above is the one entry kept.
	{"systemd", re(`^(?:Failed to start (\S+)|(\S+): Main process exited, code=exited)`), func(m []string) Class {
		return Class{Category: model.LogService, Action: "unit_failed_detail", Severity: model.SevDebug, Subject: first(m[1], m[2])}
	}},
	// Units starting and stopping on their timers, every few minutes on every guest.
	{"systemd", re(`^(?:Starting|Started|Finished|Stopping|Stopped|Reloading|Reloaded) |^\S+: (?:Deactivated successfully|Consumed .* CPU time|Succeeded)`), func([]string) Class {
		return Class{Category: model.LogSystem, Action: "unit_routine", Severity: model.SevDebug}
	}},
	{"qemu-ga", re(`^info: guest-`), func([]string) Class {
		return Class{Category: model.LogSystem, Action: "guest_agent", Severity: model.SevDebug}
	}},

	// --- anything else that says it is a sign-in ---
	{"", re(`(?i)authentication failure;.*?rhost=(\S*)(?:.*?\buser=(\S+))?`), func(m []string) Class {
		return Class{Category: model.LogLogin, Action: "login_failed", Severity: model.SevWarning, Outcome: model.OutcomeFailure,
			Remote: m[1], Actor: m[2]}
	}},
	{"", re(`(?i)\b(?:login failed|failed login|invalid password|wrong password|incorrect password|bad password)\b`), func([]string) Class {
		return Class{Category: model.LogLogin, Action: "login_failed", Severity: model.SevWarning, Outcome: model.OutcomeFailure}
	}},
	{"", re(`(?i)\b(?:logged in|login successful|successful login|signed in)\b`), func([]string) Class {
		return Class{Category: model.LogLogin, Action: "login", Severity: model.SevInfo, Outcome: model.OutcomeSuccess}
	}},
}

func first(xs ...string) string {
	for _, x := range xs {
		if x != "" {
			return x
		}
	}
	return ""
}

func portClass(port, state, speed string) Class {
	c := Class{Category: model.LogPort, Subject: port, Severity: model.SevInfo, Action: "port_up"}
	if strings.EqualFold(state, "down") {
		c.Action, c.Severity = "port_down", model.SevNotice
	}
	if speed != "" {
		c.Attrs = map[string]any{"speed": speed}
	}
	return c
}

func loginClass(via, user, from string, ok bool) Class {
	c := Class{Category: model.LogLogin, Action: "login", Severity: model.SevInfo, Outcome: model.OutcomeSuccess, Actor: user, Remote: from}
	shell := ""
	if v := strings.ToLower(via); v == "ssh" || v == "telnet" || v == "console" || v == "serial" {
		c.Category, c.Action, c.Severity, shell = model.LogAccess, v+"_login", model.SevNotice, v
	}
	if via != "" {
		c.Attrs = map[string]any{"via": via}
	}
	if !ok {
		c.Action, c.Severity, c.Outcome = "login_failed", model.SevWarning, model.OutcomeFailure
		if shell != "" {
			c.Action = shell + "_failed"
		}
	}
	return c
}

// appMatches: rule app "pve" matches pvedaemon, pveproxy, …; "sshd" matches
// sshd and sshd-session (OpenSSH 9.8+).
func appMatches(rule, app string) bool {
	return rule == "" || strings.HasPrefix(app, rule)
}

// Classify sorts one log line from a host. app is the program (syslog tag);
// msg is the text after it. Lines no rule knows are system entries.
func Classify(app, msg string) Class {
	for _, r := range rules {
		if !appMatches(r.app, app) {
			continue
		}
		if m := r.re.FindStringSubmatch(msg); m != nil {
			return r.make(m)
		}
	}
	if app == "kernel" {
		return Class{Category: model.LogSystem, Action: "kernel"}
	}
	return Class{Category: model.LogSystem}
}

// Apply fills e from c: the class's fields win where they're set, and its
// severity replaces the line's own only when set.
func (c Class) Apply(e *model.LogEntry) {
	e.Category = c.Category
	if c.Action != "" {
		e.Action = c.Action
	}
	if c.Severity != "" {
		e.Severity = c.Severity
	}
	if c.Outcome != "" {
		e.Outcome = c.Outcome
	}
	if c.Actor != "" {
		e.Actor = c.Actor
	}
	if c.Remote != "" {
		e.Remote = c.Remote
	}
	if c.Subject != "" {
		e.Subject = c.Subject
	}
	for k, v := range c.Attrs {
		if s, ok := v.(string); ok && s == "" {
			continue
		}
		if e.Attrs == nil {
			e.Attrs = map[string]any{}
		}
		e.Attrs[k] = v
	}
}
