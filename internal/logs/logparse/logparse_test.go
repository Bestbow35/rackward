package logparse

import (
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
)

func TestClassify(t *testing.T) {
	for _, c := range []struct {
		app, msg string
		want     Class
	}{
		{"sshd", "Accepted publickey for root from 10.0.0.50 port 51234 ssh2: ED25519 SHA256:x",
			Class{Category: model.LogAccess, Action: "ssh_login", Outcome: model.OutcomeSuccess, Actor: "root", Remote: "10.0.0.50"}},
		{"sshd-session", "Accepted password for alice from 2001:db8::5 port 22 ssh2",
			Class{Category: model.LogAccess, Action: "ssh_login", Outcome: model.OutcomeSuccess, Actor: "alice", Remote: "2001:db8::5"}},
		{"sshd", "Failed password for invalid user oracle from 10.0.0.66 port 4022 ssh2",
			Class{Category: model.LogAccess, Action: "ssh_failed", Outcome: model.OutcomeFailure, Actor: "oracle", Remote: "10.0.0.66"}},
		{"sshd", "Invalid user test from 10.0.0.66 port 4022",
			Class{Category: model.LogAccess, Action: "ssh_invalid_user", Outcome: model.OutcomeFailure, Actor: "test", Remote: "10.0.0.66"}},
		{"sshd", "Disconnected from user root 10.0.0.50 port 51234",
			Class{Category: model.LogAccess, Action: "ssh_logout", Actor: "root", Remote: "10.0.0.50"}},
		{"sshd", "Connection closed by authenticating user root 10.0.0.66 port 4022 [preauth]",
			Class{Category: model.LogAccess, Action: "ssh_aborted", Actor: "root", Remote: "10.0.0.66"}},
		{"sshd-session", "Received disconnect from 10.0.0.50 port 50788:11: disconnected by user",
			Class{Category: model.LogAccess, Action: "ssh_connection"}},
		{"sudo", "   alice : TTY=pts/0 ; PWD=/home/alice ; USER=root ; COMMAND=/usr/bin/systemctl restart nginx",
			Class{Category: model.LogAccess, Action: "sudo", Outcome: model.OutcomeSuccess, Actor: "alice", Subject: "/usr/bin/systemctl restart nginx"}},
		{"sudo", "     bob : 3 incorrect password attempts ; TTY=pts/1 ; PWD=/home/bob ; USER=root ; COMMAND=/bin/bash",
			Class{Category: model.LogAccess, Action: "sudo_failed", Outcome: model.OutcomeFailure, Actor: "bob", Subject: "/bin/bash"}},
		{"su", "(to root) alice on pts/0", Class{Category: model.LogAccess, Action: "su", Outcome: model.OutcomeSuccess, Actor: "alice"}},
		{"su", "FAILED su for root by bob", Class{Category: model.LogAccess, Action: "su_failed", Outcome: model.OutcomeFailure, Actor: "bob"}},
		{"login", "ROOT LOGIN ON tty1", Class{Category: model.LogAccess, Action: "console_login", Outcome: model.OutcomeSuccess, Actor: "root", Subject: "tty1"}},
		{"pvedaemon", "authentication failure; rhost=::ffff:10.0.0.66 user=root@pam msg=Authentication failure",
			Class{Category: model.LogLogin, Action: "login_failed", Outcome: model.OutcomeFailure, Actor: "root@pam", Remote: "::ffff:10.0.0.66"}},
		{"pvedaemon", "<root@pam> successful auth for user 'alice@pve'",
			Class{Category: model.LogLogin, Action: "login", Outcome: model.OutcomeSuccess, Actor: "alice@pve"}},
		{"kernel", "igb 0000:03:00.0 eno1: igb: eno1 NIC Link is Down", Class{Category: model.LogPort, Action: "port_down", Subject: "eno1"}},
		{"kernel", "bnx2x 0000:04:00.0 eno5: NIC Link is Up, 10000 Mbps full duplex, Flow control: none",
			Class{Category: model.LogPort, Action: "port_up", Subject: "eno5"}},
		{"kernel", "e1000e: eth0 NIC Link is Up 1000 Mbps Full Duplex, Flow Control: None",
			Class{Category: model.LogPort, Action: "port_up", Subject: "eth0"}},
		{"kernel", "bond0: (slave eno6): link status definitely down, disabling slave",
			Class{Category: model.LogPort, Action: "port_down", Subject: "eno6"}},
		{"", "user admin logged in from 10.0.0.50 via winbox",
			Class{Category: model.LogLogin, Action: "login", Outcome: model.OutcomeSuccess, Actor: "admin", Remote: "10.0.0.50"}},
		{"", "login failure for user admin from 10.0.0.66 via ssh",
			Class{Category: model.LogAccess, Action: "ssh_failed", Outcome: model.OutcomeFailure, Actor: "admin", Remote: "10.0.0.66"}},
		{"", "ether3 link down", Class{Category: model.LogPort, Action: "port_down", Subject: "ether3"}},
		{"kernel", "[UFW BLOCK] IN=eth0 OUT= MAC=x SRC=10.0.0.66 DST=10.0.0.5 LEN=60 PROTO=TCP SPT=4022 DPT=22",
			Class{Category: model.LogSecurity, Action: "firewall", Remote: "10.0.0.66", Subject: "10.0.0.5"}},
		{"kernel", "Out of memory: Killed process 1234 (java) total-vm:1kB", Class{Category: model.LogSystem, Action: "oom_kill", Subject: "java"}},
		{"systemd", "nginx.service: Failed with result 'exit-code'.",
			Class{Category: model.LogService, Action: "unit_failed", Outcome: model.OutcomeFailure, Subject: "nginx.service"}},
		{"smartd", "Device: /dev/sda [SAT], 8 Currently unreadable (pending) sectors", Class{Category: model.LogHealth, Action: "smart"}},
		{"nginx", "something ordinary happened", Class{Category: model.LogSystem}},
		// OpenWrt
		{"dropbear", "Password auth succeeded for 'root' from 10.0.0.50:51234",
			Class{Category: model.LogAccess, Action: "ssh_login", Outcome: model.OutcomeSuccess, Actor: "root", Remote: "10.0.0.50"}},
		{"dropbear", "Pubkey auth succeeded for 'root' with ssh-ed25519 key SHA256:abc from 10.0.0.50:51234",
			Class{Category: model.LogAccess, Action: "ssh_login", Outcome: model.OutcomeSuccess, Actor: "root", Remote: "10.0.0.50"}},
		{"dropbear", "Bad password attempt for 'root' from 10.0.0.66:40022",
			Class{Category: model.LogAccess, Action: "ssh_failed", Outcome: model.OutcomeFailure, Actor: "root", Remote: "10.0.0.66"}},
		{"dropbear", "Login attempt for nonexistent user 'admin' from 10.0.0.66:40023",
			Class{Category: model.LogAccess, Action: "ssh_invalid_user", Outcome: model.OutcomeFailure, Actor: "admin", Remote: "10.0.0.66"}},
		{"dropbear", "Exit (root) from <10.0.0.50:51234>: Disconnect received",
			Class{Category: model.LogAccess, Action: "ssh_logout", Actor: "root", Remote: "10.0.0.50"}},
		{"rpcd", "luci: accepted login on / for root from 10.0.0.50",
			Class{Category: model.LogLogin, Action: "login", Outcome: model.OutcomeSuccess, Actor: "root", Remote: "10.0.0.50"}},
		{"uhttpd", "luci: failed login on / for root from 10.0.0.66",
			Class{Category: model.LogLogin, Action: "login_failed", Outcome: model.OutcomeFailure, Actor: "root", Remote: "10.0.0.66"}},
		{"netifd", "Network device 'eth1' link is down", Class{Category: model.LogPort, Action: "port_down", Subject: "eth1"}},
		{"netifd", "Interface 'wan' is now up", Class{Category: model.LogNetwork, Action: "interface_up", Subject: "wan"}},
		{"myapp", "user bob: login failed", Class{Category: model.LogLogin, Action: "login_failed", Outcome: model.OutcomeFailure}},
	} {
		got := Classify(c.app, c.msg)
		if got.Category != c.want.Category || got.Action != c.want.Action || got.Outcome != c.want.Outcome ||
			got.Actor != c.want.Actor || got.Remote != c.want.Remote || got.Subject != c.want.Subject {
			t.Errorf("%s: %q\n got %+v\nwant %+v", c.app, c.msg, got, c.want)
		}
	}
	for _, x := range [][2]string{
		{"CRON", "pam_unix(cron:session): session opened for user root"},
		{"pvedaemon", "<root@pam> successful auth for user 'root@pam'"}, // a ticket renewal as often as a sign-in
		{"sshd-session", "pam_unix(sshd:session): session closed for user root"},
	} {
		if c := Classify(x[0], x[1]); c.Severity != model.SevDebug {
			t.Errorf("%s %q should be debug: %+v", x[0], x[1], c)
		}
	}
}

func TestParseSyslog(t *testing.T) {
	now := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		line string
		want Message
	}{
		{`<38>1 2026-01-02T10:00:00.123Z host-01 sshd 4021 - - Accepted publickey for root from 10.0.0.5 port 1 ssh2`,
			Message{TS: time.Date(2026, 1, 2, 10, 0, 0, 123e6, time.UTC), Host: "host-01", App: "sshd", PID: "4021", Facility: 4, Severity: model.SevInfo,
				Text: "Accepted publickey for root from 10.0.0.5 port 1 ssh2"}},
		{`<165>1 2026-01-02T10:00:00Z host-01 app - ID47 [exampleSDID@32473 iut="3" eventSource="App\]x"][x y="z"] ` + "\ufeff" + `the message`,
			Message{TS: time.Date(2026, 1, 2, 10, 0, 0, 0, time.UTC), Host: "host-01", App: "app", Facility: 20, Severity: model.SevNotice, Text: "the message"}},
		{`<34>Jan  2 10:00:00 host-01 su[77]: FAILED su for root by bob`,
			Message{TS: time.Date(2026, 1, 2, 10, 0, 0, 0, time.UTC), Host: "host-01", App: "su", PID: "77", Facility: 4, Severity: model.SevCritical, Text: "FAILED su for root by bob"}},
		{`<86>Dec 31 23:59:59 host-01 sudo: alice : TTY=pts/0 ; PWD=/ ; USER=root ; COMMAND=/bin/ls`, // last year
			Message{TS: time.Date(2025, 12, 31, 23, 59, 59, 0, time.UTC), Host: "host-01", App: "sudo", Facility: 10, Severity: model.SevInfo,
				Text: "alice : TTY=pts/0 ; PWD=/ ; USER=root ; COMMAND=/bin/ls"}},
		{`<30>2026-01-02T05:00:00-05:00 nas-01 middlewared[1]: something`, // rsyslog RFC 3339 in a BSD message
			Message{TS: time.Date(2026, 1, 2, 10, 0, 0, 0, time.UTC), Host: "nas-01", App: "middlewared", PID: "1", Facility: 3, Severity: model.SevInfo, Text: "something"}},
		{`<6>kernel: eth0: Link is Down`, // no time, no host
			Message{Facility: 0, Severity: model.SevInfo, App: "kernel", Text: "eth0: Link is Down"}},
		{`<14>Jan  2 10:00:00 sw-core-01,switch,7.1: port 3 link up`, // vendor junk after the host
			Message{TS: time.Date(2026, 1, 2, 10, 0, 0, 0, time.UTC), App: "sw-core-01,switch,7.1", Facility: 1, Severity: model.SevInfo, Text: "port 3 link up"}},
		{`plain text with no header`, Message{Facility: 1, Severity: model.SevInfo, Text: "text with no header", Host: "plain"}},
	} {
		got := ParseSyslog(c.line, now, time.UTC)
		if !got.TS.Equal(c.want.TS) || got.Host != c.want.Host || got.App != c.want.App || got.PID != c.want.PID ||
			got.Facility != c.want.Facility || got.Severity != c.want.Severity || got.Text != c.want.Text {
			t.Errorf("%q\n got %+v\nwant %+v", c.line, got, c.want)
		}
	}
}

// OpenWrt's logd sends "<pri>Mmm dd hh:mm:ss host tag[pid]: text" (UDP).
func TestOpenWrtLine(t *testing.T) {
	now := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
	e := ParseSyslog(`<86>Nov 23 11:59:00 OpenWrt dropbear[2101]: Password auth succeeded for 'root' from 10.0.0.50:51234`, now, time.UTC).
		Entry("10.0.0.1", now)
	if e.Host != "OpenWrt" || e.App != "dropbear" || e.Action != "ssh_login" || e.Actor != "root" || e.Remote != "10.0.0.50" {
		t.Errorf("openwrt: %+v", e)
	}
}

func TestEntry(t *testing.T) {
	now := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	e := ParseSyslog(`<86>Jan  2 11:59:00 host-01 sshd[1]: Failed password for root from 10.0.0.66 port 2 ssh2`, now, time.UTC).Entry("10.0.0.7", now)
	if e.Origin != model.OriginSyslog || e.Source != "10.0.0.7" || e.HostIP != "10.0.0.7" || e.Host != "host-01" ||
		e.Category != model.LogAccess || e.Severity != model.SevWarning || e.Outcome != model.OutcomeFailure {
		t.Errorf("entry: %+v", e)
	}
	// A clock far off (an unset RTC) is replaced by the time it arrived.
	june := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	e = ParseSyslog(`<14>Jan  1 00:00:00 cam-01 app: hello`, june, time.UTC).Entry("10.0.0.8", june)
	if !e.TS.Equal(june) {
		t.Errorf("far-off clock kept: %v", e.TS)
	}
	// Unknown auth-facility lines are still access entries.
	e = ParseSyslog(`<38>Jan  2 11:00:00 host-01 polkitd: Registered Authentication Agent`, now, time.UTC).Entry("10.0.0.7", now)
	if e.Category != model.LogAccess {
		t.Errorf("auth facility: %+v", e)
	}
}

func TestNoiseAndEmbeddedLevels(t *testing.T) {
	now := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		line   string
		sev    model.Severity
		cat    model.LogCategory
		action string
		msg    string
	}{
		// rsyslog escapes colour codes as #033[..m: dropped, and the printed level wins
		{`<14>Nov 23 11:00:00 seerr node[1]: 2026-11-24T03:38:00.014Z [#033[34mdebug#033[39m][Download Tracker]: Found 10 item(s)`,
			model.SevDebug, model.LogSystem, "", "2026-11-24T03:38:00.014Z [debug][Download Tracker]: Found 10 item(s)"},
		{`<14>Nov 23 11:00:00 grafana grafana[1]: logger=context level=info msg="Request Completed"`, model.SevInfo, model.LogSystem, "", ""},
		{`<14>Nov 23 11:00:00 app app[1]: level=error msg="db down"`, model.SevError, model.LogSystem, "", ""},
		{`<14>Nov 23 11:00:00 unpoller unpoller[1]: 2026/11/23 19:38:42 [INFO] UniFi Measurements Exported.`, model.SevInfo, model.LogSystem, "", ""},
		{`<14>Nov 23 11:00:00 app-01 webapp[1]: INFO:     10.0.0.15:59164 - "GET / HTTP/1.1" 303 See Other`, model.SevInfo, model.LogSystem, "", ""},
		{`<14>Nov 23 11:00:00 app app[1]: WARNING: disk almost full`, model.SevWarning, model.LogSystem, "", ""},
		{`<11>Nov 23 11:00:00 cf cloudflared[1]: 2026-11-23T10:42:56Z WRN Serve tunnel error error="accept stream"`, model.SevWarning, model.LogSystem, "", ""},
		{`<14>Nov 23 11:00:00 app app[1]: retried after an error, all good`, model.SevInfo, model.LogSystem, "", ""}, // a word, not a level
		{`<14>Nov 23 11:00:00 app app[1]: 10:00 DBG cache warm`, model.SevDebug, model.LogSystem, "", ""},
		// systemd: routine runs and a failing unit's extra lines are debug; one warning per failure
		{`<30>Nov 23 11:00:00 h systemd[1]: Starting webapp-update.service - Update the app from git...`, model.SevDebug, model.LogSystem, "unit_routine", ""},
		{`<30>Nov 23 11:00:00 h systemd[1]: webapp-update.service: Deactivated successfully.`, model.SevDebug, model.LogSystem, "unit_routine", ""},
		{`<27>Nov 23 11:00:00 h systemd[1]: Failed to start x-sensor.service - Collect sensor metrics.`, model.SevDebug, model.LogService, "unit_failed_detail", ""},
		{`<29>Nov 23 11:00:00 h systemd[1]: x-sensor.service: Main process exited, code=exited, status=1/FAILURE`, model.SevDebug, model.LogService, "unit_failed_detail", ""},
		{`<28>Nov 23 11:00:00 h systemd[1]: x-sensor.service: Failed with result 'exit-code'.`, model.SevWarning, model.LogService, "unit_failed", ""},
		{`<30>Nov 23 11:00:00 h qemu-ga[1]: info: guest-ping called`, model.SevDebug, model.LogSystem, "guest_agent", ""},
	} {
		e := ParseSyslog(c.line, now, time.UTC).Entry("10.0.0.7", now)
		if e.Severity != c.sev || e.Category != c.cat || e.Action != c.action || (c.msg != "" && e.Message != c.msg) {
			t.Errorf("%q\n got %s/%s/%s %q", c.line, e.Severity, e.Category, e.Action, e.Message)
		}
	}
}
