// Package proxmox reads Proxmox VE nodes and guests with a PVEAuditor API
// token (read-only). M1: inventory (nodes, NICs/bonds/bridges, guests and
// their NIC MACs). M5: guest IPs (container interfaces, QEMU guest agent) and
// port hints from guest notes. M7: disks + SMART, ZFS pools, storage usage
// and backup results, read only when health is due (collector.HealthDue).
package proxmox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/netip"
	"net/url"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/safe"
)

// Kind is the collector type name.
const Kind = "proxmox"

func init() {
	collector.RegisterParser(Kind, Parse)
	collector.Register(Kind, func(cfg *config.Config, log *slog.Logger) ([]collector.Collector, error) {
		var out []collector.Collector
		for _, c := range cfg.Collectors.Proxmox {
			if !c.Enabled {
				continue
			}
			x, err := New(c, log)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", c.Name, err)
			}
			out = append(out, x)
		}
		return out, nil
	})
}

// Raw file names (per-node / per-guest files live under nodes/<node>/).
const (
	FileVersion   = "version.json"
	FileStatus    = "cluster/status.json"
	FileNodes     = "nodes.json"
	FileResources = "cluster/resources.json"
)

// NetworkFile is the raw file for a node's network config.
func NetworkFile(node string) string { return path.Join("nodes", node, "network.json") }

// GuestConfigFile is the raw file for one guest's config.
func GuestConfigFile(node, typ string, vmid int) string {
	return path.Join("nodes", node, typ, strconv.Itoa(vmid), "config.json")
}

// LXCInterfacesFile is the raw file for a running container's interfaces (its IPs).
func LXCInterfacesFile(node string, vmid int) string {
	return path.Join("nodes", node, "lxc", strconv.Itoa(vmid), "interfaces.json")
}

// AgentInterfacesFile is the raw file for a running VM's guest-agent interfaces.
func AgentInterfacesFile(node string, vmid int) string {
	return path.Join("nodes", node, "qemu", strconv.Itoa(vmid), "agent-interfaces.json")
}

// Collector reads one Proxmox VE cluster (or single node).
type Collector struct {
	name string
	base string // …/api2/json
	hc   *http.Client
	log  *slog.Logger
	// historyAt: when the storages' history was last read (cycles never overlap).
	historyAt time.Time
}

// New builds a collector from its config entry.
func New(c config.Proxmox, log *slog.Logger) (*Collector, error) {
	if log == nil {
		log = slog.Default()
	}
	auth := "PVEAPIToken=" + c.TokenID + "=" + c.TokenSecret
	hc, err := httpx.New(httpx.Options{
		Collector:  c.Name,
		Insecure:   c.Insecure,
		CAFile:     c.CAFile,
		CertSHA256: c.CertSHA256,
		Log:        log,
		Timeout:    slowTimeout, // the ceiling; each call sets its own deadline (get / getSlow)
		Auth:       func(r *http.Request) { r.Header.Set("Authorization", auth) },
	})
	if err != nil {
		return nil, err
	}
	return &Collector{name: c.Name, base: strings.TrimRight(c.URL, "/") + "/api2/json", hc: hc, log: log}, nil
}

// Name implements collector.Collector.
func (c *Collector) Name() string { return c.name }

// Kind implements collector.Collector.
func (c *Collector) Kind() string { return Kind }

// Collect implements collector.Collector.
func (c *Collector) Collect(ctx context.Context) (*collector.Snapshot, error) {
	raw, err := c.Fetch(ctx)
	if err != nil {
		return nil, err
	}
	return c.Parse(raw)
}

// Parse implements collector.Fetcher.
func (c *Collector) Parse(raw collector.Raw) (*collector.Snapshot, error) { return Parse(c.name, raw) }

// Per-call timeouts. Inventory calls answer fast; health calls can be slow on
// a real node (/storage asks every storage for its status: 19 s seen with an
// iSCSI target; /disks/list runs smartctl per disk).
const (
	callTimeout = 15 * time.Second
	slowTimeout = 40 * time.Second
)

func (c *Collector) get(ctx context.Context, p string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	return httpx.Get(ctx, c.hc, c.base+p)
}

func (c *Collector) getSlow(ctx context.Context, p string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, slowTimeout)
	defer cancel()
	return httpx.Get(ctx, c.hc, c.base+p)
}

// healthMargin: health reads stop this long before the collector's own
// deadline, so a slow health read never costs the cycle its inventory.
const healthMargin = 3 * time.Second

// Fetch reads the cluster, each online node's network, and each guest config.
func (c *Collector) Fetch(ctx context.Context) (collector.Raw, error) {
	raw := collector.Raw{}
	for _, e := range []struct{ file, path string }{
		{FileVersion, "/version"},
		{FileStatus, "/cluster/status"},
		{FileNodes, "/nodes"},
		{FileResources, "/cluster/resources?type=vm"},
	} {
		b, err := c.get(ctx, e.path)
		if err != nil {
			return nil, err
		}
		raw[e.file] = b
	}
	var nodes Nodes
	if err := json.Unmarshal(raw[FileNodes], &nodes); err != nil {
		return nil, fmt.Errorf("proxmox %s: %w", FileNodes, err)
	}
	online := map[string]bool{}
	for _, n := range nodes.Data {
		if n.Status != "online" {
			continue
		}
		online[n.Node] = true
		b, err := c.get(ctx, "/nodes/"+url.PathEscape(n.Node)+"/network")
		if err != nil {
			return nil, err
		}
		raw[NetworkFile(n.Node)] = b
	}

	// Health runs alongside the guest reads, under a deadline that ends before
	// the collector's: if it runs late, only health is missing this time.
	healthRaw := collector.Raw{}
	healthDue := collector.HealthDue(ctx, c.name)
	var healthWG safe.Group
	if healthDue {
		hctx, cancel := ctx, context.CancelFunc(func() {})
		if dl, ok := ctx.Deadline(); ok {
			hctx, cancel = context.WithDeadline(ctx, dl.Add(-healthMargin))
		}
		healthWG.Go(func() {
			defer cancel()
			c.fetchAllHealth(hctx, healthRaw, online)
		})
	}

	var res Resources
	if err := json.Unmarshal(raw[FileResources], &res); err != nil {
		return nil, fmt.Errorf("proxmox %s: %w", FileResources, err)
	}
	c.fetchBackingUp(ctx, raw, res, online)
	if err := settleBackups(raw, &res); err != nil {
		return nil, err
	}
	type job struct {
		node, typ string
		vmid      int
		running   bool
	}
	var jobs []job
	for _, r := range res.Data {
		if (r.Type == "qemu" || r.Type == "lxc") && r.Template == 0 && online[r.Node] {
			jobs = append(jobs, job{r.Node, r.Type, r.VMID, r.Status == "running"})
		}
	}
	// Guest configs: a few at a time, so a large cluster doesn't hammer the API.
	var mu sync.Mutex
	var wg safe.Group
	sem := make(chan struct{}, 4)
	var failed []string
	for _, j := range jobs {
		wg.Go(func() {
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-sem }()
			base := fmt.Sprintf("/nodes/%s/%s/%d", url.PathEscape(j.node), j.typ, j.vmid)
			b, err := c.get(ctx, base+"/config")
			if err != nil {
				mu.Lock()
				failed = append(failed, fmt.Sprintf("%s/%d: %v", j.typ, j.vmid, err))
				mu.Unlock()
				return
			}
			files := map[string][]byte{GuestConfigFile(j.node, j.typ, j.vmid): b}
			// The guest's IPs, for service checks (M5). Only running guests have any.
			switch {
			case !j.running:
			case j.typ == "lxc":
				if b, err := c.get(ctx, base+"/interfaces"); err == nil {
					files[LXCInterfacesFile(j.node, j.vmid)] = b
				} else {
					c.log.Debug("proxmox: container interfaces not read", "collector", c.name, "vmid", j.vmid, "err", err)
				}
			case agentEnabled(b):
				// HTTP 500 = the agent isn't running inside the VM: common, not a problem.
				if b, err := c.get(ctx, base+"/agent/network-get-interfaces"); err == nil {
					files[AgentInterfacesFile(j.node, j.vmid)] = b
					if healthDue {
						if b, err := c.get(ctx, base+"/agent/get-fsinfo"); err == nil {
							files[AgentFSFile(j.node, j.vmid)] = b
						} else {
							c.log.Debug("proxmox: filesystems not read", "collector", c.name, "vmid", j.vmid, "err", err)
						}
					}
				} else {
					c.log.Debug("proxmox: guest agent not answering", "collector", c.name, "vmid", j.vmid, "err", err)
					var se *httpx.StatusError
					if healthDue && errors.As(err, &se) && se.Code == http.StatusInternalServerError {
						files[AgentFSFile(j.node, j.vmid)] = []byte(agentSilent)
					}
				}
			}
			mu.Lock()
			defer mu.Unlock()
			maps.Copy(raw, files)
		})
	}
	wg.Wait()
	healthWG.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	maps.Copy(raw, healthRaw)
	if len(failed) > 0 {
		sort.Strings(failed)
		raw["_missing.txt"] = []byte(strings.Join(failed, "\n") + "\n")
	}
	return raw, nil
}

// fetchAllHealth adds every online node's health files to raw. A node whose
// health can't be read gets a line in _health_missing.txt instead (a
// warning: the inventory still counts).
func (c *Collector) fetchAllHealth(ctx context.Context, raw collector.Raw, online map[string]bool) {
	var missing []string
	for _, e := range []struct{ file, path string }{
		{FileBackupJobs, "/cluster/backup"},
		{FileNotBackedUp, "/cluster/backup-info/not-backed-up"},
	} {
		if b, err := c.getSlow(ctx, e.path); err == nil {
			raw[e.file] = b
		} else {
			missing = append(missing, fmt.Sprintf("%s: %v", e.file, err))
		}
	}
	for _, node := range slices.Sorted(maps.Keys(online)) {
		files, err := c.fetchHealth(ctx, node)
		if err != nil {
			missing = append(missing, fmt.Sprintf("node %s: %v", node, err))
			continue
		}
		maps.Copy(raw, files)
		// Pending updates (M19): optional, a node that won't list them still has health.
		if b, err := c.getSlow(ctx, "/nodes/"+url.PathEscape(node)+"/apt/update"); err == nil {
			raw[AptFile(node)] = b
		} else {
			missing = append(missing, fmt.Sprintf("node %s: updates: %v", node, err))
		}
	}
	c.fetchHistory(ctx, raw, slices.Sorted(maps.Keys(online)), time.Now()) // last: it may be left out
	if len(missing) > 0 {
		raw["_health_missing.txt"] = []byte(strings.Join(missing, "\n") + "\n")
	}
}

// Parse turns Proxmox API responses into a snapshot.
func Parse(name string, raw collector.Raw) (*collector.Snapshot, error) {
	snap := collector.NewSnapshot(name, Kind)
	var ver Version
	if b, ok := raw[FileVersion]; ok {
		if err := json.Unmarshal(b, &ver); err != nil {
			return nil, fmt.Errorf("proxmox %s: %w", FileVersion, err)
		}
	}
	var status ClusterStatus
	if b, ok := raw[FileStatus]; ok {
		if err := json.Unmarshal(b, &status); err != nil {
			return nil, fmt.Errorf("proxmox %s: %w", FileStatus, err)
		}
	}
	var jobs *BackupJobs
	if b, ok := raw[FileBackupJobs]; ok {
		jobs = &BackupJobs{}
		if err := json.Unmarshal(b, jobs); err != nil {
			return nil, fmt.Errorf("proxmox %s: %w", FileBackupJobs, err)
		}
	}
	notBacked := 0
	nbSet, nbRead := map[int]bool{}, false
	if b, ok := raw[FileNotBackedUp]; ok {
		var nb NotBackedUp
		if err := json.Unmarshal(b, &nb); err != nil {
			return nil, fmt.Errorf("proxmox %s: %w", FileNotBackedUp, err)
		}
		notBacked, nbRead = len(nb.Data), true
		for _, x := range nb.Data {
			nbSet[x.VMID] = true
		}
	}
	nodeIP := map[string]string{}
	for _, s := range status.Data {
		if s.Type == "node" {
			nodeIP[s.Name] = ipOnly(s.IP)
		}
	}
	var nodes Nodes
	if err := decode(raw, FileNodes, &nodes); err != nil {
		return nil, err
	}
	var res Resources
	if err := decode(raw, FileResources, &res); err != nil {
		return nil, err
	}
	if err := reporting(nodes, res); err != nil {
		return nil, err
	}
	if err := settleBackups(raw, &res); err != nil {
		return nil, err
	}
	var healthNodes []string
	stores := map[string]map[string]wireStorage{} // node → its storages, when its health was read
	for _, n := range nodes.Data {
		key := nodeKey(n.Node)
		dev := model.Device{
			Key:       key,
			Kind:      model.KindServer,
			Name:      n.Node,
			Hostname:  n.Node,
			OS:        "Proxmox VE",
			OSVersion: ver.Data.Version,
			MgmtIP:    nodeIP[n.Node],
			Status:    model.StatusDown,
			Source:    Kind,
		}
		if n.Status == "online" {
			dev.Status = model.StatusUp
		}
		snap.Devices = append(snap.Devices, dev)
		snap.Usage = append(snap.Usage, n.usage(key, n.Status == "online", false))
		if b, ok := raw[NetworkFile(n.Node)]; ok {
			var net Network
			if err := json.Unmarshal(b, &net); err != nil {
				return nil, fmt.Errorf("proxmox %s: %w", NetworkFile(n.Node), err)
			}
			parseNetwork(snap, key, net.Data)
		} else if n.Status == "online" {
			snap.Warnf("node %s: network not read", n.Node)
		}
		read, err := parseHealth(snap, key, n.Node, raw, jobs, notBacked)
		if err != nil {
			return nil, err
		}
		if read {
			snap.HealthRead = append(snap.HealthRead, key)
			healthNodes = append(healthNodes, n.Node)
			var st Storage
			if err := decode(raw, StorageFile(n.Node), &st); err != nil {
				return nil, err
			}
			stores[n.Node] = map[string]wireStorage{}
			for _, s := range st.Data {
				stores[n.Node][s.Storage] = s
			}
			if err := parseHistory(snap, key, n.Node, raw, stores[n.Node]); err != nil {
				return nil, err
			}
		}
	}

	for _, r := range res.Data {
		if (r.Type != "qemu" && r.Type != "lxc") || r.Template != 0 {
			continue
		}
		g := model.Device{
			Key:       fmt.Sprintf("%s:%d", r.Type, r.VMID),
			Kind:      model.KindOther,
			Name:      r.Name,
			ParentKey: nodeKey(r.Node),
			GuestKind: model.GuestVM,
			GuestID:   strconv.Itoa(r.VMID),
			Status:    guestStatus(r.Status),
			Source:    Kind,
		}
		if r.Type == "lxc" {
			g.GuestKind = model.GuestLXC
			g.Install = installOf(r.Tags)
		}
		if b, ok := raw[GuestConfigFile(r.Node, r.Type, r.VMID)]; ok {
			var cfg GuestConfig
			if err := json.Unmarshal(b, &cfg); err != nil {
				return nil, fmt.Errorf("proxmox %s: %w", GuestConfigFile(r.Node, r.Type, r.VMID), err)
			}
			if cfg.Data.Template != 0 {
				continue
			}
			if cfg.Data.Hostname != "" {
				g.Hostname = cfg.Data.Hostname
			}
			parseGuestNets(snap, g.Key, r.Type, cfg.Data.Nets)
			if err := guestConfigFile(snap, g.Key, r.Type, b); err != nil {
				return nil, guestConfigErr(GuestConfigFile(r.Node, r.Type, r.VMID), err)
			}
			for _, h := range cfg.Data.Hints {
				scheme, port, _ := strings.Cut(h, ":")
				n, _ := strconv.Atoi(port)
				snap.Services = append(snap.Services, model.Service{DeviceKey: g.Key, Port: n, Protocol: scheme, Source: Kind})
			}
			if st, ok := stores[r.Node]; ok {
				if err := parseGuestDisks(snap, g.Key, r, cfg.Data, raw, st); err != nil {
					return nil, err
				}
			}
		}
		if err := parseGuestIPs(snap, g.Key, raw, r.Node, r.Type, r.VMID); err != nil {
			return nil, err
		}
		snap.Guests = append(snap.Guests, g)
		snap.Usage = append(snap.Usage, r.usage(g.Key, r.Status == "running", true))
	}
	// Backups (M18) and updates (M19) are read with health: the node's tasks came with it.
	for _, node := range healthNodes {
		if err := parseBackups(snap, nodeKey(node), node, raw, jobs, nbSet, nbRead); err != nil {
			return nil, err
		}
		if err := parseUpdates(snap, nodeKey(node), node, ver.Data.Version, raw); err != nil {
			return nil, err
		}
	}
	if m, ok := raw["_missing.txt"]; ok {
		for _, l := range strings.Split(strings.TrimSpace(string(m)), "\n") {
			snap.Warnf("guest config not read: %s", l)
		}
	}
	if m, ok := raw["_health_missing.txt"]; ok {
		for _, l := range strings.Split(strings.TrimSpace(string(m)), "\n") {
			snap.Warnf("health not read: %s", l)
		}
	}
	snap.Sort()
	return snap, nil
}

func decode(raw collector.Raw, file string, v any) error {
	b, ok := raw[file]
	if !ok {
		return fmt.Errorf("proxmox: %s missing", file)
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("proxmox %s: %w", file, err)
	}
	return nil
}

func nodeKey(n string) string { return "node:" + n }

func parseNetwork(snap *collector.Snapshot, key string, ifs []wireIface) {
	bondOf := map[string]string{}
	bridgeOf := map[string]string{}
	for _, i := range ifs {
		switch i.Type {
		case "bond":
			for _, s := range strings.Fields(i.Slaves) {
				bondOf[s] = i.Iface
			}
		case "bridge", "OVSBridge":
			for _, p := range strings.Fields(i.BridgePorts) {
				bridgeOf[p] = i.Iface
			}
		}
	}
	for _, i := range ifs {
		x := model.Interface{
			DeviceKey:  key,
			Name:       i.Iface,
			OperUp:     i.Active == 1,
			BondParent: bondOf[i.Iface],
			Bridge:     bridgeOf[i.Iface],
			Source:     Kind,
		}
		switch i.Type {
		case "eth":
			x.Kind = model.IfEthernet
		case "bond", "OVSBond":
			x.Kind = model.IfBond
		case "bridge", "OVSBridge":
			x.Kind = model.IfBridge
		case "vlan", "OVSIntPort":
			x.Kind = model.IfVLAN
		default:
			x.Kind = model.IfVirtual
		}
		if i.VLANID != "" {
			x.NativeVLAN, _ = strconv.Atoi(i.VLANID)
		}
		for _, a := range i.AltNames {
			// systemd's MAC-based name (enx + 12 hex digits) is the NIC's
			// permanent MAC; the API has no other MAC field.
			if strings.HasPrefix(a, "enx") {
				if m := model.MustMAC(strings.TrimPrefix(a, "enx")); m != "" && x.Kind == model.IfEthernet {
					x.MAC = m
				}
				continue
			}
			x.Aliases = append(x.Aliases, a)
		}
		snap.Interfaces = append(snap.Interfaces, x)
		for _, a := range []string{i.CIDR, i.CIDR6} {
			if p, err := netip.ParsePrefix(a); err == nil {
				snap.Addresses = append(snap.Addresses, model.Address{
					DeviceKey: key, Interface: i.Iface, IP: p.Addr().String(), PrefixLen: p.Bits(), Source: Kind,
				})
			}
		}
		if i.CIDR == "" && i.Address != "" {
			if a := ipOnly(i.Address); a != "" {
				snap.Addresses = append(snap.Addresses, model.Address{DeviceKey: key, Interface: i.Iface, IP: a, Source: Kind})
			}
		}
	}
}

// parseGuestNets reads "netN" lines:
//
//	qemu: virtio=BC:24:11:00:00:01,bridge=vmbr0,firewall=1,tag=40
//	lxc:  name=eth0,bridge=vmbr0,hwaddr=BC:24:11:00:00:02,ip=dhcp,type=veth
func parseGuestNets(snap *collector.Snapshot, key, typ string, nets map[string]string) {
	names := make([]string, 0, len(nets))
	for k := range nets {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, k := range names {
		x := model.Interface{DeviceKey: key, Name: k, Kind: model.IfVirtual, OperUp: true, Source: Kind}
		for _, part := range strings.Split(nets[k], ",") {
			pk, pv, _ := strings.Cut(part, "=")
			switch {
			case pk == "bridge":
				x.Bridge = pv
			case pk == "tag":
				x.NativeVLAN, _ = strconv.Atoi(pv)
			case pk == "name" && typ == "lxc":
				x.Aliases = append(x.Aliases, pv)
			case pk == "link_down" && pv == "1":
				x.OperUp = false
			case (pk == "ip" || pk == "ip6") && typ == "lxc":
				// a static address ("10.0.0.5/24"); "dhcp"/"manual"/"auto" aren't
				if p, err := netip.ParsePrefix(pv); err == nil {
					snap.Addresses = append(snap.Addresses, model.Address{DeviceKey: key, Interface: k,
						IP: p.Addr().String(), PrefixLen: p.Bits(), Source: Kind})
				}
			case pk == "hwaddr" || pk == "macaddr" || typ == "qemu":
				if m := model.MustMAC(pv); m != "" && x.MAC == "" {
					x.MAC = m
				}
			}
		}
		snap.Interfaces = append(snap.Interfaces, x)
	}
}

// agentEnabled reports whether a qemu config's "agent" option is on
// ("1", "enabled=1,…", or a bare "1,fstrim_cloned_disks=1").
func agentEnabled(cfgJSON []byte) bool {
	var cfg GuestConfig
	if json.Unmarshal(cfgJSON, &cfg) != nil {
		return false
	}
	return agentOn(cfg.Data.Agent)
}

func agentOn(option string) bool {
	for _, part := range strings.Split(option, ",") {
		k, v, ok := strings.Cut(part, "=")
		if (!ok && k == "1") || (k == "enabled" && v == "1") {
			return true
		}
	}
	return false
}

// parseGuestIPs adds the addresses a running guest reports (lxc/interfaces or
// the QEMU agent). Each is put on the guest NIC with the same MAC (net0), else
// on the name the guest uses. Loopback and link-local addresses are skipped.
func parseGuestIPs(snap *collector.Snapshot, key string, raw collector.Raw, node, typ string, vmid int) error {
	var ifs []wireGuestIface
	if b, ok := raw[LXCInterfacesFile(node, vmid)]; ok && typ == "lxc" {
		var x LXCInterfaces
		if err := json.Unmarshal(b, &x); err != nil {
			return fmt.Errorf("proxmox %s: %w", LXCInterfacesFile(node, vmid), err)
		}
		ifs = x.Data
	} else if b, ok := raw[AgentInterfacesFile(node, vmid)]; ok && typ == "qemu" {
		var x AgentInterfaces
		if err := json.Unmarshal(b, &x); err != nil {
			return fmt.Errorf("proxmox %s: %w", AgentInterfacesFile(node, vmid), err)
		}
		ifs = x.Data.Result.List
	}
	byMAC := map[string]string{}
	for _, x := range snap.Interfaces {
		if x.DeviceKey == key && x.MAC != "" {
			byMAC[x.MAC] = x.Name
		}
	}
	for _, i := range ifs {
		name := i.Name
		if n, ok := byMAC[model.MustMAC(i.mac())]; ok {
			name = n
		}
		for _, a := range i.IPs {
			ip, err := netip.ParseAddr(a.IP)
			if err != nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() {
				continue
			}
			snap.Addresses = append(snap.Addresses, model.Address{DeviceKey: key, Interface: name, IP: ip.String(),
				PrefixLen: int(a.Prefix), Source: Kind})
		}
	}
	return nil
}

// reporting says whether Proxmox is describing the lab. While it restarts its
// services (an upgrade) it still answers, with its node not online and guests
// without names or configs. Taken as true, that would empty the node's record
// and file every guest a second time, so the read fails and nothing changes.
// In a cluster one node being offline is ordinary: only no node at all, or a
// guest unnamed and unknown on an online node, is that state.
func reporting(nodes Nodes, res Resources) error {
	online := map[string]bool{}
	for _, n := range nodes.Data {
		if n.Status == "online" {
			online[n.Node] = true
		}
	}
	if len(nodes.Data) > 0 && len(online) == 0 {
		return errors.New("proxmox isn't reporting: no node is online (its services may be restarting)")
	}
	for _, r := range res.Data {
		if (r.Type == "qemu" || r.Type == "lxc") && online[r.Node] && r.Name == "" && guestStatus(r.Status) == model.StatusUnknown {
			return fmt.Errorf("proxmox isn't reporting: %s/%d on %s has no name or state yet (its services may be restarting)", r.Type, r.VMID, r.Node)
		}
	}
	return nil
}

func guestStatus(s string) model.Status {
	switch s {
	case "running":
		return model.StatusUp
	case "stopped":
		return model.StatusDown
	}
	return model.StatusUnknown
}

func ipOnly(s string) string {
	a, err := netip.ParseAddr(strings.TrimSpace(s))
	if err != nil {
		return ""
	}
	return a.String()
}
