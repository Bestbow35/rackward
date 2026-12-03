package snmp

import (
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// VMware ESXi (decision 0050). Everything here is keyed on the agent saying
// it is ESXi (quirks.esxi), and reads only what the agent serves:
//   - VMWARE-SYSTEM-MIB: the OS and its version;
//   - ENTITY-MIB: the host hardware, which ESXi reports as one top-level entry
//     of class backplane(4), not chassis(3), so entity() skips it;
//   - VMWARE-VMINFO-MIB: the VMs (guests) and their NICs' MACs and port groups;
//   - HOST-RESOURCES-MIB hrStorageTable: VMFS / NFS volumes, as health.
// The agent serves no BRIDGE-MIB, LLDP-MIB or ipAddrTable.

// entClassBackplane is entPhysicalClass backplane(4).
const entClassBackplane = 4

// esxiDevice fills the host's identity: hardware from ENTITY-MIB, OS from
// VMWARE-SYSTEM-MIB (else sysDescr). Parse makes it a server.
func esxiDevice(w Walk, d *model.Device, descr string) {
	if d.Model == "" {
		hostEntity(w, d)
	}
	d.OS = strings.TrimSpace(w.Text(vmwProdName))
	ver := strings.TrimSpace(w.Text(vmwProdVersion))
	build := strings.TrimSpace(w.Text(vmwProdBuild))
	if d.OS == "" || ver == "" {
		// "VMware ESXi 6.7.0 build-15160138 VMware, Inc. x86_64"
		f := strings.Fields(descr)
		if len(f) >= 3 {
			d.OS, ver = f[0]+" "+f[1], f[2]
		}
		if len(f) >= 4 && build == "" {
			build = strings.TrimPrefix(f[3], "build-")
		}
	}
	if ver == "" {
		return
	}
	// 6.x: "6.7.0" + update 3 → "6.7.0 U3". From 7.0 the third number is the
	// update ("8.0.3" is 8.0 Update 3): it isn't repeated.
	if u := strings.TrimSpace(w.Text(vmwProdUpdate)); u != "" && u != "0" {
		if parts := strings.Split(ver, "."); len(parts) < 3 || parts[2] != u {
			ver += " U" + u
		}
	}
	if build != "" {
		ver += " (build " + build + ")"
	}
	d.OSVersion = ver
}

// hostEntity reads the top-level ENTITY-MIB entry of class backplane(4)
// (contained in 0, lowest index): where ESXi puts the host hardware. Only
// ESXi agents get here, so entity() keeps reading chassis(3) only for every
// other vendor.
func hostEntity(w Walk, d *model.Device) {
	best := 0
	for idx, v := range w.Column(entPhysicalContainedIn) {
		n := atoi(idx)
		if c, ok := v.Number(); !ok || c != 0 || n <= 0 {
			continue
		}
		if cl, ok := w[entPhysicalClass+"."+idx].Number(); !ok || cl != entClassBackplane {
			continue
		}
		if best == 0 || n < best {
			best = n
		}
	}
	if best == 0 {
		return
	}
	str := func(col string) string { return strings.TrimSpace(w.Text(fmt.Sprintf("%s.%d", col, best))) }
	if s := str(entPhysicalModelName); s != "" {
		d.Model = s
	}
	if s := str(entPhysicalMfgName); s != "" {
		d.Vendor = s
	}
	if s := str(entPhysicalSerialNum); s != "" {
		d.Serial = s
	}
}

// esxiGuests reports one guest per vmwVmTable row, with its NICs from
// vmwVmNetTable. Key "vm:<VM ID>"; the VM ID is the host's own (vim-cmd).
func esxiGuests(snap *collector.Snapshot, w Walk, hostKey string) {
	ids := make([]int, 0)
	for idx := range w.Column(vmwVmDisplayName) {
		if n := atoi(idx); n > 0 {
			ids = append(ids, n)
		}
	}
	sort.Ints(ids)
	nics := map[int][]int{} // VM ID → NIC indexes
	for idx := range w.Column(vmwVmMAC) {
		if a := arcs(idx); len(a) == 2 {
			nics[a[0]] = append(nics[a[0]], a[1])
		}
	}
	for _, id := range ids {
		at := func(col string) string { return strings.TrimSpace(w.Text(fmt.Sprintf("%s.%d", col, id))) }
		g := model.Device{
			Key:       fmt.Sprintf("vm:%d", id),
			Kind:      model.KindOther,
			Name:      at(vmwVmDisplayName),
			OS:        guestOS(at(vmwVmGuestOS)),
			ParentKey: hostKey,
			GuestKind: model.GuestVM,
			GuestID:   fmt.Sprint(id),
			Status:    vmState(at(vmwVmState)),
			Source:    Kind,
		}
		snap.Guests = append(snap.Guests, g)

		list := nics[id]
		sort.Ints(list)
		seen := map[string]bool{}
		for _, n := range list {
			nat := func(col string) Value { return w[fmt.Sprintf("%s.%d.%d", col, id, n)] }
			x := model.Interface{DeviceKey: g.Key, Kind: model.IfVirtual, Source: Kind,
				Name:   strings.TrimSpace(nat(vmwVmNetName).Text()),
				Bridge: strings.TrimSpace(nat(vmwVmNetNetwork).Text()),
				OperUp: strings.EqualFold(strings.TrimSpace(nat(vmwVmNetConnected).Text()), "true"),
			}
			if x.Name == "" || seen[x.Name] {
				x.Name = fmt.Sprintf("nic%d", n)
			}
			seen[x.Name] = true
			if m := macBytes(nat(vmwVmMAC).Bytes); model.UsableMAC(m) {
				x.MAC = m
			}
			snap.Interfaces = append(snap.Interfaces, x)
		}
	}
}

// guestOS is what VMware Tools reports as the VM's OS (first line). Without
// Tools the agent writes a status instead, "E: tools not installed" (ESXi
// 8.0 U3); its other tables use "W: …" the same way. Those aren't an OS.
func guestOS(s string) string {
	if strings.HasPrefix(s, "E: ") || strings.HasPrefix(s, "W: ") {
		return ""
	}
	return firstLine(s)
}

// vmState maps vmwVmState ("powered on", "powered off", "suspended"; some
// releases write them without the space) to a status.
func vmState(s string) model.Status {
	switch strings.ReplaceAll(strings.ToLower(s), " ", "") {
	case "poweredon":
		return model.StatusUp
	case "poweredoff", "suspended":
		return model.StatusDown
	}
	return model.StatusUnknown
}

// esxiStorage reports VMFS (fixed disk) and NFS (network disk) volumes from
// hrStorageTable as storage health. ESXi names them only by path
// ("/vmfs/volumes/<uuid>"); the item is named by its last element. The rows
// it reports as RAM disks (boot banks, scratch) and memory are skipped. It
// returns whether the table was read (it is walked only when health is due).
func esxiStorage(snap *collector.Snapshot, w Walk, hostKey string) bool {
	types := w.Column(hrStorageType)
	if len(types) == 0 {
		return false
	}
	idxs := make([]string, 0, len(types))
	for idx := range types {
		idxs = append(idxs, idx)
	}
	sort.Slice(idxs, func(i, j int) bool { return atoi(idxs[i]) < atoi(idxs[j]) })
	for _, idx := range idxs {
		t := types[idx].Str
		if t != hrStorageFixedDisk && t != hrStorageNetworkDisk {
			continue
		}
		descr := strings.TrimSpace(w.Text(hrStorageDescr + "." + idx))
		name := path.Base(descr)
		if descr == "" || name == "." || name == "/" {
			name = "storage" + idx
		}
		h := model.Health{DeviceKey: hostKey, Kind: model.HealthStorage, Name: name, Source: Kind, Status: model.HealthUnknown,
			Detail: map[string]any{"path": descr, "type": "vmfs"}}
		if t == hrStorageNetworkDisk {
			h.Detail["type"] = "nfs"
		}
		// Each column is walked on its own, so one can be missing: then the
		// use isn't known, rather than 0 %.
		unit, okU := w[hrStorageAllocationUnits+"."+idx].Number()
		size, okS := w[hrStorageSize+"."+idx].Number()
		used, okD := w[hrStorageUsed+"."+idx].Number()
		if okU && okS && okD && unit > 0 && size > 0 {
			p := float64(used) / float64(size) * 100
			h.Status, h.UsedPct = model.HealthOK, &p
			h.Detail["total"], h.Detail["used"] = size*unit, used*unit
		}
		snap.Health = append(snap.Health, h)
	}
	return true
}
