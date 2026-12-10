package api

import (
	"context"
	"encoding/csv"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// M30: the inventory export has one row per device the list shows, with
// where each one is (rack and units, floor, the switch port it's cabled to,
// its host), and opens as a plain spreadsheet / Markdown table.
func TestDeviceExport(t *testing.T) {
	st, state := labStore(t)
	ctx := context.Background()
	var sw, srv string // a switch, and a server cabled to one
	for _, d := range state.Devices {
		if d.Kind == model.KindSwitch && sw == "" {
			sw = d.ID
		}
	}
	for _, l := range state.Links {
		for _, e := range [][2]model.Endpoint{{l.A, l.B}, {l.B, l.A}} {
			for _, d := range state.Devices {
				if d.ID == e[0].DeviceID && d.Kind == model.KindServer && !d.IsGuest() && srv == "" {
					for _, f := range state.Devices {
						if f.ID == e[1].DeviceID && f.Kind == model.KindSwitch {
							srv = d.ID
						}
					}
				}
			}
		}
	}
	if sw == "" || srv == "" {
		t.Fatalf("the recorded lab has no switch (%q) or no server cabled to one (%q)", sw, srv)
	}
	rack, err := st.AddRack(ctx, "R1", 42, 19)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddRackItem(ctx, store.RackItem{RackID: rack, Kind: "switch", DeviceID: sw, Position: 10, Height: 2}); err != nil {
		t.Fatal(err)
	}
	floor, err := st.AddFloor(ctx, "Ground", 12, 8)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddFloorItem(ctx, store.FloorItem{FloorID: floor, Kind: "rack", RackID: rack, X: 1, Y: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddFloorItem(ctx, store.FloorItem{FloorID: floor, Kind: "device", DeviceID: srv, X: 2, Y: 2}); err != nil {
		t.Fatal(err)
	}
	u := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}}).URL

	_, body := do(t, nil, "GET", u+"/api/devices", "")
	list := decode[struct{ Devices []DeviceDTO }](t, body).Devices

	resp, body := do(t, nil, "GET", u+"/api/devices.csv", "")
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/csv") ||
		!strings.Contains(resp.Header.Get("Content-Disposition"), `filename="rackward-devices-`) {
		t.Fatalf("csv: %d %v", resp.StatusCode, resp.Header)
	}
	if !strings.HasPrefix(body, "\uFEFF") {
		t.Error("csv: no UTF-8 byte order mark (a spreadsheet would misread accents)")
	}
	recs, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(body, "\uFEFF"))).ReadAll()
	if err != nil {
		t.Fatalf("csv doesn't parse: %v", err)
	}
	if len(recs) != len(list)+1 || !slices.Equal(recs[0], exportColumns) {
		t.Fatalf("csv: %d rows for %d devices, header %v", len(recs)-1, len(list), recs[0])
	}
	col := func(name string) int { return slices.Index(exportColumns, name) }
	byID := map[string][]string{}
	guests := 0
	for _, r := range recs[1:] {
		if len(r) != len(exportColumns) {
			t.Fatalf("row with %d cells: %v", len(r), r)
		}
		byID[r[col("ID")]] = r
		if r[col("Host")] != "" {
			guests++
		}
	}
	if len(byID) != len(list) {
		t.Errorf("csv: %d distinct devices, want %d (one row each)", len(byID), len(list))
	}
	if got := byID[sw][col("Rack")]; got != "R1 · U10–11" {
		t.Errorf("switch rack = %q", got)
	}
	if byID[sw][col("Floor")] != "Ground" || byID[srv][col("Floor")] != "Ground" {
		t.Errorf("floors: switch %q (its rack is on the floor), server %q (placed)", byID[sw][col("Floor")], byID[srv][col("Floor")])
	}
	if c := byID[srv][col("Connected to")]; c == "" || strings.Contains(c, "port unknown; port unknown") {
		t.Errorf("server connected to = %q", c)
	}
	if guests == 0 {
		t.Error("no guest row names its host")
	}
	for _, r := range recs[1:] {
		if r[col("Name")] == "" || r[col("Kind")] == "" || r[col("Status")] == "" {
			t.Errorf("row without name, kind or status: %v", r)
		}
	}

	// Filters are the list's: without guests, fewer rows.
	_, body = do(t, nil, "GET", u+"/api/devices.csv?guests=false", "")
	if n, _ := csv.NewReader(strings.NewReader(strings.TrimPrefix(body, "\uFEFF"))).ReadAll(); len(n) != len(recs)-guests {
		t.Errorf("guests=false: %d rows, want %d", len(n), len(recs)-guests)
	}

	resp, body = do(t, nil, "GET", u+"/api/devices.md", "")
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/markdown") {
		t.Fatalf("md: %d %v", resp.StatusCode, resp.Header)
	}
	lines := strings.Split(strings.TrimSpace(body), "\n")
	var table []string
	for _, l := range lines {
		if strings.HasPrefix(l, "|") {
			table = append(table, l)
		}
	}
	if len(table) != len(list)+2 {
		t.Errorf("md: %d table lines for %d devices", len(table), len(list))
	}
	for _, l := range table {
		if n := strings.Count(strings.ReplaceAll(l, `\|`, ""), "|"); n != len(exportColumns)+1 {
			t.Errorf("md: a line with %d cell borders: %s", n, l)
			break
		}
	}
}

func TestExportCells(t *testing.T) {
	for in, want := range map[string]string{"=HYPERLINK(1)": "'=HYPERLINK(1)", "+1": "'+1", "@x": "'@x", "-2": "'-2",
		"sw-core-01": "sw-core-01", "": ""} {
		if got := csvCell(in); got != want {
			t.Errorf("csvCell(%q) = %q, want %q", in, got, want)
		}
	}
	if got := mdCell("a|b\nc <b>"); got != `a\|b c &lt;b>` {
		t.Errorf("mdCell = %q", got)
	}
	b := string(devicesMarkdown([]exportRow{{"x|y"}}, time.Date(2026, 1, 2, 3, 4, 0, 0, time.UTC)))
	if !strings.Contains(b, "1 devices · exported from Rackward 2026-01-02 03:04 UTC") || !strings.Contains(b, `| x\|y |`) {
		t.Errorf("markdown:\n%s", b)
	}
}

// M30: with services.checks off the Services list and the device page say so.
func TestChecksOffShown(t *testing.T) {
	st, state := labStore(t)
	for _, off := range []bool{false, true} {
		u := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}, ChecksOff: off}).URL
		_, body := do(t, nil, "GET", u+"/api/services", "")
		if got := decode[ServiceList](t, body).ChecksOff; got != off {
			t.Errorf("services checks_off = %v, want %v", got, off)
		}
		_, body = do(t, nil, "GET", u+"/api/devices/"+state.Devices[0].ID, "")
		if got := decode[DeviceDetail](t, body).ChecksOff; got != off {
			t.Errorf("device checks_off = %v, want %v", got, off)
		}
	}
}
