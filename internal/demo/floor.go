package demo

import (
	"context"
	"fmt"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/store"
)

// The demo's rack and floor plan (M23): a 12U rack in the utility room with a
// 24-port patch panel cabled to the core switch, and the ground floor of a
// small house with its walls, rooms, both APs, wall jacks wired through the
// panel, and a few wireless clients placed where they are (they calibrate
// the coverage estimate). Seeded once on a fresh demo database, as a user
// would draw it.

// FloorStore is what SeedFloor writes through (the store).
type FloorStore interface {
	LoadState(ctx context.Context) (*diff.State, error)
	Racks(ctx context.Context) ([]store.Rack, error)
	AddRack(ctx context.Context, name string, units, width int) (int64, error)
	AddBox(ctx context.Context, name string, holes int) (int64, error)
	AddDIN(ctx context.Context, name string, rails int) (int64, error)
	AddRoom(ctx context.Context, name, group string) (int64, error)
	AddRackItem(ctx context.Context, it store.RackItem) (int64, error)
	AddRackCable(ctx context.Context, c store.RackCable) (int64, error)
	Floors(ctx context.Context) ([]store.Floor, error)
	AddFloor(ctx context.Context, name string, w, h float64) (int64, error)
	UpdateFloor(ctx context.Context, id int64, e store.FloorEdit) error
	AddFloorItem(ctx context.Context, it store.FloorItem) (int64, error)
	SetJackPort(ctx context.Context, item int64, port int, w store.JackWire) error
}

// FloorName is the demo floor's name.
const FloorName = "Ground floor"

// demoJack is a wall jack and, per port, the patch panel port behind it (0 =
// not wired). Panel port N is cabled to the core switch's "Port N".
type demoJack struct {
	label string
	x, y  float64
	panel []int
}

// DemoJacks are the floor's wall jacks.
var DemoJacks = []demoJack{
	{"hall ceiling", 10.2, 5.75, []int{18}},
	{"office ceiling", 3.4, 7.8, []int{20}},
	{"office desk", 0.35, 9.4, []int{13, 0}},
	{"hall 1", 15.6, 5.4, []int{12}},
	{"front door", 0.35, 6.1, []int{1}},
	{"living tv", 4.2, 0.35, []int{7, 0}},
	{"living room", 8.65, 0.6, []int{17}},
	{"bedroom 1", 15.6, 9.6, []int{0}},
}

// demoPlaced are devices placed on the floor, by name.
var demoPlaced = []struct {
	name string
	x, y float64
}{
	{"ap-hall-01", 8.5, 5.75}, {"ap-office-01", 2.2, 7.8}, {"sw-desk-01", 1.6, 9.1}, {"desktop-01", 3.4, 9.3},
	{"Office printer", 13.8, 5.9}, {"cam-door-01", 1.8, 5.6}, {"tv-lounge", 2.6, 1.2}, {"console-01", 6, 1.2},
	{"thermostat-01", 4.5, 4.7}, {"speaker-kitchen", 14, 2}, {"tv-bedroom", 14.5, 8.5},
	{"ap-lounge-01", 5.5, 2.4}, {"sw-access-01", 7.8, 0.6}, {"htpc-01", 3.4, 0.8}, {"speaker-living", 1.2, 3.8},
	{"ws-01", 1.2, 9.3}, {"laptop-02", 2.4, 2.6}, {"cam-drive-01", 0.3, 0.4}, {"cam-garden-01", 15.7, 0.4}, {"cam-back-01", 15.7, 9.6},
}

func demoDrawing() store.Drawing {
	brick, dry := "brick", "drywall"
	w := func(x1, y1, x2, y2 float64, m string) store.Wall {
		return store.Wall{X1: x1, Y1: y1, X2: x2, Y2: y2, Material: m}
	}
	room := func(name string, x1, y1, x2, y2 float64) store.Room {
		return store.Room{Name: name, Points: [][2]float64{{x1, y1}, {x2, y1}, {x2, y2}, {x1, y2}}}
	}
	return store.Drawing{
		Walls: []store.Wall{
			w(0, 0, 16, 0, brick), w(16, 0, 16, 10, brick), w(16, 10, 0, 10, brick), w(0, 10, 0, 0, brick),
			w(0, 5, 4, 5, dry), w(5, 5, 12, 5, dry), w(13, 5, 16, 5, dry), w(9, 0, 9, 5, dry),
			w(0, 6.5, 2, 6.5, dry), w(3, 6.5, 6, 6.5, dry), w(7, 6.5, 10, 6.5, dry), w(11, 6.5, 16, 6.5, dry),
			w(5, 6.5, 5, 10, dry), w(8, 6.5, 8, 10, brick),
		},
		Rooms: []store.Room{
			room("Living room", 0, 0, 9, 5), room("Kitchen", 9, 0, 16, 5), room("Hall", 0, 5, 16, 6.5),
			room("Office", 0, 6.5, 5, 10), room("Utility", 5, 6.5, 8, 10), room("Bedroom", 8, 6.5, 16, 10),
		},
	}
}

// seedBox draws the demo's media box (decision 0154): a switch lying flat on the
// bottom holes and three things standing upright above it: left, middle and right.
func seedBox(ctx context.Context, st FloorStore) error {
	box, err := st.AddBox(ctx, "closet-box", 52)
	if err != nil {
		return fmt.Errorf("media box: %w", err)
	}
	mount := func(it store.RackItem) (int64, error) {
		it.RackID = box
		id, err := st.AddRackItem(ctx, it)
		if err != nil {
			return 0, fmt.Errorf("media box %s: %w", it.Label, err)
		}
		return id, nil
	}
	sw, err := mount(store.RackItem{Kind: "switch", Label: "sw-closet-01", Model: "Switch Flex 2.5G 8 PoE", Gear: "ubiquiti-usw-flex-2-5g-8-poe", Position: 1, Height: 9})
	if err != nil {
		return err
	}
	modem, err := mount(store.RackItem{Kind: "other", Label: "modem-01", Position: 16, Height: 18, Mount: "upright", Across: "left"})
	if err != nil {
		return err
	}
	if _, err := mount(store.RackItem{Kind: "other", Label: "ont-01", Position: 20, Height: 12, Mount: "upright", Across: "right"}); err != nil {
		return err
	}
	if _, err := mount(store.RackItem{Kind: "other", Label: "ata-01", Position: 24, Height: 10, Mount: "upright"}); err != nil {
		return err
	}
	for _, c := range []store.RackCable{
		{AItem: sw, APort: "p9", BItem: modem, BPort: "nic", Color: "yellow"},
		{AItem: sw, APort: "p1", Exit: "office wall jack 3", Color: "blue"},
		{AItem: sw, APort: "p2", Exit: "upstairs AP", Color: "white"},
	} {
		if _, err := st.AddRackCable(ctx, c); err != nil {
			return fmt.Errorf("media box cable %s: %w", c.APort, err)
		}
	}
	return nil
}

// seedDIN draws the demo's control panel (decision 0195): two DIN rails with industrial switches on them.
func seedDIN(ctx context.Context, st FloorStore) error {
	panel, err := st.AddDIN(ctx, "workshop-panel", 2)
	if err != nil {
		return fmt.Errorf("DIN rails: %w", err)
	}
	racks, err := st.Racks(ctx)
	if err != nil {
		return err
	}
	rails := map[int]int64{}
	for _, r := range racks {
		if r.ID == panel {
			for _, it := range r.Items {
				rails[it.Position] = it.ID
			}
		}
	}
	at := map[string]int64{}
	for i, x := range []struct {
		rail int
		it   store.RackItem
	}{
		{2, store.RackItem{Kind: "switch", Label: "sw-line-01", Model: "1783-MMS10", Gear: "rockwell-automation-1783-mms10", Parts: map[string]string{"exp": "rockwell-1783-mmx8t"}}},
		{2, store.RackItem{Kind: "switch", Label: "sw-line-02", Model: "1783-CMS10DN", Gear: "rockwell-automation-1783-cms10dn"}},
		{1, store.RackItem{Kind: "other", Label: "psu-24v-01", Model: "24 V power supply"}},
		{1, store.RackItem{Kind: "switch", Label: "sw-line-03", Model: "FSR-112F-POE", Gear: "fortinet-fsr-112f-poe"}},
		{1, store.RackItem{Kind: "switch", Label: "sw-line-04", Model: "1783-LMS8", Gear: "rockwell-automation-1783-lms8"}},
	} {
		x.it.RackID, x.it.ShelfID, x.it.Position, x.it.Height, x.it.Slot = panel, rails[x.rail], x.rail, 1, i
		if at[x.it.Label], err = st.AddRackItem(ctx, x.it); err != nil {
			return fmt.Errorf("DIN rails %s: %w", x.it.Label, err)
		}
	}
	for _, c := range []store.RackCable{
		{AItem: at["sw-line-01"], APort: "s2", BItem: at["sw-line-02"], BPort: "s1", Color: "aqua"},
		{AItem: at["sw-line-01"], APort: "p3", BItem: at["sw-line-03"], BPort: "p1", Color: "blue"},
		{AItem: at["sw-line-03"], APort: "p2", BItem: at["sw-line-04"], BPort: "p1", Color: "blue"},
	} {
		if _, err := st.AddRackCable(ctx, c); err != nil {
			return fmt.Errorf("DIN rails cable %s: %w", c.APort, err)
		}
	}
	return nil
}

// SeedFloor draws the demo's rack and floor once, on a demo database with
// neither, after the first cycle (it needs the devices' IDs).
func SeedFloor(ctx context.Context, st FloorStore) error {
	floors, err := st.Floors(ctx)
	if err != nil || len(floors) > 0 {
		return err
	}
	racks, err := st.Racks(ctx)
	if err != nil || len(racks) > 0 {
		return err
	}
	state, err := st.LoadState(ctx)
	if err != nil {
		return err
	}
	id := map[string]string{}
	for _, d := range state.Devices {
		id[d.Name] = d.ID
	}
	if id["sw-core-01"] == "" {
		return nil // not discovered yet
	}

	rack, err := st.AddRack(ctx, "rack-01", 12, 19)
	if err != nil {
		return fmt.Errorf("rack: %w", err)
	}
	mount := func(kind, dev, label, model, preset string, ports, pos, height int) (int64, error) {
		return st.AddRackItem(ctx, store.RackItem{RackID: rack, Kind: kind, DeviceID: id[dev], Label: label, Model: model,
			Preset: preset, Ports: ports, Position: pos, Height: height})
	}
	if _, err := mount("router", "gw-01", "", "", "", 0, 11, 1); err != nil {
		return fmt.Errorf("rack gw: %w", err)
	}
	panel, err := mount("patch", "", "patch-01", "Patch panel, 24 ports", "patch-24", 24, 10, 1)
	if err != nil {
		return fmt.Errorf("rack panel: %w", err)
	}
	core, err := mount("switch", "sw-core-01", "", "", "", 0, 9, 1)
	if err != nil {
		return fmt.Errorf("rack core: %w", err)
	}
	if _, err := mount("switch", "sw-agg-01", "", "", "", 0, 7, 1); err != nil {
		return fmt.Errorf("rack agg: %w", err)
	}
	if _, err := mount("server", "pve-01", "", "", "", 0, 4, 2); err != nil {
		return fmt.Errorf("rack pve: %w", err)
	}
	if _, err := mount("storage", "nas-01", "", "", "", 0, 1, 2); err != nil {
		return fmt.Errorf("rack nas: %w", err)
	}
	colors := map[int]string{1: "red", 7: "green", 12: "yellow", 13: "green", 17: "blue", 18: "blue", 20: "blue"}
	for _, n := range []int{1, 7, 12, 13, 17, 18, 20} {
		if _, err := st.AddRackCable(ctx, store.RackCable{AItem: panel, APort: fmt.Sprint(n), BItem: core,
			BPort: fmt.Sprintf("Port %d", n), Color: colors[n], Media: "copper"}); err != nil {
			return fmt.Errorf("rack cable %d: %w", n, err)
		}
	}

	floor, err := st.AddFloor(ctx, FloorName, 16, 10)
	if err != nil {
		return fmt.Errorf("floor: %w", err)
	}
	d := demoDrawing()
	if err := st.UpdateFloor(ctx, floor, store.FloorEdit{Name: FloorName, WidthM: 16, HeightM: 10, Drawing: &d}); err != nil {
		return fmt.Errorf("floor drawing: %w", err)
	}
	if _, err := st.AddFloorItem(ctx, store.FloorItem{FloorID: floor, Kind: "rack", RackID: rack, X: 6.5, Y: 8.25}); err != nil {
		return fmt.Errorf("floor rack: %w", err)
	}
	for _, p := range demoPlaced {
		if id[p.name] == "" {
			continue
		}
		if _, err := st.AddFloorItem(ctx, store.FloorItem{FloorID: floor, Kind: "device", DeviceID: id[p.name], X: p.x, Y: p.y}); err != nil {
			return fmt.Errorf("floor %s: %w", p.name, err)
		}
	}
	for _, j := range DemoJacks {
		jack, err := st.AddFloorItem(ctx, store.FloorItem{FloorID: floor, Kind: "jack", Label: j.label, Ports: len(j.panel), X: j.x, Y: j.y})
		if err != nil {
			return fmt.Errorf("jack %s: %w", j.label, err)
		}
		for i, n := range j.panel {
			if n == 0 {
				continue
			}
			if err := st.SetJackPort(ctx, jack, i+1, store.JackWire{RackItem: panel, RackPort: fmt.Sprintf("r%d", n)}); err != nil {
				return fmt.Errorf("jack %s: %w", j.label, err)
			}
		}
	}
	if err := seedRooms(ctx, st, id); err != nil {
		return err
	}
	if err := seedBox(ctx, st); err != nil {
		return err
	}
	return seedDIN(ctx, st)
}

// demoRooms are the rooms of the demo's home (decision 0215), and the devices in them: name, where in the room, kind.
var demoRooms = []struct {
	group, name string
	gear        [][3]string
}{
	{"Ground floor", "Living room", [][3]string{{"htpc-01", "TV stand", "computer"}, {"tv-lounge", "On the wall", "other"}}},
	{"Ground floor", "Kitchen", nil}, {"Ground floor", "Hall", nil}, {"Ground floor", "Bedroom", nil}, {"Ground floor", "Office", nil},
	{"Ground floor", "Utility", nil}, {"Outside", "Terrace", nil},
}

func seedRooms(ctx context.Context, st FloorStore, id map[string]string) error {
	for _, r := range demoRooms {
		room, err := st.AddRoom(ctx, r.name, r.group)
		if err != nil {
			return fmt.Errorf("room %s: %w", r.name, err)
		}
		for _, g := range r.gear {
			if id[g[0]] == "" {
				continue
			}
			if _, err := st.AddRackItem(ctx, store.RackItem{RoomID: room, Kind: g[2], DeviceID: id[g[0]], Spot: g[1]}); err != nil {
				return fmt.Errorf("room %s, %s: %w", r.name, g[0], err)
			}
		}
	}
	return nil
}
