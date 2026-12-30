package proxmox

import (
	"cmp"
	"encoding/json"
	"net/netip"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/Bestbow35/rackward/internal/model"
)

// Wire types: only the fields the parser reads (the fixture scrubber
// re-encodes captures through these, dropping everything else).

type envelope[T any] struct {
	Data T `json:"data"`
}

// Version is /version.
type Version = envelope[struct {
	Version string `json:"version"`
	Release string `json:"release,omitempty"`
}]

// ClusterStatus is /cluster/status.
type ClusterStatus = envelope[[]struct {
	Type   string `json:"type"`
	Name   string `json:"name" scrub:"name"`
	IP     string `json:"ip,omitempty"`
	Online int    `json:"online"`
}]

// Nodes is /nodes.
type Nodes = envelope[[]struct {
	Node   string `json:"node" scrub:"name"`
	Status string `json:"status"`
	wireUsage
}]

// Resources is /cluster/resources?type=vm.
type Resources = envelope[[]wireResource]

type wireResource struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Node     string `json:"node" scrub:"name"`
	Name     string `json:"name,omitempty" scrub:"name"`
	VMID     int    `json:"vmid"`
	Status   string `json:"status,omitempty"`
	Template int    `json:"template,omitempty"`
	Tags     string `json:"tags,omitempty" scrub:"label"` // "arr;community-script"
	// Disk and MaxDisk: a container's root disk, used and size. A VM's used is 0: Proxmox can't see inside it.
	Disk    int64 `json:"disk,omitempty"`
	MaxDisk int64 `json:"maxdisk,omitempty"`
	wireUsage
}

// wireUsage is what a node or a guest uses now (decision 0156): CPU as a share of its own cores (0–1), memory in bytes,
// uptime in seconds. A stopped guest has only the sizes.
type wireUsage struct {
	CPU    float64 `json:"cpu,omitempty"`
	MaxCPU float64 `json:"maxcpu,omitempty"`
	Mem    int64   `json:"mem,omitempty"`
	MaxMem int64   `json:"maxmem,omitempty"`
	Uptime int64   `json:"uptime,omitempty"`
}

// usage is the reading of a node, or of a guest as its node sees it.
func (w wireUsage) usage(key string, running, guest bool) model.Usage {
	u := model.Usage{DeviceKey: key, Source: Kind, CPUs: int(w.MaxCPU), MemTotal: w.MaxMem, Outside: guest}
	if running && w.Uptime > 0 {
		u.CPUPct, u.UptimeS = model.F(min(100, w.CPU*100)), float64(w.Uptime)
		if w.Mem > 0 {
			u.MemUsed = &w.Mem
		}
	}
	return u
}

// Network is /nodes/<node>/network.
type Network = envelope[[]wireIface]

type wireIface struct {
	Iface       string   `json:"iface"`
	Type        string   `json:"type"`
	Active      int      `json:"active,omitempty"`
	Address     string   `json:"address,omitempty"`
	CIDR        string   `json:"cidr,omitempty"`
	Address6    string   `json:"address6,omitempty"`
	CIDR6       string   `json:"cidr6,omitempty"`
	Slaves      string   `json:"slaves,omitempty"`
	BondMode    string   `json:"bond_mode,omitempty"`
	BridgePorts string   `json:"bridge_ports,omitempty"`
	VLANRaw     string   `json:"vlan-raw-device,omitempty"`
	VLANID      string   `json:"vlan-id,omitempty"`
	AltNames    []string `json:"altnames,omitempty"`
}

// GuestConfig is /nodes/<node>/{qemu,lxc}/<vmid>/config: the name, the netN
// lines, the guest-agent flag and the port hints found in the notes.
type GuestConfig = envelope[guestConfig]

type guestConfig struct {
	Name     string `scrub:"name"`
	Hostname string `scrub:"host"`
	Template int
	Agent    string                 // qemu: "1" / "enabled=1,fstrim_cloned_disks=1"
	Nets     map[string]string      // net0 → "virtio=…,bridge=vmbr0"
	Volumes  map[string]guestVolume // rootfs, scsi0… → its storage and size
	// Hints are "<scheme>:<port>" pairs from URLs in the notes (description).
	// Only these are kept: the notes are free text (HTML, links, names). On
	// re-encoding (fixtures) they're written back as "<scheme>://guest:<port>".
	Hints []string
}

var netKey = regexp.MustCompile(`^net\d+$`)

// noteURL matches an http(s) URL's scheme, host and optional port.
var noteURL = regexp.MustCompile(`(?i)\b(https?)://(\[[0-9a-f:.]+\]|[^\s/'"<>:?#]+)(?::(\d{1,5}))?`)

// portHints returns "<scheme>:<port>" for each URL in text that names a port
// explicitly, or whose host is an IP address (then the scheme's default port).
// Links to websites ("https://github.com/…") name neither and are ignored.
func portHints(text string) []string {
	seen := map[string]bool{}
	var out []string
	for _, m := range noteURL.FindAllStringSubmatch(text, -1) {
		scheme, host, port := strings.ToLower(m[1]), strings.Trim(m[2], "[]"), m[3]
		if port == "" {
			if _, err := netip.ParseAddr(host); err != nil {
				continue
			}
			port = map[string]string{"http": "80", "https": "443"}[scheme]
		}
		if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
			continue
		}
		h := scheme + ":" + port
		if !seen[h] {
			seen[h] = true
			out = append(out, h)
		}
	}
	sort.Strings(out)
	return out
}

func (g *guestConfig) UnmarshalJSON(b []byte) error {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	g.Nets, g.Volumes = map[string]string{}, map[string]guestVolume{}
	for k, v := range m {
		switch {
		case k == "name":
			_ = json.Unmarshal(v, &g.Name)
		case k == "hostname":
			_ = json.Unmarshal(v, &g.Hostname)
		case k == "template":
			_ = json.Unmarshal(v, &g.Template)
		case k == "agent":
			// a string, or a number in older releases
			if json.Unmarshal(v, &g.Agent) != nil {
				var n int
				if json.Unmarshal(v, &n) == nil {
					g.Agent = strconv.Itoa(n)
				}
			}
		case k == "description":
			var d string
			if json.Unmarshal(v, &d) == nil {
				g.Hints = portHints(d)
			}
		case netKey.MatchString(k):
			var s string
			if json.Unmarshal(v, &s) == nil {
				g.Nets[k] = s
			}
		case volumeKey.MatchString(k):
			var s string
			if json.Unmarshal(v, &s) == nil {
				if vol, ok := parseVolume(s); ok {
					g.Volumes[k] = vol
				}
			}
		}
	}
	return nil
}

func (g guestConfig) MarshalJSON() ([]byte, error) {
	m := map[string]any{}
	if g.Name != "" {
		m["name"] = g.Name
	}
	if g.Hostname != "" {
		m["hostname"] = g.Hostname
	}
	if g.Template != 0 {
		m["template"] = g.Template
	}
	if g.Agent != "" {
		m["agent"] = g.Agent
	}
	if len(g.Hints) > 0 {
		lines := make([]string, 0, len(g.Hints))
		for _, h := range g.Hints {
			scheme, port, _ := strings.Cut(h, ":")
			lines = append(lines, scheme+"://guest:"+port)
		}
		m["description"] = strings.Join(lines, "\n")
	}
	keys := make([]string, 0, len(g.Nets))
	for k := range g.Nets {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		m[k] = g.Nets[k]
	}
	for k, v := range g.Volumes {
		s := v.Store + ":volume"
		if v.Size != "" {
			s += ",size=" + v.Size
		}
		m[k] = s
	}
	return json.Marshal(m)
}

// LXCInterfaces is /nodes/<node>/lxc/<vmid>/interfaces (running containers).
type LXCInterfaces = envelope[[]wireGuestIface]

// AgentInterfaces is /nodes/<node>/qemu/<vmid>/agent/network-get-interfaces
// (needs the QEMU guest agent running inside the VM).
type AgentInterfaces = envelope[struct {
	Result agentList[wireGuestIface] `json:"result"`
}]

// agentList is a guest agent's list, or why there is none. Proxmox passes on
// what the agent in the VM says with a 200, also when that is an error: on
// FreeBSD (OPNsense) it doesn't know every command. What one VM says is never
// a reason to give up the source (issue 49).
type agentList[T any] struct {
	List    []T
	Refused string // the error's class ("CommandNotFound"), or "unreadable"
}

func (l *agentList[T]) UnmarshalJSON(b []byte) error {
	*l = agentList[T]{}
	if json.Unmarshal(b, &l.List) == nil {
		return nil
	}
	l.List = nil
	var no struct {
		Error struct {
			Class string `json:"class"`
		} `json:"error"`
	}
	_ = json.Unmarshal(b, &no) // another shape: unreadable
	l.Refused = cmp.Or(no.Error.Class, "unreadable")
	return nil
}

// MarshalJSON writes it as the agent does, for recordings.
func (l agentList[T]) MarshalJSON() ([]byte, error) {
	if l.Refused != "" {
		return json.Marshal(map[string]any{"error": map[string]string{"class": l.Refused}})
	}
	return json.Marshal(l.List)
}

type wireGuestIface struct {
	Name    string `json:"name"`
	HWAddr  string `json:"hwaddr,omitempty"`           // lxc
	HWAddr2 string `json:"hardware-address,omitempty"` // agent (and lxc, same value)
	IPs     []struct {
		IP     string  `json:"ip-address"`
		Type   string  `json:"ip-address-type,omitempty"`
		Prefix flexInt `json:"prefix"`
	} `json:"ip-addresses,omitempty"`
}

func (w wireGuestIface) mac() string {
	if w.HWAddr != "" {
		return w.HWAddr
	}
	return w.HWAddr2
}

// flexInt decodes 24 or "24" (lxc/interfaces sends strings, the agent numbers).
type flexInt int

func (f *flexInt) UnmarshalJSON(b []byte) error {
	var n int
	if err := json.Unmarshal(b, &n); err == nil {
		*f = flexInt(n)
		return nil
	}
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	n, _ = strconv.Atoi(s)
	*f = flexInt(n)
	return nil
}

// WireType returns a pointer to the wire type for a raw file, or nil if the
// parser doesn't read that file. Used by the fixture scrubber.
func WireType(file string) any {
	switch {
	case file == FileVersion:
		return &Version{}
	case file == FileStatus:
		return &ClusterStatus{}
	case file == FileNodes:
		return &Nodes{}
	case file == FileResources:
		return &Resources{}
	case file == FileBackupJobs:
		return &BackupJobs{}
	case file == FileNotBackedUp:
		return &NotBackedUp{}
	case strings.HasPrefix(file, "nodes/") && strings.HasSuffix(file, "/disks/list.json"):
		return &Disks{}
	case strings.HasPrefix(file, "nodes/") && strings.Contains(file, "/disks/smart/"):
		return &Smart{}
	case strings.HasPrefix(file, "nodes/") && strings.HasSuffix(file, "/disks/zfs.json"):
		return &ZFSList{}
	case strings.HasPrefix(file, "nodes/") && strings.Contains(file, "/disks/zfs/"):
		return &ZFSPool{}
	case strings.HasPrefix(file, "nodes/") && strings.HasSuffix(file, "/storage.json"):
		return &Storage{}
	case strings.HasPrefix(file, "nodes/") && strings.Contains(file, "/rrd/"):
		return &History{}
	case strings.HasPrefix(file, "nodes/") && strings.HasSuffix(file, "/time.json"):
		return &NodeTime{}
	case strings.HasPrefix(file, "nodes/") && strings.HasSuffix(file, "/apt-update.json"):
		return &AptUpdates{}
	case strings.HasPrefix(file, "nodes/") && strings.HasSuffix(file, "/tasks-vzdump.json"):
		return &Tasks{}
	case strings.HasPrefix(file, "nodes/") && strings.Contains(file, "/vzdump-runs/"):
		return &VzdumpRun{}
	case strings.HasPrefix(file, "nodes/") && strings.HasSuffix(file, "/network.json"):
		return &Network{}
	case strings.HasPrefix(file, "nodes/") && strings.HasSuffix(file, "/qemu.json"):
		return &VMList{}
	case strings.HasPrefix(file, "nodes/") && strings.Contains(file, "/qemu/") && strings.HasSuffix(file, "/status.json"):
		return &VMStatus{}
	case strings.HasPrefix(file, "nodes/") && strings.HasSuffix(file, "/config.json"):
		return &GuestConfig{}
	case strings.HasPrefix(file, "nodes/") && strings.HasSuffix(file, "/interfaces.json"):
		return &LXCInterfaces{}
	case strings.HasPrefix(file, "nodes/") && strings.HasSuffix(file, "/agent-interfaces.json"):
		return &AgentInterfaces{}
	case strings.HasPrefix(file, "nodes/") && strings.HasSuffix(file, "/fsinfo.json"):
		return &AgentFS{}
	}
	return nil
}

// --- health (M7) ---

// Disks is /nodes/<node>/disks/list.
type Disks = envelope[[]wireDisk]

type wireDisk struct {
	DevPath string     `json:"devpath"`
	Vendor  string     `json:"vendor,omitempty"`
	Model   string     `json:"model,omitempty"`
	Serial  string     `json:"serial,omitempty" scrub:"serial"`
	Size    int64      `json:"size,omitempty"`
	Type    string     `json:"type,omitempty"` // ssd | hdd | nvme | usb
	Used    string     `json:"used,omitempty"` // zfs_member, LVM, mounted…
	Health  string     `json:"health,omitempty"`
	Wearout flexString `json:"wearout,omitempty"` // endurance left in %, or "N/A"
}

// flexString decodes 98 or "N/A".
type flexString string

func (f *flexString) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) == nil {
		*f = flexString(s)
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(b, &n); err != nil {
		return err
	}
	*f = flexString(n.String())
	return nil
}

func (f flexString) MarshalJSON() ([]byte, error) {
	if n, err := strconv.ParseFloat(string(f), 64); err == nil {
		return json.Marshal(n)
	}
	return json.Marshal(string(f))
}

// Smart is /nodes/<node>/disks/smart?disk=<devpath>.
type Smart = envelope[wireSmart]

type wireSmart struct {
	Health     string `json:"health,omitempty"`
	Type       string `json:"type,omitempty"` // ata | text
	Text       string `json:"text,omitempty"` // SAS / NVMe: smartctl's report (no identifiers in the lines read)
	Attributes []struct {
		ID         string `json:"id"`
		Name       string `json:"name,omitempty"`
		Raw        string `json:"raw"`
		Normalized int    `json:"normalized,omitempty"`
		Threshold  int    `json:"threshold,omitempty"`
	} `json:"attributes,omitempty"`
}

// smartText keeps only the smartctl report lines the parser reads, so a
// re-encoded fixture holds no serials or WWNs from the free text.
func smartText(s string) string {
	var keep []string
	for _, l := range strings.Split(s, "\n") {
		for _, re := range []*regexp.Regexp{reTemp, reDefects, reMediaEr, reHours} {
			if re.MatchString(l) {
				keep = append(keep, l)
				break
			}
		}
	}
	return strings.Join(keep, "\n")
}

func (w *wireSmart) UnmarshalJSON(b []byte) error {
	type plain wireSmart
	var p plain
	if err := json.Unmarshal(b, &p); err != nil {
		return err
	}
	*w = wireSmart(p)
	w.Text = smartText(w.Text)
	return nil
}

// ZFSList is /nodes/<node>/disks/zfs.
type ZFSList = envelope[[]struct {
	Name   string `json:"name"`
	Health string `json:"health"`
	Size   int64  `json:"size"`
	Alloc  int64  `json:"alloc"`
	Free   int64  `json:"free"`
	Frag   int    `json:"frag"`
}]

// ZFSPool is /nodes/<node>/disks/zfs/<pool>.
type ZFSPool = envelope[wireZFSPool]

type wireZFSPool struct {
	Name     string     `json:"name"`
	State    string     `json:"state"`
	Scan     string     `json:"scan,omitempty"`
	Errors   string     `json:"errors,omitempty"`
	Children []wireVdev `json:"children,omitempty"`
}

type wireVdev struct {
	Name     string     // a vdev (mirror-0, raidz2-0, logs): not identifying
	Disk     string     `scrub:"serial"` // a leaf's name: its by-id name, which holds the disk's serial
	State    string     `json:"state"`
	Leaf     int        `json:"leaf"`
	Read     int        `json:"read"`
	Write    int        `json:"write"`
	Cksum    int        `json:"cksum"`
	Children []wireVdev `json:"children,omitempty"`
}

type plainVdev struct {
	Name     string     `json:"name"`
	State    string     `json:"state"`
	Leaf     int        `json:"leaf"`
	Read     int        `json:"read"`
	Write    int        `json:"write"`
	Cksum    int        `json:"cksum"`
	Children []wireVdev `json:"children,omitempty"`
}

// UnmarshalJSON splits "name" into Disk (a leaf) or Name (a vdev), so the
// scrubber maps only disk names.
func (v *wireVdev) UnmarshalJSON(b []byte) error {
	var p plainVdev
	if err := json.Unmarshal(b, &p); err != nil {
		return err
	}
	*v = wireVdev{State: p.State, Leaf: p.Leaf, Read: p.Read, Write: p.Write, Cksum: p.Cksum, Children: p.Children}
	if p.Leaf == 1 {
		v.Disk = p.Name
	} else {
		v.Name = p.Name
	}
	return nil
}

// MarshalJSON writes the API's shape back.
func (v wireVdev) MarshalJSON() ([]byte, error) {
	p := plainVdev{Name: v.Name, State: v.State, Leaf: v.Leaf, Read: v.Read, Write: v.Write, Cksum: v.Cksum, Children: v.Children}
	if v.Leaf == 1 {
		p.Name = v.Disk
	}
	return json.Marshal(p)
}

// Storage is /nodes/<node>/storage.
type Storage = envelope[[]wireStorage]

type wireStorage struct {
	Storage string `json:"storage"`
	Type    string `json:"type"`
	Content string `json:"content,omitempty"`
	Enabled int    `json:"enabled"`
	Active  int    `json:"active"`
	Shared  int    `json:"shared,omitempty"`
	Total   int64  `json:"total"`
	Used    int64  `json:"used"`
	Avail   int64  `json:"avail"`
}

// History is /nodes/<node>/storage/<storage>/rrddata, cut at fetch to the last point of each day (decision 0133).
type History = envelope[[]wireHistory]

type wireHistory struct {
	Time  int64    `json:"time"`
	Used  *float64 `json:"used,omitempty"`
	Total *float64 `json:"total,omitempty"`
}

// NodeTime is /nodes/<node>/time.
type NodeTime = envelope[struct {
	Timezone string `json:"timezone"`
}]

// Tasks is /nodes/<node>/tasks?typefilter=vzdump.
type Tasks = envelope[[]wireTask]

type wireTask struct {
	UPID      string `json:"upid,omitempty" scrub:"name"` // names the node: needed to read the log only
	ID        string `json:"id,omitempty"`                // a one-off backup's VMID ("" = a scheduled job)
	Type      string `json:"type"`
	Status    string `json:"status,omitempty"`
	StartTime int64  `json:"starttime"`
	EndTime   int64  `json:"endtime,omitempty"`
}

// jobEnabled accepts quoted flags from /cluster/backup. Keep invalid strings
// as errors so a malformed value can't silently disable a job in Rackward.
type jobEnabled int

func (e *jobEnabled) UnmarshalJSON(b []byte) error {
	switch string(b) {
	case `"0"`:
		*e = 0
	case `"1"`:
		*e = 1
	default:
		return json.Unmarshal(b, (*int)(e))
	}
	return nil
}

// BackupJobs is /cluster/backup.
type BackupJobs = envelope[[]struct {
	ID       string      `json:"id"`
	Type     string      `json:"type,omitempty"`
	Node     string      `json:"node,omitempty" scrub:"name"`
	Schedule string      `json:"schedule,omitempty"`
	Storage  string      `json:"storage,omitempty"`
	Enabled  *jobEnabled `json:"enabled,omitempty"` // absent = enabled
	NextRun  flexInt     `json:"next-run,omitempty"`
	// What it backs up (M18): every guest (minus exclude), a VMID list, or a pool.
	All     flexInt `json:"all,omitempty"`
	VMID    string  `json:"vmid,omitempty"`
	Exclude string  `json:"exclude,omitempty"`
	Pool    string  `json:"pool,omitempty" scrub:"label"`
	Comment string  `json:"comment,omitempty" scrub:"label"`
}]

// NotBackedUp is /cluster/backup-info/not-backed-up.
type NotBackedUp = envelope[[]struct {
	VMID int    `json:"vmid"`
	Type string `json:"type,omitempty"`
}]
