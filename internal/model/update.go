package model

import "time"

// UpdateInfo is what a system says about its own updates (M19, decision
// 0034): the version it runs and the newer one it knows of, from the
// system's own update check (Proxmox's apt list, TrueNAS's update status, a
// UniFi controller's firmware list, RouterOS's package update). Reading it
// never starts a check or an update. A source that read them replaces its
// own; one that didn't (not due, or failed) keeps the last (like backups).
type UpdateInfo struct {
	DeviceKey string `json:"device_key,omitempty"`
	DeviceID  string `json:"device_id,omitempty"` // set by correlate
	Source    string `json:"source"`
	// Product is what is updated: "Proxmox VE", "TrueNAS", "UniFi firmware".
	Product string `json:"product"`
	// App: an application on the device, not its system (UniFi Protect on a
	// console; decision 0210).
	App bool `json:"app,omitempty"`
	// Current is "" when the system offers an update without saying what runs.
	Current string `json:"current,omitempty"`
	// Latest is the newer version the system offers; "" when it says it's up
	// to date.
	Latest string `json:"latest,omitempty"`
	// NotSaid: the system didn't say whether there is a newer one, so no Latest
	// doesn't mean it's up to date.
	NotSaid bool `json:"not_said,omitempty"`
	// Packages counts pending package updates (Proxmox: apt), 0 when the
	// system doesn't update by package.
	Packages int `json:"packages,omitempty"`
	// Notes is a one-line summary of the newer release, when the system has one.
	Notes   string     `json:"notes,omitempty"`
	Checked *time.Time `json:"checked,omitempty"` // when the system last looked, if it says
}

// Key identifies an update report across cycles.
func (u *UpdateInfo) Key() string {
	who := u.DeviceID
	if who == "" {
		who = u.DeviceKey
	}
	return u.Source + "|" + who + "|" + u.Product
}
