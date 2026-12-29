package proxmox

// How full guests' own disks are (decision 0091). A container's root disk is in
// the list of guests; what a VM uses is only known inside it, so its QEMU guest
// agent is asked. Read with health.

import (
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// AgentFSFile is what the QEMU agent says about a VM's filesystems.
func AgentFSFile(node string, vmid int) string {
	return path.Join("nodes", node, "qemu", strconv.Itoa(vmid), "fsinfo.json")
}

// AgentFS is /nodes/<node>/qemu/<vmid>/agent/get-fsinfo.
type AgentFS = envelope[struct {
	Result []wireFS `json:"result"`
}]

// agentSilent stands for the answer of an agent that is on in Proxmox but not running in the VM.
const agentSilent = `{"data":{"result":null}}`

type wireFS struct {
	Name       string `json:"name"`
	Mountpoint string `json:"mountpoint"`
	Type       string `json:"type"`
	Used       int64  `json:"used-bytes,omitempty"`
	Total      int64  `json:"total-bytes,omitempty"`
	Disk       []struct {
		Dev string `json:"dev,omitempty"`
	} `json:"disk,omitempty"`
}

// guestVolume is one disk line of a guest's config: where it is and its size.
type guestVolume struct{ Store, Size string }

var volumeKey = regexp.MustCompile(`^(rootfs|(scsi|virtio|sata|ide)\d+)$`)

// parseVolume reads "SSD:subvol-119-disk-0,size=16G"; ok=false for a CD drive,
// an empty one, and a path that isn't a Proxmox volume.
func parseVolume(s string) (v guestVolume, ok bool) {
	for i, part := range strings.Split(s, ",") {
		k, val, _ := strings.Cut(part, "=")
		switch {
		case i == 0:
			v.Store, _, ok = strings.Cut(strings.TrimPrefix(part, "volume="), ":")
			if !ok || v.Store == "" || strings.Contains(v.Store, "/") {
				return guestVolume{}, false
			}
		case k == "media" && val == "cdrom":
			return guestVolume{}, false
		case k == "size":
			v.Size = val
		}
	}
	return v, true
}

// fsSkipped: read-only images, always full by nature.
var fsSkipped = map[string]bool{"squashfs": true, "iso9660": true, "udf": true, "cdfs": true, "cramfs": true, "erofs": true}

// parseGuestDisks adds a running guest's filesystems as health items of the
// guest. Nothing is said of a stopped guest: what was read before stays. A VM
// that can't be seen into gets one item of unknown status saying why.
func parseGuestDisks(snap *collector.Snapshot, key string, r wireResource, cfg guestConfig, raw collector.Raw, stores map[string]wireStorage) error {
	if r.Status != "running" {
		return nil
	}
	item := func(name string, used, total int64) model.Health {
		return model.Health{DeviceKey: key, Kind: model.HealthFilesystem, Name: name, Source: Kind, Status: model.HealthOK,
			UsedPct: pctOf(float64(used), float64(total)),
			Detail: map[string]any{"guest": r.Type, "vmid": r.VMID, "node": r.Node,
				"total": total, "used": used, "avail": max(total-used, 0)}}
	}
	on := func(h *model.Health, volume string) {
		v, ok := cfg.Volumes[volume]
		if !ok {
			return
		}
		h.Detail["volume"], h.Detail["store"] = volume, v.Store
		if v.Size != "" {
			h.Detail["volume_size"] = v.Size
		}
		if s, ok := stores[v.Store]; ok && s.Total > 0 {
			h.Detail["store_avail"] = s.Avail
		}
	}
	if r.Type == "lxc" {
		if r.MaxDisk <= 0 || r.Disk <= 0 {
			return nil
		}
		h := item("/", r.Disk, r.MaxDisk)
		on(&h, "rootfs")
		snap.Health = append(snap.Health, h)
		snap.HealthRead = append(snap.HealthRead, key)
		return nil
	}

	unseen := func(agent, why string) {
		snap.Health = append(snap.Health, model.Health{DeviceKey: key, Kind: model.HealthFilesystem, Name: "disks", Source: Kind,
			Status: model.HealthUnknown, Reasons: []string{"can't tell how full: the QEMU guest agent " + why},
			Detail: map[string]any{"guest": r.Type, "vmid": r.VMID, "node": r.Node, "agent": agent}})
		snap.HealthRead = append(snap.HealthRead, key)
	}
	b, ok := raw[AgentFSFile(r.Node, r.VMID)]
	if !ok {
		if !agentOn(cfg.Agent) {
			unseen("off", "is off")
		}
		return nil
	}
	var fs AgentFS
	if err := json.Unmarshal(b, &fs); err != nil {
		// An agent that lacks the command (OPNsense) answers an error object
		// where the list goes.
		var refused envelope[struct {
			Result struct {
				Error json.RawMessage `json:"error"`
			} `json:"result"`
		}]
		if json.Unmarshal(b, &refused) == nil && refused.Data.Result.Error != nil {
			unseen("silent", "can't list filesystems")
			return nil
		}
		return fmt.Errorf("proxmox %s: %w", AgentFSFile(r.Node, r.VMID), err)
	}
	if fs.Data.Result == nil {
		unseen("silent", "isn't answering")
		return nil
	}
	seen := map[string]bool{} // one filesystem mounted at several places counts once
	for _, f := range fs.Data.Result {
		if f.Total <= 0 || f.Mountpoint == "" || fsSkipped[strings.ToLower(f.Type)] || strings.HasPrefix(f.Mountpoint, "/snap/") || seen[f.Name] {
			continue
		}
		seen[f.Name] = f.Name != ""
		h := item(f.Mountpoint, f.Used, f.Total)
		h.Detail["fs"] = f.Type
		h.Detail["fs_name"] = f.Name
		if len(f.Disk) == 1 && f.Disk[0].Dev != "" {
			h.Detail["dev"] = f.Disk[0].Dev
		}
		// Which of several virtual disks it is on isn't said.
		if len(cfg.Volumes) == 1 {
			for k := range cfg.Volumes {
				on(&h, k)
			}
		}
		snap.Health = append(snap.Health, h)
	}
	snap.HealthRead = append(snap.HealthRead, key)
	return nil
}
