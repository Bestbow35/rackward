package model

import "time"

// CheckIn is a link a script calls when it finishes (decision 0157), with how
// often the call should come. Whether it is late is backup.CheckInState's to
// say. The secret in the link is never here: the store keeps its fingerprint.
type CheckIn struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	DeviceID string `json:"device_id,omitempty"` // what it backs up; a good call then counts as a copy of it
	EveryMin int    `json:"every_min"`           // how often it runs
	LateMin  int    `json:"late_min"`            // how much later than that is still fine

	Created    time.Time  `json:"created"`
	LastAt     *time.Time `json:"last_at,omitempty"`     // the last call
	LastOK     *time.Time `json:"last_ok,omitempty"`     // the last one that said it went well
	LastStatus string     `json:"last_status,omitempty"` // BackupOK | BackupFailed; "" = never called
	LastCode   int        `json:"last_code,omitempty"`   // the script's exit code, when it sent one

	ToldDue    string     `json:"-"` // the due time a missing call was told for
	ToldFailed *time.Time `json:"-"` // when a failed run was last told
}

// RestoreTest is when somebody last tried to get something back from a backup
// system (decision 0157), written down by hand.
type RestoreTest struct {
	Key    string    `json:"key"`              // backup.System's
	Since  time.Time `json:"since"`            // when the system was first listed: the reminder counts from here until a first test
	Tested string    `json:"tested,omitempty"` // YYYY-MM-DD
	Note   string    `json:"note,omitempty"`
	By     string    `json:"by,omitempty"`

	ToldFor string `json:"-"` // the day a reminder counted from
}
