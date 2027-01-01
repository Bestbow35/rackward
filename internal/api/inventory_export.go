package api

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// Device inventory export (M30): GET /api/devices.csv and /api/devices.md,
// one row per device, with the same filters as GET /api/devices. Readable with
// a read token. Nothing here is a secret: it's what the device pages show.

// exportColumns are the export's columns, in order.
var exportColumns = []string{"Name", "Kind", "Vendor", "Model", "Serial", "Addresses", "MACs", "Rack", "Floor",
	"Connected to", "Host", "Sources", "Status", "Last seen", "ID"}

// exportRow is one device in the export, one string per column.
type exportRow [15]string

// networkKinds are the devices other devices plug into: for them, "Connected
// to" lists only their links to other network devices (uplinks), not every
// client on their ports.
var networkKinds = []model.DeviceKind{model.KindSwitch, model.KindRouter, model.KindAP, model.KindUnmanaged}

// exportPlaces are where devices are: rack and units, and floor.
type exportPlaces struct {
	rack  map[string]string // device → "Rack A · U12" (or "U12–13"), "Living room · TV stand"
	floor map[string]string // device → floor name (placed on it, or in a rack placed on it)
}

func (s *server) exportPlaces(ctx context.Context) (exportPlaces, error) {
	p := exportPlaces{rack: map[string]string{}, floor: map[string]string{}}
	rackOf := map[int64][]string{} // rack → its devices
	if rd, ok := s.data.(RackData); ok {
		racks, rooms, err := racksAndRooms(ctx, rd)
		if err != nil {
			return p, fmt.Errorf("load racks: %w", err)
		}
		for _, rk := range racks {
			for _, it := range rk.Items {
				if it.DeviceID == "" {
					continue
				}
				u := "U" + strconv.Itoa(it.Position)
				if it.Height > 1 {
					u += "–" + strconv.Itoa(it.Position+it.Height-1)
				}
				if rk.Form != "" {
					u = rk.Where(it)
				}
				p.rack[it.DeviceID] = rk.Name + " · " + u
				rackOf[rk.ID] = append(rackOf[rk.ID], it.DeviceID)
			}
		}
		placedGear(nil, rooms, func(it store.RackItem, where string) {
			if it.DeviceID != "" {
				p.rack[it.DeviceID] = where
			}
		})
	}
	if fd, ok := s.data.(FloorData); ok {
		floors, err := fd.Floors(ctx)
		if err != nil {
			return p, fmt.Errorf("load floors: %w", err)
		}
		for _, f := range floors {
			for _, it := range f.Items {
				switch {
				case it.DeviceID != "":
					p.floor[it.DeviceID] = f.Name
				case it.Kind == "rack" && it.RackID != 0:
					for _, id := range rackOf[it.RackID] {
						if _, set := p.floor[id]; !set {
							p.floor[id] = f.Name
						}
					}
				}
			}
		}
	}
	return p, nil
}

// exportRows builds the rows for the devices list.
func (s *server) exportRows(ix *index, list []DeviceDTO, places exportPlaces) []exportRow {
	addrs := map[string][]string{}
	for _, a := range ix.st.Addresses {
		if a.DeviceID != "" && a.IP != "" && !slices.Contains(addrs[a.DeviceID], a.IP) {
			addrs[a.DeviceID] = append(addrs[a.DeviceID], a.IP)
		}
	}
	wifi := map[string]string{}
	for _, w := range ix.wireless(func(string, string) bool { return true }) {
		wifi[w.DeviceID] = w.APName + " (Wi-Fi)"
	}
	rows := make([]exportRow, 0, len(list))
	for _, dto := range list {
		d := ix.devices[dto.ID]
		if d == nil {
			continue
		}
		kind := string(d.Kind)
		if d.GuestKind != "" {
			kind += " (" + string(d.GuestKind) + ")"
		}
		mdl := dto.ModelName
		if mdl == "" {
			mdl = d.Model
		}
		var ips []string
		if d.MgmtIP != "" {
			ips = append(ips, d.MgmtIP)
		}
		for _, ip := range addrs[d.ID] {
			if !slices.Contains(ips, ip) {
				ips = append(ips, ip)
			}
		}
		var conn []string
		network := slices.Contains(networkKinds, d.Kind)
		for _, l := range ix.deviceLinks(d.ID) {
			far := ix.devices[l.Remote.DeviceID]
			if far == nil || far.IsGuest() || (network && !slices.Contains(networkKinds, far.Kind)) {
				continue
			}
			port := l.Remote.Label
			if port == "" {
				port = "port unknown"
			}
			conn = append(conn, l.RemoteName+" "+port)
		}
		slices.Sort(conn)
		if w := wifi[d.ID]; w != "" {
			conn = append(conn, w)
		}
		host := ""
		if p := ix.devices[d.ParentID]; p != nil && d.IsGuest() {
			host = displayName(p)
		}
		status := string(dto.Status)
		if !d.Present {
			status = "gone"
		}
		seen := ""
		if !d.LastSeen.IsZero() {
			seen = d.LastSeen.UTC().Format(time.RFC3339)
		}
		rows = append(rows, exportRow{dto.Name, kind, d.Vendor, mdl, d.Serial, strings.Join(ips, " "),
			strings.Join(d.MACs, " "), places.rack[d.ID], places.floor[d.ID], strings.Join(conn, "; "), host,
			strings.Join(d.Sources, " "), status, seen, d.ID})
	}
	return rows
}

// deviceExport serves the export as CSV or Markdown.
func (s *server) deviceExport(format string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ix, ctx, cancel, ok := s.load(w, r)
		if !ok {
			return
		}
		defer cancel()
		places, err := s.exportPlaces(ctx)
		if err != nil {
			s.log.Error("api: device export", "err", err)
			writeError(w, http.StatusInternalServerError, "could not read racks and floor plans")
			return
		}
		rows := s.exportRows(ix, s.filterDevices(r, ix), places)
		now := time.Now().UTC()
		name := "rackward-devices-" + now.Format("2006-01-02")
		var body []byte
		switch format {
		case "csv":
			body = devicesCSV(rows)
			w.Header().Set("Content-Type", "text/csv; charset=utf-8")
			name += ".csv"
		default:
			body = devicesMarkdown(rows, now)
			w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
			name += ".md"
		}
		w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(body)
	}
}

// devicesCSV is the rows as RFC 4180 CSV with a UTF-8 byte order mark, so a
// spreadsheet reads names with accents right. A cell that a spreadsheet would
// run as a formula (=, +, -, @ first) gets a leading apostrophe: names come
// from the network, and one may be chosen to be a formula.
func devicesCSV(rows []exportRow) []byte {
	var b bytes.Buffer
	b.WriteString("\uFEFF")
	cw := csv.NewWriter(&b)
	cw.UseCRLF = true
	_ = cw.Write(exportColumns)
	for _, r := range rows {
		rec := make([]string, len(r))
		for i, c := range r {
			rec[i] = csvCell(c)
		}
		_ = cw.Write(rec)
	}
	cw.Flush()
	return b.Bytes()
}

func csvCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// devicesMarkdown is the rows as one Markdown table under a heading.
func devicesMarkdown(rows []exportRow, now time.Time) []byte {
	var b bytes.Buffer
	fmt.Fprintf(&b, "# Devices\n\n%d devices · exported from Rackward %s UTC\n\n", len(rows), now.Format("2006-01-02 15:04"))
	b.WriteString("| " + strings.Join(exportColumns, " | ") + " |\n")
	b.WriteString(strings.Repeat("|---", len(exportColumns)) + "|\n")
	for _, r := range rows {
		cells := make([]string, len(r))
		for i, c := range r {
			cells[i] = mdCell(c)
		}
		b.WriteString("| " + strings.Join(cells, " | ") + " |\n")
	}
	return b.Bytes()
}

// mdCell keeps a value inside its table cell and plain: pipes and
// backslashes escaped, line breaks made spaces, no HTML.
func mdCell(s string) string {
	s = strings.NewReplacer("\\", "\\\\", "|", "\\|", "\r", " ", "\n", " ", "<", "&lt;").Replace(s)
	return strings.TrimSpace(s)
}
