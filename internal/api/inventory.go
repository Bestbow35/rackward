package api

import (
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// Data is the slice of the store the API reads (and the one thing it writes:
// the map's layout). Discovery data is written only by the scheduler.
type Data interface {
	LoadState(ctx context.Context) (*diff.State, error)
	Events(ctx context.Context, q store.EventQuery) ([]model.Event, error)
	Layout(ctx context.Context) (map[string]store.Position, error)
	EditLayout(ctx context.Context, edit store.LayoutEdit) ([]string, error)
	MapZones(ctx context.Context) ([]store.MapZone, error)
	NoZone(ctx context.Context) ([]string, error)
	MapCards(ctx context.Context) (map[string]store.MapCard, error)
	WiFiGroups(ctx context.Context) ([]store.WiFiGroup, error)
	SaveWiFiGroup(ctx context.Context, g store.WiFiGroup, unpin []string) error
	DeleteWiFiGroup(ctx context.Context, apID string) error
	SetWiFiGroupOut(ctx context.Context, apID, deviceID string, out bool) error
	LastRuns(ctx context.Context) ([]store.Run, error)
}

const dbTimeout = 10 * time.Second

// --- DTOs (the API contract; see internal/api/README.md) ---

// Point is a map position.
type Point struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// GuestCount summarises a host's guests on the map.
type GuestCount struct {
	Total   int `json:"total"`
	Running int `json:"running"`
}

// Node is a device on the topology map.
type Node struct {
	ID     string           `json:"id"`
	Name   string           `json:"name"`
	Kind   model.DeviceKind `json:"kind"`
	Vendor string           `json:"vendor,omitempty"`
	Model  string           `json:"model,omitempty"`
	// ModelName is the resolved product name (faceplate catalog), e.g. for a
	// UniFi code "USPM24P" → "Switch Pro Max 24 PoE".
	ModelName string       `json:"model_name,omitempty"`
	MgmtIP    string       `json:"mgmt_ip,omitempty"`
	Status    model.Status `json:"status"`
	Present   bool         `json:"present"`
	Observed  bool         `json:"observed,omitempty"`
	Source    string       `json:"source"`
	Sources   []string     `json:"sources"`
	Ports     int          `json:"ports"` // physical interfaces known
	Guests    *GuestCount  `json:"guests,omitempty"`
	Health    *HealthBadge `json:"health,omitempty"` // disks, pools, storage, backups (M7)
	Position  *Point       `json:"position"`         // null = not placed yet
	// Anchor: the access point a pinned Wi-Fi device was on when it was put there, or
	// the zone a client that follows its switch was given its place in.
	Anchor string `json:"anchor,omitempty"`
	// Card is how its card looks, when not as usual: its size, what is folded away (decision 0123).
	Card  *store.MapCard `json:"card,omitempty"`
	BMC   *BMCRef        `json:"bmc,omitempty"`    // its iLO / iDRAC (decision 0019)
	BMCOf *BMCHost       `json:"bmc_of,omitempty"` // it is the iLO / iDRAC of this
	// WiFiOnly: on the map only because every Wi-Fi device was asked for.
	WiFiOnly bool    `json:"wifi_only,omitempty"`
	NoData   *NoData `json:"no_data,omitempty"`
	// Net: it is in a private network over the internet too (decision 0178).
	VPN *NodeNet `json:"vpn,omitempty"`
}

// NoData says that what is shown of a device or a cable is old: the source that reports it doesn't answer
// (decision 0115). Its stored status is what that source said last.
type NoData struct {
	Since  time.Time `json:"since"`  // when it was last seen
	Source string    `json:"source"` // the source that doesn't answer
}

// End is one end of a link.
type End struct {
	DeviceID  string `json:"device_id"`
	Interface string `json:"interface"` // "" = port unknown
	Label     string `json:"label"`     // display name, e.g. "Port 25 (SFP+ 1)"
	Bond      string `json:"bond,omitempty"`
	IsBond    bool   `json:"is_bond,omitempty"` // the interface is the aggregate itself
	SpeedMbps int    `json:"speed_mbps,omitempty"`
	// Ports: LLDP heard this cable on a bond, so it is in one of these.
	Ports []string `json:"ports,omitempty"`
	// BondMembers lists the whole group, independently of the opposite end.
	BondMembers []string `json:"bond_members,omitempty"`
}

// LinkDTO is a cable (or a bond-level link) on the map.
type LinkDTO struct {
	AggregateOnly bool             `json:"aggregate_only,omitempty"` // The forwarding table identifies two groups, no physical pairing.
	ID            string           `json:"id"`
	A             End              `json:"a"`
	B             End              `json:"b"`
	Source        model.LinkSource `json:"source"`
	Confidence    int              `json:"confidence"`
	Status        string           `json:"status"`
	SpeedMbps     int              `json:"speed_mbps,omitempty"`
	Evidence      []string         `json:"evidence,omitempty"`
	FirstSeen     time.Time        `json:"first_seen"`
	LastSeen      time.Time        `json:"last_seen"`
	NoData        *NoData          `json:"no_data,omitempty"`
}

// Topology is GET /api/topology.
type Topology struct {
	Nodes []Node    `json:"nodes"`
	Links []LinkDTO `json:"links"`
	// Wireless are the Wi-Fi connections between devices on the map.
	Wireless []WirelessDTO `json:"wireless"`
	// Attached are the USB connections between devices on the map.
	Attached []AttachedDTO `json:"attached"`
	// WiFiMore counts the devices on the map's access points that aren't shown
	// without ?wifi=1.
	WiFiMore  int        `json:"wifi_more"`
	LastCycle *time.Time `json:"last_cycle"`
	// WiFiGroups are the access points' Wi-Fi groups on the map (decision 0059).
	WiFiGroups []WiFiGroupDTO `json:"wifi_groups"`
	// Zones include every direct member, even when ?wifi=1 is off.
	Zones []store.MapZone `json:"zones,omitempty"`
	// ZonePositions lets the map move absent members, and absent clients that followed
	// their switch into a zone. Wi-Fi-only clients follow their AP.
	ZonePositions map[string]ZonePosition `json:"zone_positions,omitempty"`
	// NoZone are the devices set to "No zone" by hand: they don't follow their switch.
	NoZone []string `json:"no_zone,omitempty"`
}

// ZonePosition is the saved place of a device that isn't on the map now.
type ZonePosition struct {
	Point
	// Anchor is the zone it followed its switch into ("" for a member).
	Anchor string `json:"anchor,omitempty"`
}

// DeviceDTO is a device in lists and on the device page.
type DeviceDTO struct {
	ID           string           `json:"id"`
	Name         string           `json:"name"`
	ReportedName string           `json:"reported_name,omitempty"` // its source's name, when the user gave it another
	ReportedKind model.DeviceKind `json:"reported_kind,omitempty"` // its source's kind, when the user chose another (decision 0209)
	Kind         model.DeviceKind `json:"kind"`
	Hostname     string           `json:"hostname,omitempty"`
	Vendor       string           `json:"vendor,omitempty"`
	Model        string           `json:"model,omitempty"`
	ModelCode    string           `json:"model_code,omitempty"`
	ModelName    string           `json:"model_name,omitempty"` // resolved product name, see Node
	Serial       string           `json:"serial,omitempty"`
	OS           string           `json:"os,omitempty"`
	OSVersion    string           `json:"os_version,omitempty"`
	MgmtIP       string           `json:"mgmt_ip,omitempty"`
	MACs         []string         `json:"macs,omitempty"`
	ParentID     string           `json:"parent_id,omitempty"`
	GuestKind    model.GuestKind  `json:"guest_kind,omitempty"`
	GuestID      string           `json:"guest_id,omitempty"`
	Image        string           `json:"image,omitempty"`        // a container's image (M14)
	ImageDigest  string           `json:"image_digest,omitempty"` // its registry digest
	Status       model.Status     `json:"status"`
	Present      bool             `json:"present"`
	Observed     bool             `json:"observed,omitempty"`
	Source       string           `json:"source"`
	Sources      []string         `json:"sources"`
	ManualFields []string         `json:"manual_fields"`
	FirstSeen    time.Time        `json:"first_seen"`
	LastSeen     time.Time        `json:"last_seen"`
	NoData       *NoData          `json:"no_data,omitempty"`
	// FineOff: it may be off (decisions 0141, 0190).
	FineOff bool `json:"fine_off,omitempty"`
	// Usage is what it uses now: processor, memory, since when it runs (decision 0156).
	Usage *UsageDTO `json:"usage,omitempty"`
}

// InterfaceDTO is a port on the device page.
type InterfaceDTO struct {
	Name        string              `json:"name"`
	Label       string              `json:"label,omitempty"`
	Display     string              `json:"display"`
	Aliases     []string            `json:"aliases,omitempty"`
	MAC         string              `json:"mac,omitempty"`
	Kind        model.InterfaceKind `json:"kind,omitempty"`
	PortIndex   int                 `json:"port_index,omitempty"`
	SpeedMbps   int                 `json:"speed_mbps,omitempty"`
	OperUp      bool                `json:"oper_up"`
	PoEWatts    float64             `json:"poe_watts,omitempty"`
	NativeVLAN  int                 `json:"native_vlan,omitempty"`
	TaggedVLANs []int               `json:"tagged_vlans,omitempty"`
	VLANAll     bool                `json:"vlan_all,omitempty"` // passes every VLAN tag (M16)
	BondParent  string              `json:"bond_parent,omitempty"`
	Bridge      string              `json:"bridge,omitempty"`
	DOM         *model.DOM          `json:"dom,omitempty"`
	Source      string              `json:"source"`
}

// AddressDTO is an IP address.
type AddressDTO struct {
	IP        string `json:"ip"`
	PrefixLen int    `json:"prefix_len,omitempty"`
	Interface string `json:"interface,omitempty"`
	VLAN      int    `json:"vlan,omitempty"`
	Source    string `json:"source"`
}

// DeviceLink is a link seen from one device: Local is this device's end.
type DeviceLink struct {
	LinkDTO
	Local      End    `json:"local"`
	Remote     End    `json:"remote"`
	RemoteName string `json:"remote_name"`
}

// DeviceDetail is GET /api/devices/{id}.
type DeviceDetail struct {
	DeviceDTO
	ParentName string          `json:"parent_name,omitempty"`
	Interfaces []InterfaceDTO  `json:"interfaces"`
	NASPorts   []model.NASPort `json:"nas_ports,omitempty"`
	Addresses  []AddressDTO    `json:"addresses"`
	Links      []DeviceLink    `json:"links"`
	Guests     []DeviceDTO     `json:"guests"`
	Events     []EventDTO      `json:"events"`
	// Services on this device and, for a host, on its guests (M5).
	Services []ServiceDTO `json:"services"`
	// ChecksOff: services.checks is false in the config (M30).
	ChecksOff bool `json:"checks_off,omitempty"`
	// Unchecked: this is a running container without a service, and why (0125).
	Unchecked *UncheckedDTO `json:"unchecked,omitempty"`
	// AddedPorts were added by hand and have no service (yet).
	AddedPorts []AddedPortDTO `json:"added_ports,omitempty"`
	CanAddPort bool           `json:"can_add_port,omitempty"`
	// Place is where the device is: its rack and units, its floor (M31: the
	// MCP device tool; the same lookup as the inventory export).
	Place *DevicePlace `json:"place,omitempty"`
	// Health is the device's disks, pools, storage and backups (M7), worst first.
	Health      []HealthDTO  `json:"health"`
	HealthBadge *HealthBadge `json:"health_badge,omitempty"`
	BMC         *BMCRef      `json:"bmc,omitempty"`
	BMCOf       *BMCHost     `json:"bmc_of,omitempty"`
	// Shares are a NAS's shared folders or datasets (decision 0194).
	Shares []FolderDTO `json:"shares,omitempty"`
	// Volumes are the volumes, arrays and pools those are on, with their sizes.
	Volumes []FolderDTO `json:"volumes,omitempty"`
	// Wireless is the access point this device is on, or, for an access
	// point, every device on it.
	Wireless []WirelessDTO `json:"wireless"`
	// Attached is what this device is plugged into over USB, and what is
	// plugged into it.
	Attached []AttachedDTO `json:"attached"`
}

// DevicePlace is a device's rack (and units) and floor.
type DevicePlace struct {
	Rack  string `json:"rack,omitempty"`
	Floor string `json:"floor,omitempty"`
}

// EventDTO is an event.
type EventDTO struct {
	ID       int64           `json:"id"`
	TS       time.Time       `json:"ts"`
	Kind     model.EventKind `json:"kind"`
	DeviceID string          `json:"device_id,omitempty"`
	LinkID   string          `json:"link_id,omitempty"`
	Summary  string          `json:"summary"`
	Before   map[string]any  `json:"before,omitempty"`
	After    map[string]any  `json:"after,omitempty"`
}

func eventDTOs(evs []model.Event) []EventDTO {
	out := make([]EventDTO, 0, len(evs))
	for _, e := range evs {
		out = append(out, EventDTO{ID: e.ID, TS: e.TS, Kind: e.Kind, DeviceID: e.DeviceID, LinkID: e.LinkID,
			Summary: e.Summary, Before: e.Before, After: e.After})
	}
	return out
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

func deviceDTO(d *diff.Device) DeviceDTO {
	status := d.Status
	if status == "" {
		status = model.StatusUnknown
	}
	reported := ""
	if d.Renamed() {
		reported = d.ReportedName
	}
	var reportedKind model.DeviceKind
	if d.Retyped() {
		reportedKind = d.ReportedKind
	}
	return DeviceDTO{ID: d.ID, Name: displayName(d), ReportedName: reported, ReportedKind: reportedKind, Kind: d.Kind, Hostname: d.Hostname, Vendor: d.Vendor,
		Model: d.Model, ModelCode: d.ModelCode, Serial: d.Serial, OS: d.OS, OSVersion: d.OSVersion, MgmtIP: d.MgmtIP,
		MACs: d.MACs, ParentID: d.ParentID, GuestKind: d.GuestKind, GuestID: d.GuestID, Image: d.Image,
		ImageDigest: d.ImageDigest, Status: status,
		Present: d.Present, Observed: d.Observed, Source: d.Source, Sources: nonNil(d.Sources),
		ManualFields: nonNil(d.ManualFields), FirstSeen: d.FirstSeen, LastSeen: d.LastSeen}
}

func interfaceDTO(x *model.Interface) InterfaceDTO {
	return InterfaceDTO{Name: x.Name, Label: x.Label, Display: x.Display(),
		Aliases: x.Aliases, MAC: x.MAC, Kind: x.Kind, PortIndex: x.PortIndex, SpeedMbps: x.SpeedMbps, OperUp: x.OperUp,
		PoEWatts: x.PoEWatts, NativeVLAN: x.NativeVLAN, TaggedVLANs: x.TaggedVLANs, VLANAll: x.VLANAll, BondParent: x.BondParent,
		Bridge: x.Bridge, DOM: x.DOM, Source: x.Source}
}

func displayName(d *diff.Device) string {
	for _, s := range []string{d.Name, d.Hostname, d.MgmtIP} {
		if s != "" {
			return s
		}
	}
	if len(d.MACs) > 0 {
		return d.MACs[0]
	}
	return d.ID
}

// index is a loaded state with lookups.
type index struct {
	st      *diff.State
	devices map[string]*diff.Device
	ifaces  map[string]*model.Interface   // "<device>/<name>"
	byDev   map[string][]*model.Interface // device → interfaces
	guests  map[string][]*diff.Device     // host → guests
	silent  map[string]time.Time          // source that doesn't answer → since when (store.Run.SilentFrom)
	usage   map[string]diff.UsageState    // what each machine uses now (decision 0156)

	managementLabels map[string]string // controller → dedicated socket, for a single known cable
}

func newIndex(st *diff.State) *index {
	ix := &index{st: st, devices: map[string]*diff.Device{}, ifaces: map[string]*model.Interface{},
		byDev: map[string][]*model.Interface{}, guests: map[string][]*diff.Device{}, usage: st.UsageByDevice()}
	for i := range st.Devices {
		d := &st.Devices[i]
		ix.devices[d.ID] = d
	}
	for i := range st.Devices {
		d := &st.Devices[i]
		if d.IsGuest() && d.ParentID != "" {
			ix.guests[d.ParentID] = append(ix.guests[d.ParentID], d)
		}
	}
	for i := range st.Interfaces {
		x := &st.Interfaces[i]
		ix.byDev[x.DeviceID] = append(ix.byDev[x.DeviceID], x)
		if x.Name != "" {
			ix.ifaces[x.DeviceID+"/"+x.Name] = x
		}
	}
	return ix
}

// noData is set for what only silent sources would tell more about: last seen before one of them stopped answering.
func (ix *index) noData(sources []string, seen time.Time) *NoData {
	var out *NoData
	for _, src := range sources {
		if from, ok := ix.silent[src]; ok && seen.Before(from) && (out == nil || src < out.Source) {
			out = &NoData{Since: seen, Source: src}
		}
	}
	return out
}

// deviceDTO is deviceDTO with what the index knows about the device's sources.
func (ix *index) deviceDTO(d *diff.Device) DeviceDTO {
	out := deviceDTO(d)
	if d.Present && d.Source != "manual" {
		out.NoData = ix.noData(d.Sources, d.LastSeen)
	}
	out.FineOff = ix.st.FineOff[d.ID]
	if u, ok := ix.usage[d.ID]; ok && d.Present {
		out.Usage = usageDTO(&u)
	}
	return out
}

// portsTell says whether a device's source reports its ports' link state: at least one of them is up.
func (ix *index) portsTell(id string) bool {
	return slices.ContainsFunc(ix.byDev[id], func(x *model.Interface) bool {
		return x.Source != model.SourceNASPort && x.Kind.IsPhysical() && x.OperUp
	})
}

// dark says that a port has no link: known from discovery, down, on a device that does report link state.
func (ix *index) dark(e model.Endpoint) bool {
	d, x := ix.devices[e.DeviceID], ix.ifaces[e.DeviceID+"/"+e.Interface]
	return d != nil && d.Present && d.Source != "manual" && x != nil && x.Source != model.SourceNASPort &&
		x.Kind.IsPhysical() && !x.OperUp && ix.portsTell(d.ID)
}

// speed of one end: the port's speed, or for a bond the sum of its members.
func (ix *index) speed(e model.Endpoint) int {
	if e.Interface == "" {
		return 0
	}
	x := ix.ifaces[e.DeviceID+"/"+e.Interface]
	if x != nil && x.SpeedMbps > 0 && x.Kind != model.IfBond {
		return x.SpeedMbps
	}
	sum := 0
	for _, m := range ix.byDev[e.DeviceID] {
		if m.BondParent == e.Interface && m.OperUp {
			sum += m.SpeedMbps
		}
	}
	if sum == 0 && x != nil {
		return x.SpeedMbps
	}
	return sum
}

func (ix *index) end(e model.Endpoint) End {
	out := End{DeviceID: e.DeviceID, Interface: e.Interface, Bond: e.Bond, SpeedMbps: ix.speed(e), Label: e.Interface}
	if x := ix.ifaces[e.DeviceID+"/"+e.Interface]; x != nil {
		out.Label = x.Display()
		out.IsBond = x.Kind == model.IfBond
	} else if e.Interface == "" {
		out.Label = ix.managementLabels[e.DeviceID]
	}
	// Empty when the port isn't known (a client seen in a MAC table, a cable
	// added by hand without a port): the UI says so in words.
	return out
}

// members are the names of the ports in a bond, nil when the end is no bond.
func (ix *index) members(e model.Endpoint, labels bool) []string {
	if e.Interface == "" {
		return nil
	}
	var ms []*model.Interface
	for _, m := range ix.byDev[e.DeviceID] {
		if m.BondParent == e.Interface {
			ms = append(ms, m)
		}
	}
	slices.SortStableFunc(ms, func(x, y *model.Interface) int { return cmp.Compare(x.PortIndex, y.PortIndex) })
	var out []string
	for _, m := range ms {
		name := m.Name
		if labels && m.Source == "synology" && m.Label != "" {
			name = m.Label // DSM's printed LAN number, e.g. LAN 1 for eth0.
		}
		out = append(out, name)
	}
	return out
}

func (ix *index) link(l *diff.Link) LinkDTO {
	a, b := ix.end(l.A), ix.end(l.B)
	if l.Source == model.LinkLLDP {
		a.Ports, b.Ports = ix.members(l.A, false), ix.members(l.B, false)
	}
	speed := a.SpeedMbps
	if b.SpeedMbps > 0 && (speed == 0 || b.SpeedMbps < speed) {
		speed = b.SpeedMbps // the slower end sets the link speed
	}
	if l.SpeedMbps > 0 && (speed == 0 || l.Source == model.LinkManual) {
		speed = l.SpeedMbps
	}
	out := LinkDTO{ID: l.ID, A: a, B: b, Source: l.Source, Confidence: l.Confidence, Status: l.Status,
		SpeedMbps: speed, Evidence: l.Evidence, FirstSeen: l.FirstSeen, LastSeen: l.LastSeen}
	if l.Source == model.LinkFDB && a.IsBond && b.IsBond {
		x, y := ix.ifaces[a.DeviceID+"/"+a.Interface], ix.ifaces[b.DeviceID+"/"+b.Interface]
		out.AggregateOnly = x.Source == "unifi" && y.Source == "synology" || x.Source == "synology" && y.Source == "unifi"
		if out.AggregateOnly {
			out.A.BondMembers, out.B.BondMembers = ix.members(l.A, true), ix.members(l.B, true)
		}
	}
	if l.Status == "up" {
		if l.Source != model.LinkManual {
			out.NoData = ix.noData(l.Sources, l.LastSeen)
		} else if ix.dark(l.A) || ix.dark(l.B) {
			out.Status = "down" // nothing discovers a cable added by hand: its ports say it (decision 0115)
		}
	}
	return out
}

// deviceLinks are a device's links, each seen from that device.
func (ix *index) deviceLinks(id string) []DeviceLink {
	out := []DeviceLink{}
	for i := range ix.st.Links {
		l := &ix.st.Links[i]
		if l.A.DeviceID != id && l.B.DeviceID != id {
			continue
		}
		dto := ix.link(l)
		dl := DeviceLink{LinkDTO: dto, Local: dto.A, Remote: dto.B}
		if l.A.DeviceID != id {
			dl.Local, dl.Remote = dto.B, dto.A
		}
		if far := ix.devices[dl.Remote.DeviceID]; far != nil {
			dl.RemoteName = displayName(far)
		}
		out = append(out, dl)
	}
	return out
}

// onMap decides which devices the topology shows (decision 0009): every
// non-guest device except clients, plus clients that have a cable. Guests
// are counted on their host's node.
func onMap(d *diff.Device, linked bool) bool {
	if d.IsGuest() {
		return false
	}
	if d.Kind == model.KindClient {
		return linked
	}
	return d.Present || linked
}

// --- handlers ---

func (s *server) load(w http.ResponseWriter, r *http.Request) (*index, context.Context, context.CancelFunc, bool) {
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	st, err := s.data.LoadState(ctx)
	if err != nil {
		cancel()
		s.log.Error("api: load state", "err", err)
		writeError(w, http.StatusInternalServerError, "could not read the inventory")
		return nil, nil, nil, false
	}
	ix := newIndex(st)
	s.readSilent(ctx, ix)
	s.namePorts(ctx, ix)
	return ix, ctx, cancel, true
}

// readSilent notes the sources that don't answer (decision 0115). Without them the inventory is shown as stored.
func (s *server) readSilent(ctx context.Context, ix *index) {
	runs, err := s.data.LastRuns(ctx)
	if err != nil {
		s.log.Warn("api: last runs", "err", err)
		return
	}
	ix.silent = map[string]time.Time{}
	for _, r := range runs {
		if !r.SilentFrom.IsZero() {
			ix.silent[r.Collector] = r.SilentFrom
		}
	}
}

func (s *server) topology(w http.ResponseWriter, r *http.Request) {
	ix, ctx, cancel, ok := s.load(w, r)
	if !ok {
		return
	}
	defer cancel()
	// ?wifi=1: also every device on one of the map's access points (decision 0045).
	out, err := s.buildTopology(ctx, ix, r.URL.Query().Get("wifi") == "1")
	if err != nil {
		s.log.Error("api: load layout", "err", err)
		writeError(w, http.StatusInternalServerError, "could not read the map layout")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// mapDevices splits the devices on the map: cabled are there by the usual rule;
// onAir are there only because their access point (cabled) puts them there,
// shown when every Wi-Fi device is asked for (decision 0045).
func (ix *index) mapDevices() (cabled, onAir map[string]bool) {
	linked := map[string]bool{}
	for i := range ix.st.Links {
		l := &ix.st.Links[i]
		linked[l.A.DeviceID], linked[l.B.DeviceID] = true, true
	}
	// What someone joined by hand is meant to be on the map (decision 0136).
	for _, m := range ix.st.ManualWiFi {
		linked[m.DeviceID], linked[m.APID] = true, true
	}
	// So is a machine with something on USB; neither end that is gone comes back for it.
	for _, a := range ix.attached(func(string, string) bool { return true }) {
		if ix.devices[a.HostID].Present && ix.devices[a.DeviceID].Present {
			linked[a.HostID], linked[a.DeviceID] = true, true
		}
	}
	cabled = map[string]bool{}
	for i := range ix.st.Devices {
		if d := &ix.st.Devices[i]; onMap(d, linked[d.ID]) {
			cabled[d.ID] = true
		}
	}
	onAir = map[string]bool{}
	for _, a := range ix.st.Associations() {
		if d := ix.devices[a.Client.DeviceID]; d != nil && d.Present && !d.IsGuest() && !cabled[d.ID] && cabled[a.APID] {
			onAir[d.ID] = true
		}
	}
	return cabled, onAir
}

// buildTopology is the map: what GET /api/topology answers and the showcase
// map image draws (M25).
func (s *server) buildTopology(ctx context.Context, ix *index, allWiFi bool) (Topology, error) {
	layout, err := s.data.Layout(ctx)
	if err != nil {
		return Topology{}, err
	}
	cards, err := s.data.MapCards(ctx)
	if err != nil {
		return Topology{}, err
	}
	groups, err := s.data.WiFiGroups(ctx)
	if err != nil {
		return Topology{}, err
	}
	out := Topology{Nodes: []Node{}, Links: []LinkDTO{}, WiFiGroups: wifiGroupDTOs(groups)}
	nets := nodeNets(ix.st)
	shown := map[string]bool{}
	badges := healthBadges(ix.st)
	bmcHosts, bmcCtls := s.bmcIndex(ctx, ix)
	s.managementPort(ctx, ix, bmcHosts, bmcCtls, "", nil)
	cabled, onAir := ix.mapDevices()
	out.WiFiMore = len(onAir)
	for i := range ix.st.Devices {
		d := &ix.st.Devices[i]
		if !cabled[d.ID] && (!allWiFi || !onAir[d.ID]) {
			continue
		}
		shown[d.ID] = true
		dto := ix.deviceDTO(d)
		n := Node{ID: d.ID, Name: dto.Name, Kind: d.Kind, Vendor: d.Vendor, Model: d.Model, ModelName: s.modelName(ctx, d), MgmtIP: d.MgmtIP,
			Status: dto.Status, Present: d.Present, Observed: d.Observed, Source: d.Source, Sources: dto.Sources, NoData: dto.NoData}
		for _, x := range ix.byDev[d.ID] {
			if x.Kind.IsPhysical() {
				n.Ports++
			}
		}
		if gs := ix.guests[d.ID]; len(gs) > 0 {
			n.Guests = &GuestCount{}
			for _, g := range gs {
				if !g.Present {
					continue
				}
				n.Guests.Total++
				if g.Status == model.StatusUp {
					n.Guests.Running++
				}
			}
		}
		n.Health = badges[d.ID]
		n.BMC, n.BMCOf = bmcHosts[d.ID], bmcCtls[d.ID]
		n.VPN = nets[d.ID]
		n.WiFiOnly = !cabled[d.ID]
		if p, ok := layout[d.ID]; ok {
			n.Position = &Point{X: p.X, Y: p.Y}
			n.Anchor = p.Anchor
		}
		if c, ok := cards[d.ID]; ok {
			c.DeviceID = "" // it is the node's
			n.Card = &c
		}
		out.Nodes = append(out.Nodes, n)
	}
	out.Zones, err = s.data.MapZones(ctx)
	if err != nil {
		return Topology{}, err
	}
	out.NoZone, err = s.data.NoZone(ctx)
	if err != nil {
		return Topology{}, err
	}
	away := func(id, anchor string) {
		p, ok := layout[id]
		if !ok || shown[id] || onAir[id] {
			return
		}
		if out.ZonePositions == nil {
			out.ZonePositions = map[string]ZonePosition{}
		}
		out.ZonePositions[id] = ZonePosition{Point: Point{X: p.X, Y: p.Y}, Anchor: anchor}
	}
	follow := map[string]bool{}
	for _, z := range out.Zones {
		follow[z.ID] = z.Follow
	}
	for id, p := range layout {
		if follow[p.Anchor] {
			away(id, p.Anchor)
		}
	}
	for _, z := range out.Zones {
		for _, id := range z.Members {
			away(id, "")
		}
	}
	for i := range ix.st.Links {
		l := &ix.st.Links[i]
		if shown[l.A.DeviceID] && shown[l.B.DeviceID] {
			out.Links = append(out.Links, ix.link(l))
		}
	}
	out.Wireless = ix.wireless(func(ap, d string) bool { return shown[ap] && shown[d] })
	out.Attached = ix.attached(func(host, d string) bool { return shown[host] && shown[d] })
	if runs, err := s.data.LastRuns(ctx); err == nil {
		for _, r := range runs {
			if out.LastCycle == nil || r.Started.After(*out.LastCycle) {
				t := r.Started
				out.LastCycle = &t
			}
		}
	}
	return out, nil
}

func (s *server) devices(w http.ResponseWriter, r *http.Request) {
	ix, _, cancel, ok := s.load(w, r)
	if !ok {
		return
	}
	defer cancel()
	out := s.filterDevices(r, ix)
	writeJSON(w, http.StatusOK, map[string]any{"devices": out})
}

// filterDevices is GET /api/devices' list: the query's filters (kind, q,
// present, guests), sorted by name. The inventory export (M30) uses it too,
// so an export holds what the list shows.
func (s *server) filterDevices(r *http.Request, ix *index) []DeviceDTO {
	q := r.URL.Query()
	kinds := splitList(q.Get("kind"))
	text := strings.ToLower(strings.TrimSpace(q.Get("q")))
	present := q.Get("present")
	guests := q.Get("guests") != "false"
	out := []DeviceDTO{}
	for i := range ix.st.Devices {
		d := &ix.st.Devices[i]
		if len(kinds) > 0 && !slices.Contains(kinds, string(d.Kind)) {
			continue
		}
		if (present == "true" && !d.Present) || (present == "false" && d.Present) || (!guests && d.IsGuest()) {
			continue
		}
		dto := ix.deviceDTO(d)
		dto.ModelName = s.modelName(r.Context(), d)
		if text != "" && !matches(text, dto) {
			continue
		}
		out = append(out, dto)
	}
	slices.SortFunc(out, func(a, b DeviceDTO) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return out
}

func matches(text string, d DeviceDTO) bool {
	for _, s := range append([]string{d.Name, d.ReportedName, d.Hostname, d.MgmtIP, d.Model, d.Vendor, d.Serial}, d.MACs...) {
		if strings.Contains(strings.ToLower(s), text) {
			return true
		}
	}
	return false
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func (s *server) device(w http.ResponseWriter, r *http.Request) {
	ix, ctx, cancel, ok := s.load(w, r)
	if !ok {
		return
	}
	defer cancel()
	d := ix.devices[r.PathValue("id")]
	if d == nil {
		writeError(w, http.StatusNotFound, "no such device")
		return
	}
	out := DeviceDetail{DeviceDTO: ix.deviceDTO(d), Interfaces: []InterfaceDTO{}, Addresses: []AddressDTO{},
		NASPorts: ix.st.NASPorts[d.ID],
		Links:    []DeviceLink{}, Guests: []DeviceDTO{}, Events: []EventDTO{}, Services: []ServiceDTO{}, Health: []HealthDTO{},
		ChecksOff: s.checksOff, CanAddPort: s.canAddPort() && d.Present}
	if places, err := s.exportPlaces(ctx); err != nil {
		s.log.Warn("api: device place", "err", err)
	} else if rk, fl := places.rack[d.ID], places.floor[d.ID]; rk != "" || fl != "" {
		out.Place = &DevicePlace{Rack: rk, Floor: fl}
	}
	for i := range ix.st.Health {
		if h := &ix.st.Health[i]; h.DeviceID == d.ID {
			out.Health = append(out.Health, healthDTO(ix, h))
		}
	}
	sortHealth(out.Health)
	out.Shares, out.Volumes = s.shares(ctx, d.ID)
	out.HealthBadge = healthBadges(ix.st)[d.ID]
	out.ModelName = s.modelName(ctx, d)
	bmcHosts, bmcCtls := s.bmcIndex(ctx, ix)
	s.managementPort(ctx, ix, bmcHosts, bmcCtls, d.ID, nil)
	out.BMC, out.BMCOf = bmcHosts[d.ID], bmcCtls[d.ID]
	if p := ix.devices[d.ParentID]; p != nil {
		out.ParentName = displayName(p)
	}
	ifs := slices.Clone(ix.byDev[d.ID])
	slices.SortStableFunc(ifs, func(a, b *model.Interface) int {
		if a.PortIndex != b.PortIndex {
			switch {
			case a.PortIndex == 0:
				return 1
			case b.PortIndex == 0:
				return -1
			}
			return a.PortIndex - b.PortIndex
		}
		return strings.Compare(a.Name, b.Name)
	})
	for _, x := range ifs {
		out.Interfaces = append(out.Interfaces, interfaceDTO(x))
	}
	for _, a := range ix.st.Addresses {
		if a.DeviceID == d.ID {
			out.Addresses = append(out.Addresses, AddressDTO{IP: a.IP, PrefixLen: a.PrefixLen, Interface: a.Interface,
				VLAN: a.VLAN, Source: a.Source})
		}
	}
	out.Links = append(out.Links, ix.deviceLinks(d.ID)...)
	out.Wireless = ix.wireless(func(ap, dev string) bool { return ap == d.ID || dev == d.ID })
	out.Attached = ix.attached(func(host, dev string) bool { return host == d.ID || dev == d.ID })
	for _, g := range ix.guests[d.ID] {
		out.Guests = append(out.Guests, ix.deviceDTO(g))
	}
	slices.SortFunc(out.Guests, func(a, b DeviceDTO) int { return strings.Compare(a.GuestID, b.GuestID) })
	evs, err := s.data.Events(ctx, store.EventQuery{DeviceID: d.ID, Limit: 25})
	if err == nil {
		out.Events = eventDTOs(evs)
	}
	if sd, ok := s.data.(ServiceData); ok {
		if list, err := s.serviceDTOs(ctx, sd, "24h", ""); err == nil {
			mine := map[string]bool{d.ID: true}
			for _, g := range ix.guests[d.ID] {
				mine[g.ID] = true
			}
			for _, v := range list {
				if mine[v.DeviceID] {
					out.Services = append(out.Services, v)
				}
			}
		}
		list, added, err := s.uncheckedNow(ctx, sd, ix.st, d.ID)
		if err != nil {
			s.log.Warn("api: containers without a service", "err", err)
		}
		out.AddedPorts = added
		if i := slices.IndexFunc(list, func(u UncheckedDTO) bool { return u.DeviceID == d.ID }); i >= 0 {
			out.Unchecked = &list[i]
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) events(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	eq := store.EventQuery{DeviceID: q.Get("device"), Kinds: splitList(q.Get("kind")), Limit: 100}
	for name, dst := range map[string]*int64{"before": &eq.BeforeID, "after": &eq.AfterID} {
		if v := q.Get(name); v != "" {
			n, err := strconv.ParseInt(v, 10, 64)
			if err != nil || n < 0 {
				writeError(w, http.StatusBadRequest, name+" must be an event id")
				return
			}
			*dst = n
		}
	}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 1000 {
			writeError(w, http.StatusBadRequest, "limit must be 1–1000")
			return
		}
		eq.Limit = n
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	evs, err := s.data.Events(ctx, eq)
	if err != nil {
		s.log.Error("api: events", "err", err)
		writeError(w, http.StatusInternalServerError, "could not read events")
		return
	}
	out := map[string]any{"events": eventDTOs(evs)}
	if n := len(evs); n > 0 && n == eq.Limit { // maybe more: page on with ?before=
		out["next_before"] = evs[n-1].ID
	}
	writeJSON(w, http.StatusOK, out)
}

const maxLayoutPositions = 5000

func (s *server) saveLayout(w http.ResponseWriter, r *http.Request) {
	var body store.LayoutEdit
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "body must be JSON with positions, clear, cards, zones or no_zone")
		return
	}
	if len(body.Positions) > maxLayoutPositions || len(body.Clear) > maxLayoutPositions || len(body.Cards) > maxLayoutPositions {
		writeError(w, http.StatusBadRequest, "too many positions")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	skipped, err := s.data.EditLayout(ctx, body)
	if err != nil {
		s.log.Error("api: save layout", "err", err)
		writeError(w, http.StatusBadRequest, "could not save the layout")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"saved": len(body.Positions) - len(skipped), "skipped": nonNil(skipped)})
}

func (s *server) scan(w http.ResponseWriter, _ *http.Request) {
	run := s.scanNow
	if run == nil {
		run = s.trigger
	}
	if run == nil {
		writeError(w, http.StatusServiceUnavailable, "the scheduler isn't running")
		return
	}
	run()
	writeJSON(w, http.StatusAccepted, map[string]bool{"queued": true})
}

// CollectorInfo is a configured collector.
type CollectorInfo struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
}

// CollectorStatus is GET /api/collectors: each collector and its last run.
type CollectorStatus struct {
	CollectorInfo
	LastRun *RunDTO `json:"last_run"`
}

// RunDTO is one collector run.
type RunDTO struct {
	Started  time.Time      `json:"started"`
	Finished time.Time      `json:"finished"`
	OK       bool           `json:"ok"`
	Error    string         `json:"error,omitempty"`
	Counts   map[string]int `json:"counts,omitempty"`
}

func (s *server) collectors(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	runs, err := s.data.LastRuns(ctx)
	if err != nil {
		s.log.Error("api: collector runs", "err", err)
		writeError(w, http.StatusInternalServerError, "could not read collector runs")
		return
	}
	last := map[string]*RunDTO{}
	for _, r := range runs {
		last[r.Collector] = &RunDTO{Started: r.Started, Finished: r.Finished, OK: r.OK, Error: r.Error, Counts: r.Counts}
	}
	list, err := s.enabledCollectors(ctx)
	if err != nil {
		s.log.Error("api: sources", "err", err)
		writeError(w, http.StatusInternalServerError, "could not read the sources")
		return
	}
	out := []CollectorStatus{}
	for _, c := range list {
		out = append(out, CollectorStatus{CollectorInfo: c, LastRun: last[c.Name]})
	}
	writeJSON(w, http.StatusOK, map[string]any{"collectors": out})
}

// enabledCollectors are the sources that run: the live catalog (it includes
// sources added in the UI) when there is one, else the configured list.
func (s *server) enabledCollectors(ctx context.Context) ([]CollectorInfo, error) {
	if s.sources == nil {
		return s.collectorList, nil
	}
	infos, err := s.sources.List(ctx)
	if err != nil {
		return nil, err
	}
	var list []CollectorInfo
	for _, x := range infos {
		if x.Enabled {
			list = append(list, CollectorInfo{Name: x.Name, Kind: x.Kind})
		}
	}
	return list, nil
}
