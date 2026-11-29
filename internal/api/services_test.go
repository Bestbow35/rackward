package api

import (
	"context"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

func TestServicesAPI(t *testing.T) {
	ctx := context.Background()
	st, state := labStore(t)
	var guest, host string
	for _, d := range state.Devices {
		if d.GuestID == "100" {
			guest, host = d.ID, d.ParentID
		}
	}
	if guest == "" || host == "" {
		t.Fatal("lab guest 100 not found")
	}
	if _, err := st.SaveDiscovered(ctx, []store.Discovered{
		{DeviceID: guest, Name: "SSH", Port: 22, Protocol: "tcp", Kind: "tcp", Target: "10.0.2.18:22"},
		{DeviceID: guest, Name: "HTTP :3000", Port: 3000, Protocol: "http", Kind: "http", Target: "http://10.0.2.18:3000/"},
	}, time.Now(), 60, 5); err != nil {
		t.Fatal(err)
	}
	svcs, _ := st.Services(ctx)
	web := svcs[1]
	// 9 ok + 1 failure in the current hour, 10 ok two hours ago, 1 fail 3 days ago.
	now := time.Now().UTC()
	var outs []store.Outcome
	add := func(at time.Time, ok bool) {
		outs = append(outs, store.Outcome{CheckID: web.Check.ID, TS: at, OK: ok, LatencyMS: 2, Status: "up", Detail: "HTTP 200"})
	}
	cur := now.Truncate(time.Hour)
	for i := 0; i < 9; i++ {
		add(cur.Add(time.Duration(i)*time.Second), true)
	}
	add(cur.Add(10*time.Second), false)
	for i := 0; i < 10; i++ {
		add(cur.Add(-2*time.Hour+time.Duration(i)*time.Second), true)
	}
	add(cur.Add(-72*time.Hour), false)
	if _, err := st.SaveCheckResults(ctx, outs, []model.Event{{TS: now, Kind: model.EventServiceDown, DeviceID: guest,
		ServiceID: strconv.FormatInt(web.ID, 10), Summary: "x"}}); err != nil {
		t.Fatal(err)
	}

	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}})

	resp, body := do(t, nil, "GET", srv.URL+"/api/services", "")
	if resp.StatusCode != 200 {
		t.Fatalf("list: %d %s", resp.StatusCode, body)
	}
	list := decode[ServiceList](t, body)
	if list.Window != "24h" || len(list.Services) != 2 || list.Summary.Up != 1 || list.Summary.Unknown != 1 {
		t.Fatalf("list = %+v", list)
	}
	w := list.Services[1]
	if w.ID != web.ID || w.DeviceID != guest || w.DeviceName == "" || len(w.Bars) != 24 {
		t.Fatalf("web = %+v", w)
	}
	if p := w.Uptime["24h"]; p == nil || *p != 95 { // 19 of 20
		t.Fatalf("24h uptime = %v", p)
	}
	if p := w.Uptime["7d"]; p == nil || int(*p*100) != 9047 { // 19 of 21
		t.Fatalf("7d uptime = %v", *p)
	}
	last := w.Bars[23]
	if last.OK != 9 || last.Fail != 1 || last.Pct == nil || *last.Pct != 90 || w.Bars[0].Pct != nil {
		t.Fatalf("bars: last %+v first %+v", last, w.Bars[0])
	}
	if list.Services[0].Uptime["24h"] != nil {
		t.Fatal("no results must be null, not 0 or 100")
	}

	_, body = do(t, nil, "GET", srv.URL+"/api/services?window=30d", "")
	if l := decode[ServiceList](t, body); len(l.Services[1].Bars) != 30 {
		t.Fatalf("30d bars = %d", len(l.Services[1].Bars))
	}
	if resp, _ := do(t, nil, "GET", srv.URL+"/api/services?window=1y", ""); resp.StatusCode != 400 {
		t.Fatalf("bad window: %d", resp.StatusCode)
	}

	// Detail with results.
	resp, body = do(t, nil, "GET", srv.URL+"/api/services/"+strconv.FormatInt(web.ID, 10)+"?window=7d", "")
	if resp.StatusCode != 200 {
		t.Fatalf("detail: %d %s", resp.StatusCode, body)
	}
	det := decode[ServiceDetail](t, body)
	if len(det.Results) != 21 || len(det.Bars) != 7 || det.Window != "7d" {
		t.Fatalf("detail: %d results, %d bars", len(det.Results), len(det.Bars))
	}
	for _, path := range []string{"/api/services/9999", "/api/services/abc"} {
		if resp, _ := do(t, nil, "GET", srv.URL+path, ""); resp.StatusCode != 404 {
			t.Fatalf("%s: %d", path, resp.StatusCode)
		}
	}

	// Edit.
	u := srv.URL + "/api/services/" + strconv.FormatInt(web.ID, 10)
	for _, bad := range []string{
		`{"kind":"tcp","target":"not-a-hostport"}`, `{"kind":"ftp"}`, `{"expect":"abc"}`,
		`{"interval_s":2}`, `{"timeout_s":60}`, `{"nope":1}`,
	} {
		if resp, body := do(t, nil, "PUT", u, bad); resp.StatusCode != 400 {
			t.Errorf("%s: %d %s", bad, resp.StatusCode, body)
		}
	}
	resp, body = do(t, nil, "PUT", u, `{"target":"http://app.lab.example:3000/health","expect":"200"}`)
	if resp.StatusCode != 200 {
		t.Fatalf("edit: %d %s", resp.StatusCode, body)
	}
	if d := decode[ServiceDetail](t, body); d.Check.Target != "http://app.lab.example:3000/health" || !d.Check.Manual || d.Check.Expect != "200" {
		t.Fatalf("edited = %+v", d.Check)
	}
	resp, body = do(t, nil, "PUT", u, `{"enabled":false}`)
	if d := decode[ServiceDetail](t, body); resp.StatusCode != 200 || d.Check.Enabled || d.Check.Status != "paused" {
		t.Fatalf("disable: %d %+v", resp.StatusCode, d.Check)
	}

	// The device page lists services, on the guest and on its host.
	for _, id := range []string{guest, host} {
		_, body = do(t, nil, "GET", srv.URL+"/api/devices/"+id, "")
		if d := decode[DeviceDetail](t, body); len(d.Services) != 2 || len(d.Services[0].Bars) != 24 {
			t.Fatalf("device %s services = %+v", id, d.Services)
		}
	}

	// Manual services are edited in the config, not here.
	if err := st.SyncManualServices(ctx, []store.ManualService{{Name: "ping", Kind: "icmp", Target: "10.0.0.1", IntervalS: 60, TimeoutS: 5}}); err != nil {
		t.Fatal(err)
	}
	svcs, _ = st.Services(ctx)
	for _, v := range svcs {
		if v.Source == store.ServiceManual {
			mu := srv.URL + "/api/services/" + strconv.FormatInt(v.ID, 10)
			if resp, _ := do(t, nil, "PUT", mu, `{"target":"10.0.0.2"}`); resp.StatusCode != http.StatusConflict {
				t.Fatalf("manual edit: %d", resp.StatusCode)
			}
			if resp, _ := do(t, nil, "PUT", mu, `{"enabled":false}`); resp.StatusCode != 200 {
				t.Fatalf("manual disable: %d", resp.StatusCode)
			}
		}
	}

	// Remove a discovered service: gone, then 404.
	resp, body = do(t, nil, "DELETE", srv.URL+"/api/services/"+strconv.FormatInt(web.ID, 10), "")
	if resp.StatusCode != 200 {
		t.Fatalf("delete: %d %s", resp.StatusCode, body)
	}
	if resp, _ := do(t, nil, "DELETE", srv.URL+"/api/services/"+strconv.FormatInt(web.ID, 10), ""); resp.StatusCode != 404 {
		t.Fatalf("delete again: %d", resp.StatusCode)
	}
}
