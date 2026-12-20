package unifidrive

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"
)

// Wire types: only the fields the parser reads. Ubiquiti doesn't document this
// API: shaped after answers other projects recorded from real units (decision
// 0096), so every field may be missing.

const typeShared = "shared"

// DeviceInfo is GET /proxy/drive/api/v2/systems/device-info.
type DeviceInfo struct {
	Name              string `json:"name" scrub:"host"`
	Model             string `json:"model"`           // UNASPRO4
	Version           string `json:"version"`         // UniFi Drive
	FirmwareVersion   string `json:"firmwareVersion"` // UniFi OS
	NetworkInterfaces []struct {
		Interface     string `json:"interface"`     // ethernet | sfp+ | aggregate-sfp+
		InterfaceName string `json:"interfaceName"` // enp0s1 | lag0
		Connected     bool   `json:"connected"`
		LinkSpeed     string `json:"linkSpeed,omitempty"` // "GbE" | "2.5 GbE" | "10 GbE"
		Address       string `json:"address,omitempty"`
		MAC           string `json:"mac,omitempty"`
	} `json:"networkInterfaces"`
}

// System is GET /api/system (UniFi OS). An account with few rights gets a
// short answer: the name, the MAC and the model.
type System struct {
	MAC      string `json:"mac,omitempty"`
	Hardware struct {
		FirmwareVersion string `json:"firmwareVersion,omitempty"`
	} `json:"hardware"`
	Firmware struct {
		Latest struct {
			Version string `json:"version,omitempty"` // "v5.1.19+3fbc1da"
		} `json:"latest"`
	} `json:"firmware"`
	Apps struct {
		Controllers []struct {
			Name            string  `json:"name"` // drive
			Version         string  `json:"version,omitempty"`
			UpdateAvailable version `json:"updateAvailable,omitempty"`
		} `json:"controllers,omitempty"`
	} `json:"apps"`
}

// version reads a version sent as a string; anything else (null, false) is none.
type version string

func (v *version) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) != nil {
		s = ""
	}
	*v = version(s)
	return nil
}

// Storage is GET /proxy/drive/api/v2/storage.
type Storage struct {
	Pools      []Pool `json:"pools"`
	Disks      []Disk `json:"disks"`
	CacheSlots []Disk `json:"cacheSlots"`
}

// Pool is one storage pool. Sizes are bytes.
type Pool struct {
	ID         string      `json:"id"`
	Number     int         `json:"number"`
	Status     string      `json:"status"` // fullyOperational | syncing | atRisk | …
	Capacity   int64       `json:"capacity"`
	Usage      int64       `json:"usage"`
	ActiveRAID string      `json:"activeRaidGroupId,omitempty"`
	RAIDGroups []RAIDGroup `json:"raidGroups"`
	Cache      *struct {
		Status string `json:"status"`
	} `json:"cache,omitempty"`
	Scrubbing *struct {
		Status   string `json:"status"` // idle | inProgress | paused
		Schedule struct {
			Enabled bool `json:"enabled"`
		} `json:"schedule"`
		LastTaskRun *struct {
			Status     string `json:"status"` // optimal | repaired | critical | interrupted | aborted_…
			FinishedAt stamp  `json:"finishedAt"`
		} `json:"lastTaskRun"`
	} `json:"dataScrubbing,omitempty"`
}

// RAIDGroup is one RAID group of a pool; Protection counts the disks it can lose.
type RAIDGroup struct {
	ID                 string  `json:"id"`
	CurrentLevel       string  `json:"currentLevel"`
	ConfigLevel        string  `json:"configLevel"`
	CurrentProtection  *int    `json:"currentProtection"`
	ExpectedProtection *int    `json:"expectedProtection"`
	Progress           float64 `json:"progress"`
}

// Disk is a drive bay or SSD cache slot; an empty one has state "empty".
type Disk struct {
	SlotID        string   `json:"slotId"`
	PoolID        string   `json:"poolId,omitempty"`
	Type          string   `json:"type"` // HDD | SSD
	State         string   `json:"state"`
	Model         string   `json:"model"`
	Serial        string   `json:"serial,omitempty" scrub:"serial"`
	Size          int64    `json:"size"`
	Temperature   float64  `json:"temperature"`
	PowerOnHours  int64    `json:"powerOnHours"`
	BadSectors    int64    `json:"badSectorCount"`
	Uncorrectable int64    `json:"uncorrectableSectorCount"`
	LifeSpan      *float64 `json:"lifeSpan,omitempty"` // % left, SSDs
	RiskReasons   []any    `json:"riskReasons,omitempty"`
}

// Drives is GET /proxy/drive/api/v2/drives.
type Drives struct {
	Drives []Drive `json:"drives"`
}

// Drive is one shared (or personal) drive.
type Drive struct {
	Type   string `json:"type"` // shared | personal
	Name   string `json:"name" scrub:"label"`
	PoolID string `json:"storagePoolId"`
	Quota  int64  `json:"quota"` // decimal GB, -1 = none
	Usage  *int64 `json:"usage"` // bytes
}

// stamp is a time sent as ISO 8601, or as Unix seconds or milliseconds.
type stamp struct{ time.Time }

func (s *stamp) UnmarshalJSON(b []byte) error {
	s.Time = time.Time{}
	t := strings.Trim(string(b), `"`)
	if n, err := strconv.ParseInt(t, 10, 64); err == nil && n > 0 {
		if n > 1e11 {
			n /= 1000
		}
		s.Time = time.Unix(n, 0).UTC()
	} else if p, err := time.Parse(time.RFC3339, t); err == nil {
		s.Time = p.UTC()
	}
	return nil
}

func (s stamp) MarshalJSON() ([]byte, error) {
	if s.IsZero() {
		return []byte("null"), nil
	}
	return json.Marshal(s.Time)
}

// WireType is the type each raw file decodes into (fixture scrubbing).
func WireType(file string) any {
	switch file {
	case FileInfo:
		return &DeviceInfo{}
	case FileSystem:
		return &System{}
	case FileStorage:
		return &Storage{}
	case FileDrives:
		return &Drives{}
	}
	return nil
}
