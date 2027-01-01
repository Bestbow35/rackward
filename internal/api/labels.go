package api

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/labels"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// Labels (M24, decision 0039): what can be labelled, and the labels laid
// out (JSON for the preview) or drawn (PDF).

// LabelDevice is a device that can get a label.
type LabelDevice struct {
	ID       string           `json:"id"`
	Name     string           `json:"name"`
	Kind     model.DeviceKind `json:"kind"`
	Model    string           `json:"model,omitempty"`
	Address  string           `json:"address,omitempty"`
	Location string           `json:"location,omitempty"`
	Guest    bool             `json:"guest,omitempty"`
	Present  bool             `json:"present"`
}

// LabelEnd is one end of a cable.
type LabelEnd struct {
	DeviceID string `json:"device_id"`
	Device   string `json:"device"`
	Iface    string `json:"iface,omitempty"`
	Port     string `json:"port,omitempty"`
}

// LabelCable is a cable that can get labels (one per end).
type LabelCable struct {
	ID     string   `json:"id"` // a link ID, or rack:<cable id>
	Tag    string   `json:"tag"`
	A      LabelEnd `json:"a"`
	B      LabelEnd `json:"b"`
	Speed  string   `json:"speed,omitempty"`
	Source string   `json:"source"` // the link's source, or "rack"
}

// LabelPort is a device port that can get a label.
type LabelPort struct {
	Iface string `json:"iface"`
	Port  string `json:"port"`
	Peer  string `json:"peer,omitempty"`
}

// LabelOptions is GET /api/labels/options.
type LabelOptions struct {
	Sizes   []labels.Size          `json:"sizes"`
	Sheets  []string               `json:"sheets"`
	Base    string                 `json:"base,omitempty"` // server.base_url, when set
	Devices []LabelDevice          `json:"devices"`
	Cables  []LabelCable           `json:"cables"`
	Ports   map[string][]LabelPort `json:"ports"` // device ID → its physical ports
}

// LabelRequest is the body of POST /api/labels and /api/labels.pdf.
type LabelRequest struct {
	Size    string   `json:"size"`
	W       float64  `json:"w,omitempty"` // size "custom"
	H       float64  `json:"h,omitempty"`
	Sheet   string   `json:"sheet,omitempty"` // "" | a4 | letter
	QR      string   `json:"qr,omitempty"`    // devices (default) | all | none
	Base    string   `json:"base,omitempty"`  // the UI's address; server.base_url wins
	Devices []string `json:"devices,omitempty"`
	Cables  []string `json:"cables,omitempty"`
	Ports   []string `json:"ports,omitempty"` // "<device>|<iface>"
}

// speedText is a link speed as printed: 10G, 2.5G, 100M.
func speedText(mbps int) string {
	switch {
	case mbps <= 0:
		return ""
	case mbps >= 1000:
		return strconv.FormatFloat(float64(mbps)/1000, 'f', -1, 64) + "G"
	}
	return strconv.Itoa(mbps) + "M"
}

// cableTag is the short tag both ends of a cable share.
func cableTag(id string) string {
	t := id
	if _, rest, ok := strings.Cut(id, "_"); ok {
		t = rest
	}
	t = strings.TrimPrefix(t, "rack:")
	if len(t) > 5 {
		t = t[:5]
	}
	return t
}

// labelSource is everything the labels are made from.
type labelSource struct {
	devices map[string]LabelDevice
	order   []string
	cables  map[string]LabelCable
	corder  []string
	ports   map[string][]LabelPort
}

func (s *server) labelSource(ctx context.Context) (*labelSource, error) {
	st, err := s.data.LoadState(ctx)
	if err != nil {
		return nil, err
	}
	places, err := s.rackPlaces(ctx)
	if err != nil {
		return nil, err
	}
	if ad, ok := s.data.(AssetsData); ok {
		list, err := ad.Assets(ctx)
		if err != nil {
			return nil, err
		}
		for _, a := range list {
			if a.DeviceID != "" && a.Location != "" {
				places[a.DeviceID] = a.Location // what the user typed wins over the rack
			}
		}
	}
	ix := newIndex(st)
	s.namePorts(ctx, ix)
	src := &labelSource{devices: map[string]LabelDevice{}, cables: map[string]LabelCable{}, ports: map[string][]LabelPort{}}
	for i := range st.Devices {
		d := &st.Devices[i]
		m := s.modelName(ctx, d)
		if m == "" {
			m = strings.TrimSpace(d.Vendor + " " + d.Model)
		}
		src.devices[d.ID] = LabelDevice{ID: d.ID, Name: displayName(d), Kind: d.Kind, Model: m, Address: d.MgmtIP,
			Location: places[d.ID], Guest: d.IsGuest(), Present: d.Present}
		src.order = append(src.order, d.ID)
	}
	slices.SortFunc(src.order, func(a, b string) int {
		return strings.Compare(strings.ToLower(src.devices[a].Name), strings.ToLower(src.devices[b].Name))
	})
	end := func(e End) LabelEnd {
		return cableEnd(ix, src.devices[e.DeviceID].Name, e)
	}
	peers := map[string]string{} // "<device>/<iface>" → the far end
	for i := range st.Links {
		l := &st.Links[i]
		if logicalLink(ix, l.A, l.B) {
			continue
		}
		dto := ix.link(l)
		c := LabelCable{ID: l.ID, Tag: cableTag(l.ID), A: end(dto.A), B: end(dto.B), Speed: speedText(dto.SpeedMbps), Source: string(l.Source)}
		src.cables[c.ID] = c
		src.corder = append(src.corder, c.ID)
		if c.A.Iface != "" {
			peers[c.A.DeviceID+"/"+c.A.Iface] = endText(c.B)
		}
		if c.B.Iface != "" {
			peers[c.B.DeviceID+"/"+c.B.Iface] = endText(c.A)
		}
	}
	if err := s.rackLabelCables(ctx, src, ix, peers); err != nil {
		return nil, err
	}
	slices.SortFunc(src.corder, func(a, b string) int {
		ca, cb := src.cables[a], src.cables[b]
		return strings.Compare(strings.ToLower(endText(ca.A)+endText(ca.B)), strings.ToLower(endText(cb.A)+endText(cb.B)))
	})
	for devID, xs := range ix.byDev {
		for _, x := range xs {
			if !x.Kind.IsPhysical() || x.Name == "" {
				continue
			}
			src.ports[devID] = append(src.ports[devID], LabelPort{Iface: x.Name, Port: x.Display(), Peer: peers[devID+"/"+x.Name]})
		}
	}
	for devID, ps := range src.ports {
		byIdx := map[string]int{}
		for _, x := range ix.byDev[devID] {
			byIdx[x.Name] = x.PortIndex
		}
		slices.SortStableFunc(ps, func(a, b LabelPort) int {
			if byIdx[a.Iface] != byIdx[b.Iface] {
				return byIdx[a.Iface] - byIdx[b.Iface]
			}
			return strings.Compare(a.Iface, b.Iface)
		})
	}
	return src, nil
}

// logicalLink says a link is a bond's, not a cable: one end is a bond and
// neither is a physical port. A bond's members are the cables, also when the
// far end is known only as the host's bond (LACP: switch port ↔ bond0).
func logicalLink(ix *index, a, b model.Endpoint) bool {
	bond, physical := false, false
	for _, e := range []model.Endpoint{a, b} {
		if x := ix.ifaces[e.DeviceID+"/"+e.Interface]; x != nil {
			bond = bond || x.Kind == model.IfBond
			physical = physical || x.Kind.IsPhysical()
		}
	}
	return bond && !physical
}

// cableEnd is one end of a discovered cable. An end known only as a bond names
// the device alone: which of the bond's ports the cable is in isn't known.
func cableEnd(ix *index, device string, e End) LabelEnd {
	if x := ix.ifaces[e.DeviceID+"/"+e.Interface]; x != nil && x.Kind == model.IfBond {
		return LabelEnd{DeviceID: e.DeviceID, Device: device}
	}
	return LabelEnd{DeviceID: e.DeviceID, Device: device, Iface: e.Interface, Port: e.Label}
}

func endText(e LabelEnd) string {
	if e.Port == "" {
		return e.Device
	}
	return e.Device + " · " + e.Port
}

// rackLabelCables adds the cables drawn in racks that carry no discovered
// link (patch cords, runs to a patch panel or out of the rack).
func (s *server) rackLabelCables(ctx context.Context, src *labelSource, ix *index, peers map[string]string) error {
	rd, ok := s.data.(RackData)
	if !ok {
		return nil
	}
	racks, rooms, err := racksAndRooms(ctx, rd)
	if err != nil {
		return err
	}
	cables, err := rd.RackCables(ctx)
	if err != nil {
		return err
	}
	items := map[int64]store.RackItem{}
	placedGear(racks, rooms, func(it store.RackItem, _ string) { items[it.ID] = it })
	itemEnd := func(id int64, port string) LabelEnd {
		it := items[id]
		name := it.Label
		if it.DeviceID != "" {
			if d, ok := src.devices[it.DeviceID]; ok {
				name = d.Name
			}
		}
		if name == "" {
			name = it.Model
		}
		if name == "" {
			name = it.Kind
		}
		shown := port
		if it.Kind == "patch" {
			if n, ok := strings.CutPrefix(port, "r"); ok {
				shown = "back " + n
			} else {
				shown = "front " + port
			}
		} else if it.DeviceID != "" {
			if x := ix.portByLabel(it.DeviceID, port); x != nil {
				shown = x.Display()
				return LabelEnd{DeviceID: it.DeviceID, Device: name, Iface: x.Name, Port: shown}
			}
		}
		if t := s.socketText(ctx, it, port); t != "" {
			shown = t
		}
		return LabelEnd{DeviceID: it.DeviceID, Device: name, Port: shown}
	}
	for _, c := range cables {
		if c.LinkID != "" {
			continue // the discovered link is the cable
		}
		if _, ok := items[c.AItem]; !ok {
			continue
		}
		a := itemEnd(c.AItem, c.APort)
		var b LabelEnd
		switch {
		case c.BItem != 0:
			if _, ok := items[c.BItem]; !ok {
				continue
			}
			b = itemEnd(c.BItem, c.BPort)
		case c.Exit != "":
			b = LabelEnd{Device: c.Exit}
		default:
			continue
		}
		id := "rack:" + strconv.FormatInt(c.ID, 10)
		lc := LabelCable{ID: id, Tag: cableTag(id), A: a, B: b, Speed: speedText(c.SpeedMbps), Source: "rack"}
		if c.Label != "" {
			lc.Tag = c.Label
			if len([]rune(lc.Tag)) > 12 {
				lc.Tag = string([]rune(lc.Tag)[:12])
			}
		}
		src.cables[id] = lc
		src.corder = append(src.corder, id)
		if a.Iface != "" && peers[a.DeviceID+"/"+a.Iface] == "" {
			peers[a.DeviceID+"/"+a.Iface] = endText(b)
		}
		if b.Iface != "" && peers[b.DeviceID+"/"+b.Iface] == "" {
			peers[b.DeviceID+"/"+b.Iface] = endText(a)
		}
	}
	return nil
}

// portByLabel finds a device's interface from a rack drawing's port name: the
// interface itself, or "p<N>" = the port at index N (decision 0038).
func (ix *index) portByLabel(dev, port string) *model.Interface {
	if x := ix.ifaces[dev+"/"+port]; x != nil {
		return x
	}
	if n, err := strconv.Atoi(strings.TrimPrefix(port, "p")); err == nil && strings.HasPrefix(port, "p") {
		for _, x := range ix.byDev[dev] {
			if x.PortIndex == n && x.Kind.IsPhysical() {
				return x
			}
		}
	}
	return nil
}

// GET /api/labels/options
func (s *server) labelOptions(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	src, err := s.labelSource(ctx)
	if err != nil {
		s.log.Error("api: labels", "err", err)
		writeError(w, http.StatusInternalServerError, "could not load what can be labelled")
		return
	}
	out := LabelOptions{Sizes: labels.Sizes, Sheets: []string{"a4", "letter"}, Base: s.baseURL,
		Devices: []LabelDevice{}, Cables: []LabelCable{}, Ports: src.ports}
	for _, id := range src.order {
		out.Devices = append(out.Devices, src.devices[id])
	}
	for _, id := range src.corder {
		out.Cables = append(out.Cables, src.cables[id])
	}
	writeJSON(w, http.StatusOK, out)
}

// labelBase is the address the QR codes link to: server.base_url, else the
// address the browser sends (an http(s) origin, nothing else).
func (s *server) labelBase(given string) (string, error) {
	if s.baseURL != "" {
		return s.baseURL, nil
	}
	if given == "" {
		return "", nil
	}
	u, err := url.Parse(given)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("the QR address must be an http(s) address like https://rackward.lan")
	}
	return strings.TrimRight(u.Scheme+"://"+u.Host+u.Path, "/"), nil
}

func (s *server) buildLabels(ctx context.Context, in LabelRequest) ([]labels.Label, error) {
	var sz labels.Size
	if in.Size == "custom" {
		c, err := labels.Custom(in.W, in.H)
		if err != nil {
			return nil, err
		}
		sz = c
	} else if c, ok := labels.SizeByID(in.Size); ok {
		sz = c
	} else {
		return nil, fmt.Errorf("unknown label size %q", in.Size)
	}
	switch in.QR {
	case "":
		in.QR = labels.QRDevices
	case labels.QRDevices, labels.QRAll, labels.QRNone:
	default:
		return nil, fmt.Errorf("qr is devices, all or none")
	}
	if in.Sheet != "" {
		if _, ok := labels.Sheets[in.Sheet]; !ok {
			return nil, fmt.Errorf("sheet is a4 or letter")
		}
	}
	base, err := s.labelBase(in.Base)
	if err != nil {
		return nil, err
	}
	if n := len(in.Devices) + 2*len(in.Cables) + len(in.Ports); n > labels.MaxLabels {
		return nil, fmt.Errorf("%d labels at once is too many (at most %d)", n, labels.MaxLabels)
	}
	src, err := s.labelSource(ctx)
	if err != nil {
		return nil, err
	}
	req := labels.Request{Size: sz, QR: in.QR, Base: base}
	for _, id := range in.Devices {
		d, ok := src.devices[id]
		if !ok {
			return nil, fmt.Errorf("no device %q", id)
		}
		req.Devices = append(req.Devices, labels.Device{ID: d.ID, Name: d.Name, Model: d.Model, Address: d.Address, Location: d.Location})
	}
	for _, id := range in.Cables {
		c, ok := src.cables[id]
		if !ok {
			return nil, fmt.Errorf("no cable %q", id)
		}
		req.Cables = append(req.Cables, labels.Cable{ID: c.ID, Tag: c.Tag, Speed: c.Speed, A: labelEnd(c.A), B: labelEnd(c.B)})
	}
	for _, ref := range in.Ports {
		dev, iface, _ := strings.Cut(ref, "|")
		d, ok := src.devices[dev]
		var p *LabelPort
		for i := range src.ports[dev] {
			if src.ports[dev][i].Iface == iface {
				p = &src.ports[dev][i]
			}
		}
		if !ok || p == nil {
			return nil, fmt.Errorf("no port %q", ref)
		}
		req.Ports = append(req.Ports, labels.Port{End: labels.End{DeviceID: dev, Device: d.Name, Iface: iface, Port: p.Port}, Peer: p.Peer})
	}
	return labels.Build(req)
}

func labelEnd(e LabelEnd) labels.End {
	return labels.End{DeviceID: e.DeviceID, Device: e.Device, Iface: e.Iface, Port: e.Port}
}

// POST /api/labels: the labels laid out, for the preview.
func (s *server) labelLayout(w http.ResponseWriter, r *http.Request) {
	var in LabelRequest
	if !decodeStrict(w, r, &in) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	ls, err := s.buildLabels(ctx, in)
	if err != nil {
		writeError(w, http.StatusBadRequest, strings.TrimPrefix(err.Error(), "labels: "))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"labels": ls})
}

// POST /api/labels.pdf: the labels to print.
func (s *server) labelPDF(w http.ResponseWriter, r *http.Request) {
	var in LabelRequest
	if !decodeStrict(w, r, &in) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	ls, err := s.buildLabels(ctx, in)
	if err != nil {
		writeError(w, http.StatusBadRequest, strings.TrimPrefix(err.Error(), "labels: "))
		return
	}
	now := time.Now()
	b, err := labels.PDF(ls, in.Sheet, now)
	if err != nil {
		writeError(w, http.StatusBadRequest, strings.TrimPrefix(err.Error(), "labels: "))
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", `attachment; filename="rackward-labels-`+now.Format("2006-01-02")+`.pdf"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(b)
}
