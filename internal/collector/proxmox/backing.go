package proxmox

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"path"
	"slices"
	"strconv"

	"github.com/Bestbow35/rackward/internal/collector"
)

// A VM that is switched off "runs" while vzdump backs it up: Proxmox starts it paused, reads its disks through it and
// stops it again. Its guest never boots, so it counts as stopped throughout; otherwise every backup of it would be a
// "started" and then a "stopped" (decision 0140).

// VMListFile is the raw file for a node's own list of its VMs.
func VMListFile(node string) string { return path.Join("nodes", node, "qemu.json") }

// VMStatusFile is the raw file for the state of one VM that a backup holds.
func VMStatusFile(node string, vmid int) string {
	return path.Join("nodes", node, "qemu", strconv.Itoa(vmid), "status.json")
}

// VMList is /nodes/<node>/qemu. Unlike /cluster/resources, which can be some seconds old, it says how the VMs are now.
type VMList = envelope[[]wireVM]

type wireVM struct {
	VMID   flexInt `json:"vmid"`
	Status string  `json:"status,omitempty"`
	Lock   string  `json:"lock,omitempty"` // "backup" while vzdump has it
}

// VMStatus is /nodes/<node>/qemu/<vmid>/status/current.
type VMStatus = envelope[struct {
	Status    string `json:"status,omitempty"`
	QMPStatus string `json:"qmpstatus,omitempty"` // "prelaunch": started, but its guest never ran
}]

// fetchBackingUp reads what tells a running VM from one that only its backup started. Both reads are optional: without
// them a VM is what the cluster says.
func (c *Collector) fetchBackingUp(ctx context.Context, raw collector.Raw, res Resources, online map[string]bool) {
	var nodes []string
	for _, r := range res.Data {
		if r.Type == "qemu" && r.Template == 0 && r.Status == "running" && online[r.Node] && !slices.Contains(nodes, r.Node) {
			nodes = append(nodes, r.Node)
		}
	}
	for _, node := range nodes {
		base := "/nodes/" + url.PathEscape(node) + "/qemu"
		b, err := c.get(ctx, base)
		var list VMList
		if err == nil {
			err = json.Unmarshal(b, &list)
		}
		if err != nil {
			c.log.Debug("proxmox: node's VM list not read", "collector", c.name, "node", node, "err", err)
			continue
		}
		raw[VMListFile(node)] = b
		for _, v := range list.Data {
			if v.Lock != "backup" || v.Status != "running" {
				continue
			}
			b, err := c.get(ctx, fmt.Sprintf("%s/%d/status/current", base, v.VMID))
			if err != nil {
				c.log.Debug("proxmox: VM's state not read", "collector", c.name, "vmid", int(v.VMID), "err", err)
				continue
			}
			raw[VMStatusFile(node, int(v.VMID))] = b
		}
	}
}

// settleBackups corrects res: a "running" VM that only its backup started, or that has just been stopped, is stopped.
func settleBackups(raw collector.Raw, res *Resources) error {
	live := map[string]map[int]string{} // node → its VMs' states now
	for i := range res.Data {
		r := &res.Data[i]
		if r.Type != "qemu" || r.Status != "running" {
			continue
		}
		if _, ok := live[r.Node]; !ok {
			live[r.Node] = map[int]string{}
			if b, ok := raw[VMListFile(r.Node)]; ok {
				var list VMList
				if err := json.Unmarshal(b, &list); err != nil {
					return fmt.Errorf("proxmox %s: %w", VMListFile(r.Node), err)
				}
				for _, v := range list.Data {
					live[r.Node][int(v.VMID)] = v.Status
				}
			}
		}
		if live[r.Node][r.VMID] == "stopped" {
			r.Status = "stopped"
			continue
		}
		if b, ok := raw[VMStatusFile(r.Node, r.VMID)]; ok {
			var st VMStatus
			if err := json.Unmarshal(b, &st); err != nil {
				return fmt.Errorf("proxmox %s: %w", VMStatusFile(r.Node, r.VMID), err)
			}
			if st.Data.Status == "stopped" || st.Data.QMPStatus == "prelaunch" {
				r.Status = "stopped"
			}
		}
	}
	return nil
}
