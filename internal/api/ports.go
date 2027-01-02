package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/faceplate"
	"github.com/Bestbow35/rackward/internal/floorplan"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// FaceplateData is the store slice for faceplate overrides (M4).
type FaceplateData interface {
	FaceplateOverride(ctx context.Context, deviceID string) (*faceplate.Override, error)
	SaveFaceplateOverride(ctx context.Context, o faceplate.Override) error
	SaveManualModule(ctx context.Context, o faceplate.Override, kinds []model.InterfaceKind, sockets map[string]bool) error
}

// PortDTO is one interface with what is connected to it.
type PortDTO struct {
	InterfaceDTO
	Physical bool `json:"physical"`
	Slot     int  `json:"slot,omitempty"` // faceplate position; 0 = extra row / not drawn
	// Links on this port. A bond member also lists its bond's links (their
	// local end is the bond), since bond-level links can't name the member.
	Links []DeviceLink `json:"links"`
	// Jacks are the wall jacks whose cable ends at this port (M23).
	Jacks []floorplan.JackRef `json:"jacks,omitempty"`
}

// ManagementPortDTO is a chassis socket whose cable belongs to another device.
// It is not an interface of the host and cannot be used as one in a cable edit.
type ManagementPortDTO struct {
	PortDTO
	ControllerID string `json:"controller_id"`
}

// PortsDTO is GET /api/devices/{id}/ports.
type PortsDTO struct {
	DeviceID  string               `json:"device_id"`
	Name      string               `json:"name"`
	Kind      model.DeviceKind     `json:"kind"`
	Faceplate *faceplate.Faceplate `json:"faceplate"`
	Ports     []PortDTO            `json:"ports"`
	// Unattached are links whose local port nobody reports (e.g. a host
	// seen only in a switch's MAC table).
	Unattached []DeviceLink `json:"unattached"`

	ManagementPort *ManagementPortDTO `json:"management_port,omitempty"`
}

// faceplateLayouts is the store slice namePorts needs (decision 0083).
type faceplateLayouts interface {
	FaceplateLayoutDevices(ctx context.Context) ([]string, error)
}

// namePorts gives the ports of every device with a layout of the user's own
// their positions' names ("1gb 12", "Uplink") as labels, so the port table,
// cable pickers, link ends and port maps show "Port7 (1gb 1)" (decision 0083).
// ix is this request's own copy of the state.
func (s *server) namePorts(ctx context.Context, ix *index) {
	fl, ok := s.data.(faceplateLayouts)
	if s.fp == nil || !ok {
		return
	}
	ids, err := fl.FaceplateLayoutDevices(ctx)
	if err != nil {
		s.log.Warn("api: faceplate layouts", "err", err)
		return
	}
	for _, id := range ids {
		d := ix.devices[id]
		if d == nil {
			continue
		}
		for name, t := range s.fp.Resolve(ctx, fpDevice(d), liveInterfaces(ix, id), false).Titles() {
			if x := ix.ifaces[id+"/"+name]; x != nil && !strings.EqualFold(t, x.Name) {
				x.Label = t
			}
		}
	}
}

func fpDevice(d *diff.Device) faceplate.Device {
	return faceplate.Device{ID: d.ID, Vendor: d.Vendor, Model: d.Model, ModelCode: d.ModelCode, OS: d.OS}
}

// modelName is the resolved product name of a device ("" if unknown or a
// guest/client). Never fetches online.
func (s *server) modelName(ctx context.Context, d *diff.Device) string {
	if s.fp == nil || d.IsGuest() || (d.Kind == model.KindClient && d.Observed) {
		return ""
	}
	return s.fp.Match(ctx, fpDevice(d), "", false).DisplayName()
}

func (s *server) faceplates(w http.ResponseWriter) bool {
	if s.fp == nil {
		writeError(w, http.StatusServiceUnavailable, "faceplates are not available")
		return false
	}
	return true
}

func liveInterfaces(ix *index, id string) []model.Interface {
	out := make([]model.Interface, 0, len(ix.byDev[id]))
	for _, x := range ix.byDev[id] {
		out = append(out, *x)
	}
	return out
}

func (s *server) ports(w http.ResponseWriter, r *http.Request) {
	if !s.faceplates(w) {
		return
	}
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
	fp := s.fp.Resolve(ctx, fpDevice(d), liveInterfaces(ix, d.ID), true)
	slot := map[string]int{}
	for _, b := range fp.Groups {
		for _, p := range b.Ports {
			if p.Interface != "" {
				slot[p.Interface] = p.Slot
			}
		}
	}
	hosts, ctls := s.bmcIndex(ctx, ix)
	management := s.managementPort(ctx, ix, hosts, ctls, d.ID, fp)
	links := ix.deviceLinks(d.ID)
	byLocal := map[string][]DeviceLink{}
	out := PortsDTO{DeviceID: d.ID, Name: displayName(d), Kind: d.Kind, Faceplate: fp, Ports: []PortDTO{},
		Unattached: []DeviceLink{}, ManagementPort: management}
	for _, l := range links {
		if l.Local.Interface == "" {
			out.Unattached = append(out.Unattached, l)
			continue
		}
		byLocal[l.Local.Interface] = append(byLocal[l.Local.Interface], l)
	}
	jacks := s.jacksAt(ctx)
	ifs := slices.Clone(ix.byDev[d.ID])
	slices.SortStableFunc(ifs, func(a, b *model.Interface) int {
		sa, sb := slot[a.Name], slot[b.Name]
		switch {
		case sa != sb && sa != 0 && sb != 0:
			return sa - sb
		case sa != sb:
			return sb - sa // slotted first
		}
		return strings.Compare(a.Name, b.Name)
	})
	for _, x := range ifs {
		if x.Name == "" {
			continue // MAC-only observation
		}
		p := PortDTO{InterfaceDTO: interfaceDTO(x), Physical: x.Kind.IsPhysical(), Slot: slot[x.Name],
			Links: slices.Clone(byLocal[x.Name])}
		if x.BondParent != "" {
			p.Links = append(p.Links, byLocal[x.BondParent]...)
		}
		if p.Links == nil {
			p.Links = []DeviceLink{}
		}
		p.Jacks = jacks[d.ID+"/"+x.Name]
		out.Ports = append(out.Ports, p)
	}
	writeJSON(w, http.StatusOK, out)
}

// putDevice edits one thing of a device: its name (putName), its faceplate, or
// all of one added by hand (putManual).
//
//	{"name": "<your name>"}   — "" takes the source's name back
//	{"faceplate": {"model": "<gear id or catalog slug>", "parts": {"<slot>": "<part>"}, "layout": {hint-file fields}}}
//	{"faceplate": null}   — remove the override
func (s *server) putDevice(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Faceplate *struct {
			Model  string            `json:"model"`
			Layout *faceplate.Layout `json:"layout"`
			Parts  map[string]string `json:"parts"` // with a gear model: slot → part (decision 0119)
		} `json:"faceplate"`
	}
	raw := map[string]json.RawMessage{}
	b, err := readBody(w, r, 256<<10)
	if err == nil {
		err = json.Unmarshal(b, &raw)
	}
	if err == nil {
		for k := range raw {
			if k != "faceplate" && k != "manual" && k != "name" && k != "kind" && k != "same_as" {
				err = fmt.Errorf("%q can't be edited; only \"name\", \"kind\", \"faceplate\", or \"manual\" and \"same_as\" (a device added by hand)", k)
			}
		}
		_, fp := raw["faceplate"]
		m, man := raw["manual"]
		n, named := raw["name"]
		kind, retyped := raw["kind"]
		same, joined := raw["same_as"]
		switch {
		case err != nil:
		case len(raw) > 1:
			err = errors.New(`send "name", "kind", "faceplate", "manual" and "same_as" separately`)
		case named:
			s.putName(w, r, n)
			return
		case retyped:
			s.putKind(w, r, kind)
			return
		case joined:
			s.putSameAs(w, r, same)
			return
		case man:
			s.putManual(w, r, m) // M8: edit a device added by hand
			return
		case !fp:
			err = errors.New(`body must be {"name": "..."}, {"kind": "..."}, {"faceplate": {...}}, {"faceplate": null}, {"manual": {...}} or {"same_as": "..."}`)
		}
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !s.faceplates(w) {
		return
	}
	fd, ok := s.data.(FaceplateData)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "this store can't save faceplates")
		return
	}
	if err == nil {
		dec := json.NewDecoder(bytes.NewReader(b))
		dec.DisallowUnknownFields()
		err = dec.Decode(&body)
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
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
	o := faceplate.Override{DeviceID: d.ID}
	if f := body.Faceplate; f != nil {
		o.Model, o.Layout = strings.TrimPrefix(strings.TrimSpace(f.Model), "nb/"), f.Layout
		if s.gear != nil && s.gear.Get(o.Model) != nil {
			o.Parts = f.Parts
			if err := s.gear.FitParts(o.Model, o.Parts); err != nil {
				writeError(w, http.StatusBadRequest, "faceplate.parts: "+err.Error())
				return
			}
		} else if m := s.fp.Match(ctx, fpDevice(d), o.Model, true); o.Model != "" && (m == nil || m.Slug != o.Model) {
			writeError(w, http.StatusBadRequest, "faceplate.model: no device type with slug "+strconv.Quote(o.Model))
			return
		}
		if o.Layout != nil {
			if strings.TrimSpace(o.Layout.Model) == "" {
				o.Layout.Model = cmpOr(s.modelName(ctx, d), d.Model, d.ModelCode, displayName(d))
			}
			if err := o.Layout.Validate(); err != nil {
				writeError(w, http.StatusBadRequest, "faceplate.layout."+err.Error())
				return
			}
			if !printable(o.Layout.Model) || len(o.Layout.Model) > 100 {
				writeError(w, http.StatusBadRequest, "faceplate.layout.model: must be printable, ≤ 100 characters")
				return
			}
		}
	}
	updated, err := s.saveDINModule(ctx, fd, d, o, len(ix.byDev[d.ID]))
	if err != nil {
		s.manualError(w, "save the module", err)
		return
	}
	if updated {
		// Resolve the reply against the ports just committed.
		fresh, err := s.data.LoadState(ctx)
		if err != nil {
			s.manualError(w, "read the inventory", err)
			return
		}
		ix = newIndex(fresh)
		s.changed()
	} else if err := fd.SaveFaceplateOverride(ctx, o); err != nil {
		if errors.Is(err, store.ErrNoDevice) {
			writeError(w, http.StatusNotFound, "no such device")
			return
		}
		s.log.Error("api: save faceplate override", "device", d.ID, "err", err)
		writeError(w, http.StatusInternalServerError, "could not save the faceplate")
		return
	}
	s.log.Info("faceplate override saved", "device", d.ID, "model", o.Model, "layout", o.Layout != nil)
	fp := s.fp.Resolve(ctx, fpDevice(d), liveInterfaces(ix, d.ID), false)
	writeJSON(w, http.StatusOK, map[string]any{"faceplate": fp})
}

// Both the rack and the device page change modules through this endpoint.
// Only a device added by hand gets its actual interfaces from the model.
// A layout-only edit must leave any extra ports the user added alone.
func (s *server) saveDINModule(ctx context.Context, fd FaceplateData, d *diff.Device, o faceplate.Override, count int) (bool, error) {
	if d.Source != model.SourceManual || s.gear == nil || o.Model == "" {
		return false, nil
	}
	g := s.gear.Get(o.Model)
	if g == nil || g.Mount != "din" || len(g.Slots) == 0 {
		return false, nil
	}
	p := s.gear.ByID(o.Model, o.Parts)
	if p == nil || len(p.Kinds) == 0 {
		return false, nil
	}
	// A 1.36 device with a module selected from its page may still
	// have just the chassis ports. Re-saving that selection repairs it.
	prev, err := fd.FaceplateOverride(ctx, d.ID)
	if err != nil || (count >= len(p.Kinds) && prev != nil && prev.Model == o.Model && maps.Equal(prev.Parts, o.Parts)) {
		return false, err
	}
	return true, fd.SaveManualModule(ctx, o, p.Kinds, s.moduleSockets(g, o.Parts))
}

func readBody(w http.ResponseWriter, r *http.Request, limit int64) ([]byte, error) {
	var buf bytes.Buffer
	if _, err := buf.ReadFrom(http.MaxBytesReader(w, r.Body, limit)); err != nil {
		return nil, errors.New("body too large or unreadable")
	}
	return buf.Bytes(), nil
}

func printable(s string) bool {
	for _, r := range s {
		if !unicode.IsPrint(r) {
			return false
		}
	}
	return true
}

func cmpOr(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}

// exportFaceplate serves the device's current layout as a hint file.
func (s *server) exportFaceplate(w http.ResponseWriter, r *http.Request) {
	if !s.faceplates(w) {
		return
	}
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
	fp := s.fp.Resolve(ctx, fpDevice(d), liveInterfaces(ix, d.ID), false)
	if fp.Layout == nil || len(fp.Layout.Groups) == 0 {
		writeError(w, http.StatusNotFound, "this device has no ports to export")
		return
	}
	vendor := d.Vendor
	if fp.Match != nil && fp.Match.Manufacturer != "" {
		vendor = fp.Match.Manufacturer
	}
	// Device names are never written into the file: it is meant for a public PR.
	body := faceplate.ExportYAML(fp.Layout, vendor, "layout source: "+fp.Source)
	name := strings.NewReplacer("/", "-", `"`, "", "\\", "").Replace(fp.Layout.Model) + ".yaml"
	w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename="+strconv.Quote(name))
	_, _ = w.Write(body)
}

// LayoutChoice is a device's saved layout to start another from (decision 0083).
type LayoutChoice struct {
	DeviceID string            `json:"device_id"`
	Name     string            `json:"name"`
	Ports    int               `json:"ports"`
	Layout   *faceplate.Layout `json:"layout"`
}

// faceplateLayouts is GET /api/faceplates/layouts: the layouts a panel can
// start from, built in (hint files) and saved on devices (decision 0083).
func (s *server) faceplateLayouts(w http.ResponseWriter, r *http.Request) {
	if !s.faceplates(w) {
		return
	}
	ix, ctx, cancel, ok := s.load(w, r)
	if !ok {
		return
	}
	defer cancel()
	saved := []LayoutChoice{}
	fd, okFD := s.data.(FaceplateData)
	fl, okFL := s.data.(faceplateLayouts)
	if okFD && okFL {
		ids, err := fl.FaceplateLayoutDevices(ctx)
		if err != nil {
			s.log.Error("api: faceplate layouts", "err", err)
			writeError(w, http.StatusInternalServerError, "could not read the saved layouts")
			return
		}
		for _, id := range ids {
			d := ix.devices[id]
			o, err := fd.FaceplateOverride(ctx, id)
			if d == nil || err != nil || o == nil || o.Layout == nil {
				continue
			}
			saved = append(saved, LayoutChoice{DeviceID: id, Name: displayName(d), Ports: o.Layout.PortCount(), Layout: o.Layout})
		}
	}
	slices.SortFunc(saved, func(a, b LayoutChoice) int { return strings.Compare(a.Name, b.Name) })
	writeJSON(w, http.StatusOK, map[string]any{"builtin": s.fp.Templates(), "saved": saved})
}

// FaceplateRow is one device in GET /api/faceplates.
type FaceplateRow struct {
	ID          string           `json:"id"`
	Name        string           `json:"name"`
	Kind        model.DeviceKind `json:"kind"`
	Vendor      string           `json:"vendor,omitempty"`
	Model       string           `json:"model,omitempty"`
	ModelCode   string           `json:"model_code,omitempty"`
	Match       *faceplate.Match `json:"match"`
	Source      string           `json:"source"`
	Approximate bool             `json:"approximate"`
	Ports       int              `json:"ports"` // live physical ports
	Placed      int              `json:"placed"`
	Extra       int              `json:"extra"`
	Overridden  bool             `json:"overridden"`
	Gear        string           `json:"gear,omitempty"`     // its model in the gear library (decision 0118)
	HeightU     float64          `json:"height_u,omitempty"` // rack units, from the layout or catalog (0 = unknown)
}

// faceplateList lists every infrastructure device with how its model and
// layout resolved; unmatched models first (they need "choose model").
func (s *server) faceplateList(w http.ResponseWriter, r *http.Request) {
	if !s.faceplates(w) {
		return
	}
	ix, ctx, cancel, ok := s.load(w, r)
	if !ok {
		return
	}
	defer cancel()
	out := []FaceplateRow{}
	for i := range ix.st.Devices {
		d := &ix.st.Devices[i]
		if d.IsGuest() || d.Kind == model.KindClient || !d.Present {
			continue
		}
		live := liveInterfaces(ix, d.ID)
		fp := s.fp.Resolve(ctx, fpDevice(d), live, false)
		row := FaceplateRow{ID: d.ID, Name: displayName(d), Kind: d.Kind, Vendor: d.Vendor, Model: d.Model,
			ModelCode: d.ModelCode, Match: fp.Match, Source: fp.Source, Approximate: fp.Approximate,
			Extra: len(fp.Extra), Overridden: fp.Override != nil, Gear: fp.Gear, HeightU: fp.HeightU}
		for _, x := range live {
			if x.Name != "" && x.Kind.IsPhysical() {
				row.Ports++
			}
		}
		for _, b := range fp.Groups {
			for _, p := range b.Ports {
				if p.Interface != "" {
					row.Placed++
				}
			}
		}
		out = append(out, row)
	}
	slices.SortFunc(out, func(a, b FaceplateRow) int {
		if (a.Match == nil) != (b.Match == nil) {
			if a.Match == nil {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	writeJSON(w, http.StatusOK, map[string]any{"devices": out, "catalog": s.fp.Catalog.Source})
}

// CatalogEntry is a device type in search results.
type CatalogEntry struct {
	Slug         string  `json:"slug"`
	Manufacturer string  `json:"manufacturer"`
	Model        string  `json:"model"`
	PartNumber   string  `json:"part_number,omitempty"`
	UHeight      float64 `json:"u_height"`
	Ports        int     `json:"ports"`
}

func (s *server) catalogSearch(w http.ResponseWriter, r *http.Request) {
	if !s.faceplates(w) {
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	vendor := strings.TrimSpace(r.URL.Query().Get("vendor"))
	if len(q) < 2 || len(q) > 100 || len(vendor) > 100 {
		writeError(w, http.StatusBadRequest, "q must be 2–100 characters")
		return
	}
	out := []CatalogEntry{}
	for _, t := range s.fp.Catalog.Search(vendor, q, 30) {
		out = append(out, CatalogEntry{Slug: t.Slug, Manufacturer: t.Manufacturer, Model: t.Model,
			PartNumber: t.PartNumber, UHeight: t.UHeight, Ports: len(t.Interfaces)})
	}
	writeJSON(w, http.StatusOK, map[string]any{"types": out})
}
