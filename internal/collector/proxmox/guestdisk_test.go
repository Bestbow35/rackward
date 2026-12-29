package proxmox

import (
	"encoding/json"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

func TestGuestDisks(t *testing.T) {
	const gib = int64(1) << 30
	stores := map[string]wireStorage{"local-zfs": {Storage: "local-zfs", Total: 900 * gib, Avail: 200 * gib}}
	read := func(r wireResource, cfg, fs string) ([]model.Health, int) {
		t.Helper()
		var c GuestConfig
		if err := json.Unmarshal([]byte(`{"data":`+cfg+`}`), &c); err != nil {
			t.Fatal(err)
		}
		// Volumes survive being recorded.
		b, err := json.Marshal(c)
		if err != nil {
			t.Fatal(err)
		}
		c = GuestConfig{}
		if err := json.Unmarshal(b, &c); err != nil {
			t.Fatal(err)
		}
		raw := collector.Raw{}
		if fs != "" {
			raw[AgentFSFile("pve1", r.VMID)] = []byte(fs)
		}
		r.Node = "pve1"
		var snap collector.Snapshot
		if err := parseGuestDisks(&snap, "g", r, c.Data, raw, stores); err != nil {
			t.Fatal(err)
		}
		return snap.Health, len(snap.HealthRead)
	}

	ct := wireResource{Type: "lxc", VMID: 101, Status: "running", Disk: 3 * gib, MaxDisk: 4 * gib}
	hs, n := read(ct, `{"rootfs":"local-zfs:subvol-101-disk-0,size=4G","mp0":"/mnt/media,mp=/media"}`, "")
	if n != 1 || len(hs) != 1 || hs[0].Key() != "filesystem//" || *hs[0].UsedPct != 75 || hs[0].Detail["volume"] != "rootfs" ||
		hs[0].Detail["store"] != "local-zfs" || hs[0].Detail["store_avail"] != 200*gib {
		t.Errorf("container: %d %+v", n, hs)
	}
	ct.Status = "stopped"
	if hs, n := read(ct, `{}`, ""); n != 0 || len(hs) != 0 {
		t.Errorf("a stopped container keeps what was read: %+v", hs)
	}

	vm := wireResource{Type: "qemu", VMID: 201, Status: "running", MaxDisk: 50 * gib}
	const one = `{"agent":"1","scsi0":"local-zfs:vm-201-disk-0,size=50G","ide2":"none,media=cdrom"}`
	hs, n = read(vm, one, `{"data":{"result":[
		{"name":"sda1","mountpoint":"/","type":"ext4","used-bytes":45,"total-bytes":50,"disk":[{"dev":"/dev/sda1"}]},
		{"name":"sda1","mountpoint":"/var/lib/docker","type":"ext4","used-bytes":45,"total-bytes":50},
		{"name":"loop0","mountpoint":"/snap/core/1","type":"squashfs","used-bytes":5,"total-bytes":5},
		{"name":"sdb1","mountpoint":"/empty","type":"ext4"}]}}`)
	if n != 1 || len(hs) != 1 || *hs[0].UsedPct != 90 || hs[0].Detail["dev"] != "/dev/sda1" || hs[0].Detail["volume"] != "scsi0" {
		t.Errorf("VM: %d %+v", n, hs)
	}
	// With two disks, which one a filesystem is on isn't guessed.
	hs, _ = read(vm, `{"agent":"1","scsi0":"local-zfs:a,size=50G","scsi1":"local-zfs:b,size=9G"}`,
		`{"data":{"result":[{"name":"sda1","mountpoint":"/","type":"ext4","used-bytes":45,"total-bytes":50}]}}`)
	if len(hs) != 1 || hs[0].Detail["volume"] != nil {
		t.Errorf("two disks: %+v", hs)
	}

	for agent, x := range map[string][2]string{"off": {`{}`, ""}, "silent": {one, agentSilent}} {
		hs, n := read(vm, x[0], x[1])
		if n != 1 || len(hs) != 1 || hs[0].Status != model.HealthUnknown || hs[0].Detail["agent"] != agent || len(hs[0].Reasons) != 1 {
			t.Errorf("agent %s: %d %+v", agent, n, hs)
		}
	}
	if hs, n := read(vm, one, ""); n != 0 || len(hs) != 0 { // not asked, or it failed some other way
		t.Errorf("not read: %+v", hs)
	}
}

// An agent without get-fsinfo answers an error object; the VM is unknown, and
// the source is still read.
func TestGuestDisksUnsupportedCommand(t *testing.T) {
	r := wireResource{Type: "qemu", VMID: 110, Status: "running", Node: "pve1"}
	raw := collector.Raw{AgentFSFile("pve1", 110): []byte(
		`{"data":{"result":{"error":{"class":"CommandNotFound","desc":"The command guest-get-fsinfo has not been found"}}}}`)}
	var snap collector.Snapshot
	if err := parseGuestDisks(&snap, "g", r, guestConfig{Agent: "1"}, raw, nil); err != nil {
		t.Fatal(err)
	}
	if len(snap.Health) != 1 || snap.Health[0].Status != model.HealthUnknown {
		t.Errorf("health: %+v", snap.Health)
	}
}
