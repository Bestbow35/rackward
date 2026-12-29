package model

import "time"

// Storage area kinds.
const (
	AreaDataset = "dataset" // a ZFS dataset (TrueNAS)
	AreaShare   = "share"   // a shared folder (Synology, QNAP) or user share (Unraid)
	AreaVolume  = "volume"  // a Synology or QNAP volume
	AreaArray   = "array"   // Unraid's array
	AreaPool    = "pool"    // an Unraid cache pool
)

// StorageArea is a named part of a NAS: what it holds, as the NAS counts it
// (decision 0046). Read with health. A plain folder has no size a NAS can
// report without walking it, so it isn't one.
type StorageArea struct {
	DeviceKey string `json:"device_key,omitempty"` // the NAS in the snapshot
	DeviceID  string `json:"device_id,omitempty"`  // set by correlate
	Source    string `json:"source"`               // collector instance name
	Kind      string `json:"kind"`                 // AreaDataset, AreaShare, …
	Name      string `json:"name"`                 // "tank/media/movies", "movies", "volume1", "array"
	Path      string `json:"path,omitempty"`       // where the NAS mounts it
	// Used is everything the area takes, in bytes: for a dataset its children
	// and snapshots too. Available is what it can still grow by.
	Used      int64 `json:"used"`
	Available int64 `json:"available,omitempty"`
	Snapshots int64 `json:"snapshots,omitempty"` // of Used: held by snapshots (children's too)
	// Own is what a computer that mounts the area sees as used (a dataset's
	// own files, without children or snapshots): how an app's disk is
	// recognised. 0: a mount of it doesn't show a size of its own.
	Own int64 `json:"own,omitempty"`
	// Unsized: the NAS reports no size for this area (an Unraid share; a
	// Synology shared folder off btrfs). Used is then 0.
	Unsized bool `json:"unsized,omitempty"`
	// In names the volume, array or pool a share is on, when known.
	In string `json:"in,omitempty"`
	// ReadAt is when it was last read (set by diff).
	ReadAt time.Time `json:"read_at,omitzero"`
}

// Key identifies an area: "<source>|<name>". It stays the same when the
// NAS's device ID changes.
func (a StorageArea) Key() string { return a.Source + "|" + a.Name }

// Holder: a volume, array or pool, which holds everything on it rather than
// one kind of thing.
func (a StorageArea) Holder() bool {
	return a.Kind == AreaVolume || a.Kind == AreaArray || a.Kind == AreaPool
}
