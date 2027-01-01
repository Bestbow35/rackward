package synology

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
)

// Wire types: the Web API's answers, only the fields the parser reads (the
// fixture scrubber re-encodes captures through these). Shaped after the
// answers recorded in py-synologydsm-api's tests and Synology's API names;
// the ovseth network shape was also checked on DSM 7.2.2 (decision 0189).

// Envelope is every answer: {"success": true, "data": …} or {"success": false, "error": {"code": 105}}.
type Envelope[T any] struct {
	Success bool `json:"success"`
	Data    *T   `json:"data,omitempty"`
	Error   *struct {
		Code int `json:"code"`
	} `json:"error,omitempty"`
}

// num reads a number sent as a JSON number or a string ("4000787030016").
type num struct {
	v  float64
	ok bool
}

func (n *num) UnmarshalJSON(b []byte) error {
	f, err := strconv.ParseFloat(strings.Trim(string(b), `"`), 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		*n = num{}
		return nil
	}
	*n = num{v: f, ok: true}
	return nil
}

func (n num) MarshalJSON() ([]byte, error) {
	if !n.ok {
		return []byte("null"), nil
	}
	return json.Marshal(n.v)
}

// APIInfo is SYNO.API.Info query: where each API lives and its versions.
type APIInfo map[string]struct {
	Path       string `json:"path"`
	MinVersion int    `json:"minVersion"`
	MaxVersion int    `json:"maxVersion"`
}

// DSMInfo is SYNO.DSM.Info getinfo.
type DSMInfo struct {
	Model         string `json:"model"`
	Serial        string `json:"serial,omitempty" scrub:"serial"`
	Version       string `json:"version,omitempty"`        // build number
	VersionString string `json:"version_string,omitempty"` // "DSM 7.2.1-69057 Update 5"
	RAM           int    `json:"ram,omitempty"`            // MB
	Temperature   *int   `json:"temperature,omitempty"`
}

// Network is SYNO.DSM.Network list.
type Network struct {
	Hostname   string `json:"hostname" scrub:"host"`
	Interfaces []struct {
		ID  string `json:"id"` // eth0, bond0, ovs_eth0
		MAC string `json:"mac,omitempty"`
		IP  []struct {
			Address string `json:"address"`
			Netmask string `json:"netmask"`
		} `json:"ip,omitempty"`
		Type string `json:"type,omitempty"` // lan | pppoe | …
	} `json:"interfaces"`
}

// SystemNetwork is the network view of SYNO.Core.System info.
type SystemNetwork struct {
	Interfaces []struct {
		ID     string `json:"id"`
		MAC    string `json:"mac,omitempty"`
		Type   string `json:"type,omitempty"`
		Mask   string `json:"mask,omitempty"`
		Speed  num    `json:"speed,omitempty"`
		Addr   string `json:"addr,omitempty"`
		Status string `json:"status,omitempty"`
	} `json:"nif"`
}

// BondLink is the link state of a bond or one of its physical members.
type BondLink struct {
	Name   string `json:"ifname"`
	Type   string `json:"type"`
	Status string `json:"status"`
	Speed  num    `json:"speed"`
}

// Bonds is SYNO.Core.Network.Bond list. The members need not have MACs.
type Bonds []struct {
	BondLink
	Mode    string     `json:"mode,omitempty"`
	Members []BondLink `json:"slaves"`
}

// Packages is SYNO.Core.Package list.
type Packages struct {
	Packages []struct {
		ID         string `json:"id"`
		Name       string `json:"name"`
		Version    string `json:"version,omitempty"`
		Additional struct {
			InstallType string `json:"install_type,omitempty"` // "" | system | system_hidden
			Status      string `json:"status,omitempty"`       // running | stop
		} `json:"additional"`
	} `json:"packages"`
}

// Containers is SYNO.Docker.Container list (Container Manager / Docker).
type Containers struct {
	Containers []wireContainer `json:"containers"`
}

type wirePort struct {
	ContainerPort int    `json:"container_port"`
	HostPort      int    `json:"host_port"`
	Type          string `json:"type"` // tcp | udp
}

type wireContainer struct {
	Name   string `json:"name"`
	Image  string `json:"image,omitempty"`
	Status string `json:"status,omitempty"` // running | stopped | exited | paused
	State  *struct {
		Status  string `json:"Status,omitempty"`
		Running bool   `json:"Running,omitempty"`
	} `json:"State,omitempty"`
	PortBindings []wirePort `json:"port_bindings,omitempty"`
	Profile      *struct {
		PortBindings []wirePort `json:"port_bindings,omitempty"`
	} `json:"profile,omitempty"`
}

// VMs is SYNO.Virtualization.Guest list (Virtual Machine Manager).
type VMs struct {
	Guests []struct {
		GuestID string `json:"guest_id"`
		Name    string `json:"name"`
		Status  string `json:"status"` // running | shutdown | …
	} `json:"guests"`
}

// Storage is SYNO.Storage.CGI.Storage load_info.
type Storage struct {
	Disks []struct {
		ID              string `json:"id"`     // sda / sata1
		Name            string `json:"name"`   // "Drive 1"
		Device          string `json:"device"` // /dev/sda
		Model           string `json:"model,omitempty"`
		Vendor          string `json:"vendor,omitempty"`
		Serial          string `json:"serial,omitempty" scrub:"serial"`
		SizeTotal       num    `json:"size_total"`
		Temp            num    `json:"temp"`
		Status          string `json:"status,omitempty"`
		SmartStatus     string `json:"smart_status,omitempty"`
		OverviewStatus  string `json:"overview_status,omitempty"`
		ExceedBadSector bool   `json:"exceed_bad_sector_thr,omitempty"`
		BelowRemainLife bool   `json:"below_remain_life_thr,omitempty"`
		RemainLife      num    `json:"remain_life"` // %, -1 = not reported
		Unc             num    `json:"unc"`
		IsSSD           bool   `json:"isSsd,omitempty"`
		DiskType        string `json:"diskType,omitempty"` // SATA | SAS | NVMe
		UsedBy          string `json:"used_by,omitempty"`  // reuse_1 (a pool's id)
	} `json:"disks"`
	StoragePools []struct {
		ID                string   `json:"id"` // reuse_1
		NumID             int      `json:"num_id"`
		Status            string   `json:"status"`      // normal | degraded | crashed | …
		DeviceType        string   `json:"device_type"` // raid_5 | shr_2 | basic …
		Disks             []string `json:"disks"`
		DiskFailureNumber int      `json:"disk_failure_number"`
		ScrubbingStatus   string   `json:"scrubbingStatus,omitempty"` // no_action | manual_running | schedule_paused …
		Progress          *struct {
			Percent string `json:"percent"`
			Step    string `json:"step"`
		} `json:"progress,omitempty"`
		Size struct {
			Total num `json:"total"`
			Used  num `json:"used"`
		} `json:"size"`
	} `json:"storagePools"`
	Volumes []struct {
		ID       string `json:"id"` // volume_1
		NumID    int    `json:"num_id"`
		Status   string `json:"status"`
		FSType   string `json:"fs_type,omitempty"`
		PoolPath string `json:"pool_path,omitempty"` // reuse_1
		VolPath  string `json:"vol_path,omitempty"`  // /volume1
		Size     struct {
			Total num `json:"total"`
			Used  num `json:"used"`
		} `json:"size"`
	} `json:"volumes"`
}

// Shares is SYNO.Core.Share list: every shared folder. share_quota_used is
// what it uses, in MiB, on volumes that keep count (btrfs).
type Shares struct {
	Shares []struct {
		Name    string `json:"name" scrub:"label"`
		VolPath string `json:"vol_path,omitempty"` // /volume1
		Used    *num   `json:"share_quota_used,omitempty"`
	} `json:"shares"`
}

// BackupTasks is SYNO.Backup.Task list (Hyper Backup).
type BackupTasks struct {
	TaskList []wireTask `json:"task_list,omitempty"`
	Tasks    []wireTask `json:"tasks,omitempty"`
}

type wireTask struct {
	TaskID     int    `json:"task_id"`
	Name       string `json:"name"`
	State      string `json:"state,omitempty"` // backupable | error_detect | broken | restore_only …
	TargetType string `json:"target_type,omitempty"`
}

// BackupStatus is SYNO.Backup.Task status for one task.
type BackupStatus struct {
	State           string `json:"state,omitempty"`
	Status          string `json:"status,omitempty"`          // none | backup | waiting …
	LastResult      string `json:"last_bkp_result,omitempty"` // done | failed | partial | cancel …
	LastTime        string `json:"last_bkp_time,omitempty"`
	LastEndTime     string `json:"last_bkp_end_time,omitempty"`
	LastSuccessTime string `json:"last_bkp_success_time,omitempty"`
	NextTime        string `json:"next_bkp_time,omitempty"`
}

// WireType is the type each raw file decodes into (fixture scrubbing).
func WireType(file string) any {
	switch {
	case file == FileAPIs:
		return &Envelope[APIInfo]{}
	case file == FileInfo:
		return &Envelope[DSMInfo]{}
	case file == FileNetwork:
		return &Envelope[Network]{}
	case file == FileSystemNetwork:
		return &Envelope[SystemNetwork]{}
	case file == FileBonds:
		return &Envelope[Bonds]{}
	case file == FilePackages:
		return &Envelope[Packages]{}
	case file == FileContainers:
		return &Envelope[Containers]{}
	case file == FileVMs:
		return &Envelope[VMs]{}
	case file == FileStorage:
		return &Envelope[Storage]{}
	case file == FileShares:
		return &Envelope[Shares]{}
	case file == FileBackups:
		return &Envelope[BackupTasks]{}
	case strings.HasPrefix(file, "backup-status-"):
		return &Envelope[BackupStatus]{}
	}
	return nil
}
