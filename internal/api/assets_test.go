package api

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/assets"
	"github.com/Bestbow35/rackward/internal/model"
)

func TestAssetsAPI(t *testing.T) {
	st, state := labStore(t)
	changed := 0
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}, Power: PowerSetup{Currency: "EUR"},
		Assets: AssetsSetup{Changed: func() { changed++ }}})
	var sw string
	for _, d := range state.Devices {
		if d.Kind == model.KindSwitch && d.Present && sw == "" {
			sw = d.ID
		}
	}
	soon := time.Now().AddDate(0, 0, 10).Format(time.DateOnly)
	resp, body := do(t, nil, http.MethodPost, srv.URL+"/api/assets",
		`{"device_id":"`+sw+`","name":"core switch","purchased":"2024-01-15","price_cents":45900,"warranty_until":"`+soon+`"}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("add: %d %s", resp.StatusCode, body)
	}
	id := decode[struct{ ID int64 }](t, body).ID
	resp, body = do(t, nil, http.MethodPost, srv.URL+"/api/assets", `{"name":"SFP+ module","status":"spare","quantity":3,"price_cents":2000,"bin":"A1"}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("add spare: %d %s", resp.StatusCode, body)
	}
	if resp, body = do(t, nil, http.MethodPost, srv.URL+"/api/assets", `{"device_id":"`+sw+`","name":"twice"}`); resp.StatusCode != http.StatusConflict {
		t.Errorf("second record: %d %s", resp.StatusCode, body)
	}
	if resp, _ = do(t, nil, http.MethodPost, srv.URL+"/api/assets", `{"name":"x","purchased":"yesterday"}`); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("bad date: %d", resp.StatusCode)
	}
	if resp, _ = do(t, nil, http.MethodPut, srv.URL+"/api/assets/settings", `{"warranty_window_days":14,"currency":"CHF"}`); resp.StatusCode != http.StatusNoContent {
		t.Errorf("settings: %d", resp.StatusCode)
	}
	if resp, _ = do(t, nil, http.MethodPut, srv.URL+"/api/assets/settings", `{"warranty_window_days":0}`); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("bad window: %d", resp.StatusCode)
	}
	if changed != 3 {
		t.Errorf("watch told %d times", changed)
	}

	_, body = do(t, nil, http.MethodGet, srv.URL+"/api/assets", "")
	rep := decode[AssetsReport](t, body)
	if rep.Currency != "CHF" || rep.WarrantyDays != 14 || len(rep.Items) != 2 {
		t.Fatalf("report %+v", rep)
	}
	if rep.Totals.Owned.Cents != 45900+6000 || rep.Totals.Owned.Units != 4 {
		t.Errorf("totals %+v", rep.Totals)
	}
	if len(rep.Warranties) != 1 || rep.Warranties[0] != id || rep.Counts.WarrantyEnding != 1 {
		t.Errorf("warranties %v %+v", rep.Warranties, rep.Counts)
	}
	for _, it := range rep.Items {
		if it.ID == id && (it.DeviceName == "" || it.DeviceGone || it.Warranty != "ending") {
			t.Errorf("switch item %+v", it)
		}
	}
	for _, d := range rep.Untracked {
		if d.ID == sw {
			t.Error("a tracked device is listed as untracked")
		}
	}
	if len(rep.Untracked) == 0 || len(rep.Bins) != 1 {
		t.Errorf("untracked %d bins %+v", len(rep.Untracked), rep.Bins)
	}

	if resp, _ = do(t, nil, http.MethodPut, srv.URL+"/api/assets/999", `{"name":"x"}`); resp.StatusCode != http.StatusNotFound {
		t.Errorf("put missing: %d", resp.StatusCode)
	}
	if resp, _ = do(t, nil, http.MethodDelete, srv.URL+"/api/assets/"+itoa(id), ""); resp.StatusCode != http.StatusNoContent {
		t.Errorf("delete: %d", resp.StatusCode)
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// Issue 28: an end of life the user is fine with leaves Home's count, stays on the page, and comes back when its date changes.
func TestAcceptEndOfLife(t *testing.T) {
	st, _ := labStore(t)
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}})
	past := time.Now().AddDate(0, 0, -30).Format(time.DateOnly)
	asset := func(eol string) string { return `{"name":"old camera","eol":"` + eol + `","note":"bought used"}` }
	_, body := do(t, nil, http.MethodPost, srv.URL+"/api/assets", asset(past))
	u := fmt.Sprintf("%s/api/assets/%d", srv.URL, decode[struct{ ID int64 }](t, body).ID)
	put := func(url, body string, want int) {
		t.Helper()
		if resp, b := do(t, nil, http.MethodPut, url, body); resp.StatusCode != want {
			t.Errorf("%s: %d %s", body, resp.StatusCode, b)
		}
	}
	check := func(when string, home, accepted int, lapsed string) assets.Item {
		t.Helper()
		_, b := do(t, nil, http.MethodGet, srv.URL+"/api/summary", "")
		sum := decode[struct {
			Assets struct {
				Past int `json:"eol_past"`
			} `json:"assets"`
		}](t, b)
		_, b = do(t, nil, http.MethodGet, srv.URL+"/api/assets", "")
		rep := decode[AssetsReport](t, b)
		it := rep.Items[0]
		if sum.Assets.Past != home || rep.Counts.EOLPast != home || rep.Counts.EOLAccepted != accepted || it.EOLLapsed != lapsed || it.EOLState != "ended" || len(rep.EndOfLife) != 1 {
			t.Errorf("%s: Home %d, page %+v, asset %+v", when, sum.Assets.Past, rep.Counts, it)
		}
		return it
	}
	check("before", 1, 0, "")
	day := func(n int) string { return time.Now().AddDate(0, 0, n).Format(time.DateOnly) }
	put(u+"/eol-accepted", `{"accepted":true,"note":" Isolated VLAN, no internet access ","review":"`+day(365)+`"}`, http.StatusNoContent)
	if a := check("accepted", 0, 1, "").EOLAccepted; a == nil || a.Note != "Isolated VLAN, no internet access" || a.For != past || a.Review != day(365) || a.By != "" || a.At.IsZero() {
		t.Errorf("accepted = %+v", a)
	}
	// Changing something else keeps it; another end-of-life date asks again, and the old one back holds again.
	put(u, strings.Replace(asset(past), "bought used", "in the shed", 1), http.StatusNoContent)
	check("edited", 0, 1, "")
	put(u, asset(day(-10)), http.StatusNoContent)
	check("another date", 1, 0, assets.LapsedDate)
	put(u, asset(past), http.StatusNoContent)
	check("the date back", 0, 1, "")
	put(u+"/eol-accepted", `{"accepted":false}`, http.StatusNoContent)
	if a := check("taken back", 1, 0, "").EOLAccepted; a != nil {
		t.Errorf("still accepted: %+v", a)
	}
	put(u+"/eol-accepted", `{"accepted":true,"review":"`+day(0)+`"}`, http.StatusBadRequest)
	put(u+"/eol-accepted", `{"accepted":true,"review":"soon"}`, http.StatusBadRequest)
	put(u+"/eol-accepted", `{"accepted":true,"note":"`+strings.Repeat("x", 501)+`"}`, http.StatusBadRequest)
	put(srv.URL+"/api/assets/999/eol-accepted", `{"accepted":true}`, http.StatusNotFound)
	put(u, asset(""), http.StatusNoContent)
	put(u+"/eol-accepted", `{"accepted":true}`, http.StatusBadRequest)
}

func TestLabelsAPI(t *testing.T) {
	st, _ := labStore(t)
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}})
	_, body := do(t, nil, http.MethodGet, srv.URL+"/api/labels/options", "")
	opt := decode[LabelOptions](t, body)
	if len(opt.Sizes) < 10 || len(opt.Devices) == 0 || len(opt.Cables) == 0 || len(opt.Ports) == 0 {
		t.Fatalf("options: %d sizes, %d devices, %d cables, %d port lists", len(opt.Sizes), len(opt.Devices), len(opt.Cables), len(opt.Ports))
	}
	// A cable's ports know what's at the far end.
	c := opt.Cables[0]
	var sw string
	var peer string
	for _, cb := range opt.Cables {
		if cb.A.Iface != "" && cb.B.Iface != "" {
			c = cb
			break
		}
	}
	for _, p := range opt.Ports[c.A.DeviceID] {
		if p.Iface == c.A.Iface {
			sw, peer = c.A.DeviceID, p.Peer
		}
	}
	if sw == "" || peer == "" || !strings.HasPrefix(peer, c.B.Device) {
		t.Errorf("cable %+v: port peer %q", c, peer)
	}
	if c.Tag == "" || len(c.Tag) > 5 {
		t.Errorf("tag %q", c.Tag)
	}

	req := `{"size":"dk-11201","base":"http://10.0.0.5:8080/","devices":["` + opt.Devices[0].ID + `"],"cables":["` + c.ID + `"],"ports":["` + sw + `|` + c.A.Iface + `"]}`
	resp, body := do(t, nil, http.MethodPost, srv.URL+"/api/labels", req)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("layout: %d %s", resp.StatusCode, body)
	}
	got := decode[struct {
		Labels []struct {
			Kind  string
			QR    *struct{ Link string }
			Lines []struct{ Text string }
		}
	}](t, body)
	if len(got.Labels) != 4 || got.Labels[0].Kind != "device" || got.Labels[1].Kind != "cable" || got.Labels[3].Kind != "port" {
		t.Fatalf("labels %+v", got.Labels)
	}
	if q := got.Labels[0].QR; q == nil || q.Link != "http://10.0.0.5:8080/d/"+opt.Devices[0].ID {
		t.Errorf("device QR %+v", q)
	}
	if got.Labels[1].QR != nil {
		t.Error("a cable QR by default")
	}

	resp, body = do(t, nil, http.MethodPost, srv.URL+"/api/labels.pdf", strings.Replace(req, `"size":"dk-11201"`, `"size":"dymo-99010","sheet":"a4"`, 1))
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "application/pdf" || !strings.HasPrefix(body, "%PDF") {
		t.Errorf("pdf: %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	for _, bad := range []string{
		`{"size":"a7"}`,
		`{"size":"dk-11201","devices":["nope"]}`,
		`{"size":"dk-11201","base":"javascript:alert(1)","devices":["` + opt.Devices[0].ID + `"]}`,
		`{"size":"dk-11201","qr":"some"}`,
		`{"size":"custom","w":3,"h":3}`,
	} {
		if resp, body := do(t, nil, http.MethodPost, srv.URL+"/api/labels", bad); resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: %d %s", bad, resp.StatusCode, body)
		}
	}

	// server.base_url wins over what the browser sends.
	srv2 := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}, BaseURL: "https://rackward.example.lan/"})
	_, body = do(t, nil, http.MethodPost, srv2.URL+"/api/labels", `{"size":"tze-24","base":"http://other","devices":["`+opt.Devices[0].ID+`"]}`)
	if !strings.Contains(body, `"link":"https://rackward.example.lan/d/`) {
		t.Errorf("base_url: %s", body)
	}
}

// The QR code's short link opens the device page (or its port), and nothing else.
func TestDeviceShortLink(t *testing.T) {
	srv := apiServer(t, Deps{Auth: AuthConfig{Mode: AuthPassword}})
	noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, _ := do(t, noFollow, http.MethodGet, srv.URL+"/d/dev_0a1b2c", "")
	if resp.StatusCode != http.StatusFound || resp.Header.Get("Location") != "/#/device/dev_0a1b2c" {
		t.Errorf("redirect %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	resp, _ = do(t, noFollow, http.MethodGet, srv.URL+"/d/dev_0a1b2c?p=Port%207", "")
	if resp.Header.Get("Location") != "/#/device/dev_0a1b2c/Port%207" {
		t.Errorf("port %q", resp.Header.Get("Location"))
	}
	for _, bad := range []string{"/d/%2F%2Fevil.example", "/d/a%5Cb", "/d/" + strings.Repeat("x", 200)} {
		if resp, _ := do(t, noFollow, http.MethodGet, srv.URL+bad, ""); resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s: %d %q", bad, resp.StatusCode, resp.Header.Get("Location"))
		}
	}
}
