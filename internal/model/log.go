package model

import "time"

// LogCategory groups log entries the way people look for them (decision 0021).
type LogCategory string

// Log categories. The order is the order the UI lists them in.
const (
	LogLogin    LogCategory = "login"    // sign-ins and sign-outs to web UIs and APIs, failed ones too
	LogAccess   LogCategory = "access"   // SSH, shells and consoles, sudo / su, VPN sessions
	LogPort     LogCategory = "port"     // a port went up or down, changed speed, flapped; cables moved
	LogNetwork  LogCategory = "network"  // internet / WAN, STP, DHCP and other network-wide events
	LogDevice   LogCategory = "device"   // devices and guests: new, gone, up, down, started, stopped
	LogClient   LogCategory = "client"   // clients joining, leaving, roaming (Wi-Fi and wired)
	LogService  LogCategory = "service"  // service checks and media apps going down and up
	LogHealth   LogCategory = "health"   // disks, pools, storage, backups
	LogTask     LogCategory = "task"     // jobs a source ran: backups, VM start/stop, migrations
	LogConfig   LogCategory = "config"   // settings changed, in Rackward or on a source
	LogSecurity LogCategory = "security" // firewall blocks, intrusion alerts, refused access
	LogSystem   LogCategory = "system"   // everything else a host logs
)

// LogCategories lists every category in display order.
var LogCategories = []LogCategory{
	LogLogin, LogAccess, LogPort, LogNetwork, LogDevice, LogClient,
	LogService, LogHealth, LogTask, LogConfig, LogSecurity, LogSystem,
}

// Severity is how much a log entry matters, on the syslog scale (folded to six).
type Severity string

// Severities, lowest first.
const (
	SevDebug    Severity = "debug"
	SevInfo     Severity = "info"
	SevNotice   Severity = "notice"
	SevWarning  Severity = "warning"
	SevError    Severity = "error"
	SevCritical Severity = "critical"
)

// Severities lists every severity, lowest first.
var Severities = []Severity{SevDebug, SevInfo, SevNotice, SevWarning, SevError, SevCritical}

// Rank orders severities (debug 0 … critical 5); an unknown one ranks as info.
func (s Severity) Rank() int {
	for i, x := range Severities {
		if x == s {
			return i
		}
	}
	return 1
}

// Outcomes of an attempt (a sign-in, a command, a task).
const (
	OutcomeSuccess = "success"
	OutcomeFailure = "failure"
)

// Log origins: where an entry was recorded. Pulled entries use their
// source's collector kind ("proxmox", "truenas", "unifi", "mikrotik").
const (
	OriginRackward = "rackward" // this app: its own sign-ins and changes, and every event
	OriginSyslog   = "syslog"   // received on the syslog listener
)

// LogEntry is one thing that happened, from any origin.
type LogEntry struct {
	ID         int64     `json:"id,omitempty"` // assigned by the store
	TS         time.Time `json:"ts"`           // when it happened (the origin's clock)
	ReceivedAt time.Time `json:"received_at,omitempty"`

	Origin string `json:"origin"`
	// Source is the collector instance it was read from, or the sending
	// address for syslog. Empty for Rackward's own entries.
	Source   string      `json:"source,omitempty"`
	Category LogCategory `json:"category"`
	// Action is a short machine name: login, login_failed, ssh_login, sudo,
	// port_down, task, … The UI filters on category; action is for detail.
	Action   string   `json:"action,omitempty"`
	Severity Severity `json:"severity"`
	Outcome  string   `json:"outcome,omitempty"` // success | failure | ""

	DeviceID string `json:"device_id,omitempty"` // resolved by internal/logs
	Host     string `json:"host,omitempty"`      // the host as the entry names it
	HostIP   string `json:"host_ip,omitempty"`   // its address (a syslog sender, a source)
	App      string `json:"app,omitempty"`       // program or service: sshd, sudo, pvedaemon, rackward
	Actor    string `json:"actor,omitempty"`     // who did it
	Remote   string `json:"remote,omitempty"`    // where they came from
	Subject  string `json:"subject,omitempty"`   // what it is about: a port, a VM, a setting
	Message  string `json:"message"`

	Attrs   map[string]any `json:"attrs,omitempty"`
	EventID int64          `json:"event_id,omitempty"` // the event this entry mirrors

	// Key makes a pulled entry idempotent: unique per origin + source. A
	// later read with the same key updates the entry (a task that finished).
	Key string `json:"-"`
	// GuestID names a guest on Host (a Proxmox VMID) so the entry can be
	// put on the guest's device. Not stored.
	GuestID string `json:"-"`
}
