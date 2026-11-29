package proxmox

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/configs"
	"github.com/Bestbow35/rackward/internal/model"
)

// Config names (M20, decision 0035): a guest's config, the same lines as
// /etc/pve/qemu-server/<id>.conf or /etc/pve/lxc/<id>.conf, from the guest
// config Fetch already reads every cycle.
const (
	ConfigVM  = "VM config"
	ConfigLXC = "Container config"
)

// guestConfigFile renders a guest's config file: key: value, sorted, without
// the digest (it changes with every edit anyway). Proxmox already hides
// cipassword; it's masked if a release ever doesn't.
func guestConfigFile(snap *collector.Snapshot, key, typ string, b []byte) error {
	var doc struct {
		Data map[string]json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		return err
	}
	kv := map[string]string{}
	for k, v := range doc.Data {
		if k == "digest" {
			continue
		}
		var s string
		if err := json.Unmarshal(v, &s); err != nil {
			s = strings.TrimSpace(string(v)) // a number
		}
		kv[k] = s
	}
	if len(kv) == 0 {
		return nil
	}
	text, n := configs.KV(kv)
	name := ConfigVM
	if typ == "lxc" {
		name = ConfigLXC
	}
	snap.Configs = append(snap.Configs, model.ConfigFile{DeviceKey: key, Source: snap.Collector, Name: name, Format: "kv",
		Ext: ".conf", Content: text, Masked: n})
	return nil
}

func guestConfigErr(file string, err error) error { return fmt.Errorf("proxmox %s: %w", file, err) }
