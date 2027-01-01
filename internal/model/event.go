package model

import "time"

// EventKind names a change (plan §4).
type EventKind string

// Event kinds produced by the diff engine (M2) and the check loop (M5).
const (
	EventBaseline     EventKind = "inventory_baseline" // first cycle on an empty inventory
	EventDeviceNew    EventKind = "device_new"
	EventDeviceGone   EventKind = "device_gone" // missing for gone_after_cycles cycles
	EventDeviceBack   EventKind = "device_back" // a gone device reappeared
	EventDeviceDown   EventKind = "device_down" // the source reports it offline
	EventDeviceUp     EventKind = "device_up"
	EventGuestStarted EventKind = "guest_started"
	EventGuestStopped EventKind = "guest_stopped"
	EventIPChanged    EventKind = "ip_changed"
	EventLinkUp       EventKind = "link_up"
	EventLinkDown     EventKind = "link_down" // missing for gone_after_cycles cycles
	EventLinkMoved    EventKind = "link_moved"

	// Ports (decision 0021): a physical port's link state or negotiated speed
	// changed between two fresh reads of its device. Sent only when chosen
	// (decision 0122). Flapping: 6 or more ups and downs in 30 minutes, once
	// per 30 minutes; raised by the logs loop, same subject as the port's.
	EventPortUp       EventKind = "port_up"
	EventPortDown     EventKind = "port_down"
	EventPortSpeed    EventKind = "port_speed"
	EventPortFlapping EventKind = "port_flapping"

	// Service checks (M5): a check failed check.FailAfter times in a row, or
	// passed again after that.
	EventServiceDown EventKind = "service_down"
	EventServiceUp   EventKind = "service_up"

	// Media stack (M6b): an app stopped/started answering; a request got stuck
	// at a stage, or became playable.
	EventMediaStageDown        EventKind = "media_stage_down"
	EventMediaStageUp          EventKind = "media_stage_up"
	EventMediaRequestStuck     EventKind = "media_request_stuck"
	EventMediaRequestUnstuck   EventKind = "media_request_unstuck"
	EventMediaRequestAvailable EventKind = "media_request_available"

	// Health (M7): a disk, pool, storage or backup job became degraded, needs
	// a look (warning), or is fine again.
	EventHealthDegraded EventKind = "health_degraded"
	EventHealthWarning  EventKind = "health_warning"
	EventHealthOK       EventKind = "health_ok"

	// Manual changes (M8): the user added or removed a device or a cable by
	// hand, or accepted a suggested unmanaged switch. Never alerts.
	EventDeviceAdded   EventKind = "device_added"
	EventDeviceRemoved EventKind = "device_removed"
	EventLinkAdded     EventKind = "link_added"
	EventLinkRemoved   EventKind = "link_removed"

	// IPAM (M16, decision 0031): two or more devices seen this cycle carry the
	// same address, or no longer do (after gone_after_cycles cycles without).
	// Subject "ip:<address>".
	EventIPConflict        EventKind = "ip_conflict"
	EventIPConflictCleared EventKind = "ip_conflict_cleared"

	// CrowdSec (decision 0211): it blocks one of the user's own addresses, or no
	// longer does. Subject "blocked:<address or range>"; DeviceID the (first)
	// device that has it, "" when none is known.
	EventOwnBlocked   EventKind = "own_blocked"
	EventOwnUnblocked EventKind = "own_unblocked"

	// Exposure (M17, decision 0032): something became reachable from the
	// internet (a port forward, a UPnP mapping, a tunnel's name, a VPN server,
	// a name on a proxy the internet reaches), or no longer is. Subject
	// "exposure:<key>".
	EventExposureNew  EventKind = "exposure_new"
	EventExposureGone EventKind = "exposure_gone"

	// Backups (M18, decision 0033): a guest or dataset has no recent copy
	// (none at all, or the last good one is older than health.backup_max_age);
	// a backup, replication, sync or verify run failed. Subject
	// "backup:<target key>" / "backup-job:<source>/<job>".
	EventBackupMissing EventKind = "backup_missing"
	EventBackupFailed  EventKind = "backup_failed"

	// Versions (M19, decision 0034): a device's OS or firmware, an app's or a
	// container's image changed version (a digest change under the same tag
	// counts). Never on first sight. Subject "version:<key>".
	EventVersionChanged EventKind = "version_changed"
	// Configs (M20, decision 0035): a device's configuration read differs
	// from the last version kept. Never on first sight. Subject
	// "config:<key>"; details name both versions' hashes.
	EventConfigChanged EventKind = "config_changed"

	// Power (M21, decision 0036): a UPS lost mains and runs on its battery,
	// or has mains again; its battery is low (it will shut down soon), or no
	// longer. Subject: the UPS's health item, "health:<device>/ups/<name>" /
	// "health:<device>/battery/<name>".
	EventUPSOnBattery  EventKind = "ups_on_battery"
	EventUPSOnMains    EventKind = "ups_on_mains"
	EventUPSLowBattery EventKind = "ups_low_battery"
	EventUPSBatteryOK  EventKind = "ups_battery_ok"

	// Wi-Fi (decision 0053): a wireless device is on another access point than
	// at the last read (both reads fresh). Info only, and a rule can match it
	// (phones roam all day, so it's in no preset). Subject "wifi:<device id>".
	EventWiFiRoamed EventKind = "wifi_roamed"

	// Assets (M24, decision 0039): an asset's warranty ends within the
	// warning window (assets.warranty_days, 30 by default), or ended while
	// nobody was told. Once per warranty date. Subject "asset:<id>".
	EventWarrantyEnding EventKind = "warranty_ending"

	// Backups (decision 0157): it is time to try a restore from a backup
	// system (backups.restore_test_days after the last one written down, 180
	// by default). Once per test. Subject "restore-test:<source>|<kind>". A
	// script's check-in raises backup_failed when it says so and backup_missing
	// when it doesn't come, subject "backup:checkin/<id>".
	EventRestoreTestDue EventKind = "restore_test_due"

	// Logins (decision 0081): one address failed to sign in or log in over
	// SSH again and again (5 times in 10 minutes, counted from the log
	// catalog), on any device that sends or has its log read. At most once an
	// hour per address. Subject "login:<address>"; DeviceID when every attempt
	// was on one device.
	EventLoginFailures EventKind = "login_failures"

	// Sources (decision 0122): a source couldn't be read in 3 scans in a row,
	// or answers again after that. Subject "source:<name>".
	EventSourceFailing EventKind = "source_failing"
	EventSourceAnswers EventKind = "source_answers"

	// Newer versions (decision 0122): a newer version of something that runs
	// became known, or a high or critical CVE in the version that runs. Once
	// per version / CVE, never on first sight. Subject "update:<name>" /
	// "cve:<name>" ("updates" / "cves" when several are told in one).
	EventUpdateAvailable EventKind = "update_available"
	EventSecurityIssue   EventKind = "security_issue"
)

// Event is one recorded change.
type Event struct {
	ID        int64     `json:"id,omitempty"` // assigned by the store
	TS        time.Time `json:"ts"`
	Kind      EventKind `json:"kind"`
	DeviceID  string    `json:"device_id,omitempty"`
	LinkID    string    `json:"link_id,omitempty"`
	ServiceID string    `json:"service_id,omitempty"`
	// Subject names what the event is about when that isn't a device, link
	// or service: "app:<name>", "request:<seerr app>/<id>" (M6b),
	// "health:<device id>/<kind>/<name>" (M7).
	Subject string         `json:"subject,omitempty"`
	Summary string         `json:"summary"`
	Before  map[string]any `json:"before,omitempty"`
	After   map[string]any `json:"after,omitempty"`
}
