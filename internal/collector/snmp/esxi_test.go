package snmp

import (
	"math"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// ESXi 6.7 U3 on a mini PC, SNMPv3 (SHA/AES), scrubbed recording with health
// read: IF-MIB, ENTITY-MIB (one backplane entry), VMWARE-SYSTEM-MIB,
// VMWARE-VMINFO-MIB (4 VMs, one NIC each), hrStorageTable.
func TestParseESXi67(t *testing.T) {
	s := load(t, "esxi-6.7u3")
	if len(s.Devices) != 1 {
		t.Fatalf("devices: %d", len(s.Devices))
	}
	d := s.Devices[0]
	if d.Kind != model.KindServer || d.Vendor != "MeLE Computer" || d.Model != "Quieter2" ||
		!strings.HasPrefix(d.Serial, "SN-FAKE-") || d.OS != "VMware ESXi" || d.OSVersion != "6.7.0 U3 (build 15160138)" {
		t.Errorf("host: %+v", d)
	}
	if d.MgmtIP != "10.0.1.10" {
		t.Errorf("mgmt %q", d.MgmtIP)
	}
	var phys []model.Interface
	for _, i := range s.Interfaces {
		if i.DeviceKey == "self" && i.Kind.IsPhysical() {
			phys = append(phys, i)
		}
	}
	if len(phys) != 1 || phys[0].PortIndex != 1 || phys[0].SpeedMbps != 1000 || !phys[0].OperUp || phys[0].MAC == "" {
		t.Errorf("uplinks (vmnics): %+v", phys)
	}

	if len(s.Guests) != 4 {
		t.Fatalf("guests: %d", len(s.Guests))
	}
	ids := map[string]bool{}
	for _, g := range s.Guests {
		ids[g.GuestID] = true
		if g.Key != "vm:"+g.GuestID || g.ParentKey != "self" || g.GuestKind != model.GuestVM ||
			g.Status != model.StatusUp || !strings.HasPrefix(g.Name, "dev-") || !strings.HasPrefix(g.OS, "Linux ") {
			t.Errorf("guest: %+v", g)
		}
		var nics []model.Interface
		for _, i := range s.Interfaces {
			if i.DeviceKey == g.Key {
				nics = append(nics, i)
			}
		}
		if len(nics) != 1 || nics[0].Kind != model.IfVirtual || !model.UsableMAC(nics[0].MAC) ||
			nics[0].Bridge == "" || !nics[0].OperUp || nics[0].Name == "" {
			t.Errorf("guest %s NICs: %+v", g.Key, nics)
		}
	}
	for _, id := range []string{"1", "4", "7", "9"} {
		if !ids[id] {
			t.Errorf("no guest with VM ID %s", id)
		}
	}
	// Guest MACs are normalised (lowercase aa:bb:cc:dd:ee:ff), as switches'
	// MAC tables are, so correlate can find them there.
	for _, i := range s.Interfaces {
		if i.DeviceKey == "vm:1" && (i.MAC != "02:00:00:00:00:04" || model.MustMAC(i.MAC) != i.MAC) {
			t.Errorf("vm:1 MAC %q", i.MAC)
		}
	}

	// Only the VMFS volume: boot banks (RAM disks) and memory are skipped.
	if len(s.Health) != 1 || len(s.HealthRead) != 1 || s.HealthRead[0] != "self" {
		t.Fatalf("health %+v read %v", s.Health, s.HealthRead)
	}
	h := s.Health[0]
	if h.Kind != model.HealthStorage || h.DeviceKey != "self" || h.Status != model.HealthOK ||
		h.UsedPct == nil || math.Abs(*h.UsedPct-35.555) > 0.01 ||
		h.Detail["type"] != "vmfs" || h.Detail["total"] != int64(469248*1048576) {
		t.Errorf("storage: %+v used %v", h, h.UsedPct)
	}
	if len(s.Warnings) != 0 {
		t.Errorf("warnings: %v", s.Warnings)
	}
}

// ESXi 8.0 U3, nested (a VM under VMware Workstation), SNMPv3, scrubbed
// recording with health. Its one VM has never run and has no VMware Tools:
// the agent then says "E: tools not installed" for the OS and all zeros for
// the MAC. ESXi 7+ lists the OSDATA (VMFS-L) system volume as a fixed disk.
func TestParseESXi80(t *testing.T) {
	s := load(t, "esxi-8.0u3")
	d := s.Devices[0]
	if d.Kind != model.KindServer || d.OS != "VMware ESXi" || d.OSVersion != "8.0.3 (build 24677879)" ||
		d.Vendor != "VMware, Inc." || d.Model != "VMware20,1" || !strings.HasPrefix(d.Serial, "SN-FAKE-") {
		t.Errorf("host: %+v", d)
	}
	if len(s.Guests) != 1 {
		t.Fatalf("guests: %d", len(s.Guests))
	}
	g := s.Guests[0]
	if g.Key != "vm:1" || g.Status != model.StatusDown || g.OS != "" {
		t.Errorf("guest: %+v", g)
	}
	for _, i := range s.Interfaces {
		if i.DeviceKey == g.Key && (i.MAC != "" || i.OperUp || i.Bridge == "") {
			t.Errorf("never-run guest's NIC: %+v", i)
		}
	}
	// The datastore and OSDATA; not the two boot banks, not memory.
	if len(s.Health) != 2 || len(s.HealthRead) != 1 {
		t.Errorf("health %+v read %v", s.Health, s.HealthRead)
	}
	for _, h := range s.Health {
		if h.Kind != model.HealthStorage || h.UsedPct == nil || h.Detail["type"] != "vmfs" {
			t.Errorf("storage: %+v", h)
		}
	}
}

func TestGuestOS(t *testing.T) {
	for in, want := range map[string]string{
		"Linux 6.8.0-149-generic Ubuntu 24.04.5 LTS": "Linux 6.8.0-149-generic Ubuntu 24.04.5 LTS",
		"E: tools not installed":                     "",
		"W: unknown":                                 "",
		"":                                           "",
	} {
		if got := guestOS(in); got != want {
			t.Errorf("guestOS(%q) = %q, want %q", in, got, want)
		}
	}
}

// Health is read only when due: a walk without hrStorageTable reports no
// health and doesn't claim to have read it (stale items stay as they were).
func TestParseESXiWithoutHealth(t *testing.T) {
	raw, err := collector.ReadRaw("../../../testdata/snmp/esxi-6.7u3")
	if err != nil {
		t.Fatal(err)
	}
	var kept []string
	for _, l := range strings.Split(string(raw[WalkFile]), "\n") {
		if !strings.HasPrefix(l, ".1.3.6.1.2.1.25.2.3.") {
			kept = append(kept, l)
		}
	}
	raw[WalkFile] = []byte(strings.Join(kept, "\n"))
	s, err := Parse("t", raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Health) != 0 || len(s.HealthRead) != 0 || len(s.Guests) != 4 {
		t.Errorf("health %v read %v guests %d", s.Health, s.HealthRead, len(s.Guests))
	}
}

// An agent that serves no VMWARE-SYSTEM-MIB still says what it is in
// sysDescr; the version comes from there.
func TestParseESXiFromSysDescr(t *testing.T) {
	raw := collector.Raw{WalkFile: []byte(`.1.3.6.1.2.1.1.1.0 s "VMware ESXi 8.0.3 build-24022510 VMware, Inc. x86_64"
.1.3.6.1.2.1.1.2.0 o .1.3.6.1.4.1.6876.4.1
.1.3.6.1.2.1.1.5.0 s "esx-01"
`)}
	s, err := Parse("t", raw)
	if err != nil {
		t.Fatal(err)
	}
	d := s.Devices[0]
	if d.Kind != model.KindServer || d.OS != "VMware ESXi" || d.OSVersion != "8.0.3 (build 24022510)" || d.Vendor != "" {
		t.Errorf("host: %+v", d)
	}
	if len(s.Guests) != 0 || len(s.Health) != 0 {
		t.Errorf("guests %v health %v", s.Guests, s.Health)
	}
}

// ESXi is keyed on sysObjectID, like MikroTik: a sysDescr that says "VMware
// ESXi" from any other agent changes nothing.
func TestESXiKeyedOnObjectID(t *testing.T) {
	raw := collector.Raw{WalkFile: []byte(`.1.3.6.1.2.1.1.1.0 s "VMware ESXi 8.0.3 build-24022510 VMware, Inc. x86_64"
.1.3.6.1.2.1.1.2.0 o .1.3.6.1.4.1.8072.3.2.10
.1.3.6.1.2.1.1.5.0 s "h"
`)}
	s, err := Parse("t", raw)
	if err != nil {
		t.Fatal(err)
	}
	if d := s.Devices[0]; d.Kind == model.KindServer || d.OSVersion != "" {
		t.Errorf("treated as ESXi: %+v", d)
	}
}

// A storage row whose size or use didn't arrive (one column's walk failed)
// has no use to report: unknown, not 0 % used.
func TestESXiStoragePartial(t *testing.T) {
	raw := collector.Raw{WalkFile: []byte(`.1.3.6.1.2.1.1.1.0 s "VMware ESXi 8.0.3 build-1 VMware, Inc. x86_64"
.1.3.6.1.2.1.1.2.0 o .1.3.6.1.4.1.6876.4.1
.1.3.6.1.2.1.1.5.0 s "h"
.1.3.6.1.2.1.25.2.3.1.2.1 o .1.3.6.1.2.1.25.2.1.4
.1.3.6.1.2.1.25.2.3.1.3.1 s "/vmfs/volumes/ds-1"
.1.3.6.1.2.1.25.2.3.1.4.1 i 1048576
.1.3.6.1.2.1.25.2.3.1.5.1 i 1000
`)}
	s, err := Parse("t", raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Health) != 1 {
		t.Fatalf("health: %+v", s.Health)
	}
	h := s.Health[0]
	if h.Name != "ds-1" || h.Status != model.HealthUnknown || h.UsedPct != nil || h.Detail["used"] != nil {
		t.Errorf("storage: %+v used %v", h, h.UsedPct)
	}
}

func TestVMState(t *testing.T) {
	for in, want := range map[string]model.Status{
		"powered on": model.StatusUp, "poweredOn": model.StatusUp,
		"powered off": model.StatusDown, "poweredOff": model.StatusDown, "suspended": model.StatusDown,
		"": model.StatusUnknown, "something new": model.StatusUnknown,
	} {
		if got := vmState(in); got != want {
			t.Errorf("vmState(%q) = %q, want %q", in, got, want)
		}
	}
}

// The ESXi columns are read, and scrubbed, like every other walked column;
// the health ones too, though they are walked only when health is due.
func TestESXiRootsAllowed(t *testing.T) {
	for _, oid := range []string{vmwProdName, vmwVmDisplayName + ".1", vmwVmMAC + ".1.1", hrStorageUsed + ".5"} {
		if !allowed(oid) {
			t.Errorf("%s not allowed", oid)
		}
	}
	if allowed(".1.3.6.1.4.1.6876.2.1.1.3.1") { // vmwVmConfigFile: a path with names in it, never read
		t.Error("vmwVmConfigFile allowed")
	}
}

// Only an ESXi agent's backplane(4) entity is read as the host hardware: any
// other class from ESXi, and a backplane from any other agent, give nothing.
func TestESXiBackplaneOnly(t *testing.T) {
	for _, tc := range []struct {
		name, oid, descr, class, model string
	}{
		{"esxi backplane", ".1.3.6.1.4.1.6876.4.1", "VMware ESXi 8.0.3 build-1 VMware, Inc. x86_64", "4", "Box-1"},
		{"esxi module", ".1.3.6.1.4.1.6876.4.1", "VMware ESXi 8.0.3 build-1 VMware, Inc. x86_64", "9", ""},
		{"other agent backplane", ".1.3.6.1.4.1.8072.3.2.10", "Linux host 6.1.0", "4", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := collector.Raw{WalkFile: []byte(`.1.3.6.1.2.1.1.1.0 s "` + tc.descr + `"
.1.3.6.1.2.1.1.2.0 o ` + tc.oid + `
.1.3.6.1.2.1.1.5.0 s "h"
.1.3.6.1.2.1.47.1.1.1.1.4.1 i 0
.1.3.6.1.2.1.47.1.1.1.1.5.1 i ` + tc.class + `
.1.3.6.1.2.1.47.1.1.1.1.11.1 s "SN-FAKE-0009"
.1.3.6.1.2.1.47.1.1.1.1.12.1 s "Maker"
.1.3.6.1.2.1.47.1.1.1.1.13.1 s "Box-1"
`)}
			s, err := Parse("t", raw)
			if err != nil {
				t.Fatal(err)
			}
			if d := s.Devices[0]; d.Model != tc.model {
				t.Errorf("model %q, want %q (%+v)", d.Model, tc.model, d)
			}
		})
	}
}
