package store

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
)

// cycleOnce stores the scrubbed lab recordings as one cycle and returns the state.
func cycleOnce(t *testing.T, s *Store, now time.Time) *diff.State {
	t.Helper()
	ctx := context.Background()
	next, evs := diff.Diff(&diff.State{}, labResult(t), diff.Options{Now: now, GoneAfter: 2})
	if _, err := s.SaveCycle(ctx, next, evs, nil); err != nil {
		t.Fatal(err)
	}
	st, err := s.LoadState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func guestID(t *testing.T, st *diff.State, guestID string) string {
	t.Helper()
	for _, d := range st.Devices {
		if d.GuestID == guestID {
			return d.ID
		}
	}
	t.Fatalf("no guest %s", guestID)
	return ""
}

func TestServiceHintsRoundTrip(t *testing.T) {
	st := cycleOnce(t, open(t), time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC))
	if len(st.Services) != 9 {
		t.Fatalf("hints = %d: %+v", len(st.Services), st.Services)
	}
	g := guestID(t, st, "121")
	found := false
	for _, v := range st.Services {
		if v.DeviceID == g && v.Port == 5006 && v.Protocol == "https" && v.Source == "proxmox" {
			found = true
		}
	}
	if !found {
		t.Fatalf("lxc 121's https:5006 hint missing: %+v", st.Services)
	}
	// Guest addresses from Proxmox reach the stored state too.
	n := 0
	for _, a := range st.Addresses {
		if a.DeviceID == g && a.Source == "proxmox" {
			n++
		}
	}
	if n == 0 {
		t.Fatal("lxc 121 has no Proxmox address")
	}
}

func TestServicesDiscoveredChecksAndRollups(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	t0 := time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)
	st := cycleOnce(t, s, t0)
	g := guestID(t, st, "100")

	found := []Discovered{
		{DeviceID: g, Name: "SSH", Port: 22, Protocol: "tcp", Kind: "tcp", Target: "10.0.2.18:22"},
		{DeviceID: g, Name: "HTTP :3000", Port: 3000, Protocol: "http", Kind: "http", Target: "http://10.0.2.18:3000/"},
	}
	added, err := s.SaveDiscovered(ctx, found, t0, 60, 5)
	if err != nil || len(added) != 2 {
		t.Fatalf("added %v, %v", added, err)
	}
	// Same again: nothing new, last_seen moves.
	if added, err := s.SaveDiscovered(ctx, found, t0.Add(time.Hour), 60, 5); err != nil || len(added) != 0 {
		t.Fatalf("second pass added %v, %v", added, err)
	}
	svcs, err := s.Services(ctx)
	if err != nil || len(svcs) != 2 {
		t.Fatalf("services %+v %v", svcs, err)
	}
	web := svcs[1]
	if web.Port != 3000 || web.DeviceName == "" || !web.DevicePresent || web.Check.Status != "unknown" ||
		web.Check.IntervalS != 60 || web.Check.TimeoutS != 5 || !web.Check.Enabled || !web.LastSeen.Equal(t0.Add(time.Hour)) ||
		!web.FirstSeen.Equal(t0) || web.Source != ServiceScan {
		t.Fatalf("web = %+v", web)
	}

	// The guest's IP changes: discovery moves the target…
	found[1].Target = "http://10.0.2.107:3000/"
	if _, err := s.SaveDiscovered(ctx, found[1:], t0.Add(2*time.Hour), 60, 5); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.ServiceByID(ctx, web.ID); v.Check.Target != "http://10.0.2.107:3000/" {
		t.Fatalf("target not updated: %s", v.Check.Target)
	}
	// …unless the user edited the check.
	tgt := "http://app.lab.example:3000/health"
	if err := s.EditCheck(ctx, web.ID, CheckEdit{Target: &tgt}); err != nil {
		t.Fatal(err)
	}
	found[1].Target = "http://10.0.2.108:3000/"
	if _, err := s.SaveDiscovered(ctx, found[1:], t0.Add(3*time.Hour), 60, 5); err != nil {
		t.Fatal(err)
	}
	v, _ := s.ServiceByID(ctx, web.ID)
	if v.Check.Target != tgt || !v.Check.Manual {
		t.Fatalf("edited check overwritten: %+v", v.Check)
	}
	if err := s.EditCheck(ctx, web.ID, CheckEdit{Reset: true}); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.ServiceByID(ctx, web.ID); v.Check.Manual {
		t.Fatal("reset didn't hand the check back")
	}
	off := false
	if err := s.EditCheck(ctx, web.ID, CheckEdit{Enabled: &off}); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.ServiceByID(ctx, web.ID); v.Check.Enabled || v.Check.Status != "paused" || v.Check.Manual {
		t.Fatalf("disable: %+v", v.Check)
	}
	if err := s.EditCheck(ctx, 9999, CheckEdit{Enabled: &off}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing service: %v", err)
	}

	// Results: 3 ok + 1 failure in hour 12, 1 failure in hour 13; one event.
	ssh := svcs[0]
	var outs []Outcome
	for i, ok := range []bool{true, true, true, false} {
		outs = append(outs, Outcome{CheckID: ssh.Check.ID, TS: t0.Add(time.Duration(i) * 10 * time.Minute), OK: ok,
			LatencyMS: float64(i + 1), Detail: "x", Status: "up", Fails: map[bool]int{true: 0, false: 1}[ok], Since: t0})
	}
	ev := model.Event{TS: t0.Add(time.Hour), Kind: model.EventServiceDown, DeviceID: g, ServiceID: "1", Summary: "down"}
	outs = append(outs, Outcome{CheckID: ssh.Check.ID, TS: t0.Add(time.Hour), Detail: "connection refused", Status: "down",
		Fails: 3, Since: t0.Add(time.Hour)})
	saved, err := s.SaveCheckResults(ctx, outs, []model.Event{ev})
	if err != nil || len(saved) != 1 || saved[0].ID == 0 {
		t.Fatalf("saved %+v %v", saved, err)
	}
	var svcID int64
	if err := s.DB().QueryRow(`SELECT service_id FROM event WHERE id = ?`, saved[0].ID).Scan(&svcID); err != nil || svcID != 1 {
		t.Fatalf("event service_id = %d %v", svcID, err)
	}
	v, _ = s.ServiceByID(ctx, ssh.ID)
	if v.Check.Status != "down" || v.Check.Fails != 3 || v.Check.LastOK || v.Check.LastDetail != "connection refused" ||
		!v.Check.LastTS.Equal(t0.Add(time.Hour)) {
		t.Fatalf("check state = %+v", v.Check)
	}
	rolls, err := s.Rollups(ctx, t0.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	r := rolls[ssh.Check.ID]
	if len(r) != 2 || r[0].OK != 3 || r[0].Fail != 1 || r[0].P95MS == nil || *r[0].P95MS != 3 || r[1].OK != 0 || r[1].Fail != 1 || r[1].P95MS != nil {
		t.Fatalf("rollups = %+v", r)
	}
	res, err := s.CheckResults(ctx, ssh.Check.ID, 2)
	if err != nil || len(res) != 2 || res[0].OK || !res[0].TS.Equal(t0.Add(time.Hour)) {
		t.Fatalf("results = %+v %v", res, err)
	}

	// Retention.
	nr, nu, err := s.PruneChecks(ctx, t0.Add(25*time.Minute), t0.Add(90*time.Minute)) // rollups: hours before 13:00
	if err != nil || nr != 3 || nu != 1 {
		t.Fatalf("pruned %d results, %d rollups, %v", nr, nu, err)
	}
}

// A port found on a Docker VM before its containers were known moves to the
// container that publishes it, check and history included, instead of being
// found twice (M14, decision 0029). Manual services never move.
func TestDiscoveredServiceMovesToItsContainer(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	t0 := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	st := cycleOnce(t, s, t0)
	vm, ct := guestID(t, st, "100"), guestID(t, st, "101")

	web := Discovered{DeviceID: vm, Name: "HTTP :3000", Port: 3000, Protocol: "http", Kind: "http", Target: "http://10.0.2.18:3000/"}
	ssh := Discovered{DeviceID: vm, Name: "SSH", Port: 22, Protocol: "tcp", Kind: "tcp", Target: "10.0.2.18:22"}
	if added, err := s.SaveDiscovered(ctx, []Discovered{web, ssh}, t0, 60, 5); err != nil || len(added) != 2 {
		t.Fatalf("added %v, %v", added, err)
	}
	before, _ := s.Services(ctx)

	// The container is known now and publishes 3000.
	mine := web
	mine.DeviceID, mine.Claim = ct, vm
	added, err := s.SaveDiscovered(ctx, []Discovered{mine}, t0.Add(time.Hour), 60, 5)
	if err != nil || len(added) != 0 {
		t.Fatalf("a claim made a new service: %v, %v", added, err)
	}
	after, _ := s.Services(ctx)
	if len(after) != 2 {
		t.Fatalf("services = %+v", after)
	}
	for _, v := range after {
		switch v.Port {
		case 3000:
			var was Service
			for _, b := range before {
				if b.Port == 3000 {
					was = b
				}
			}
			if v.DeviceID != ct || v.ID != was.ID || v.Check.ID != was.Check.ID || !v.FirstSeen.Equal(t0) {
				t.Errorf("moved service = %+v (was %+v)", v, was)
			}
		case 22:
			if v.DeviceID != vm {
				t.Errorf("the VM's own SSH moved: %+v", v)
			}
		}
	}
	// Claiming again changes nothing; claiming a port the host doesn't hold adds a service.
	if added, err := s.SaveDiscovered(ctx, []Discovered{mine}, t0.Add(2*time.Hour), 60, 5); err != nil || len(added) != 0 {
		t.Fatalf("again: %v, %v", added, err)
	}
	other := mine
	other.Port, other.Name, other.Target = 3001, "HTTP :3001", "http://10.0.2.18:3001/"
	if added, err := s.SaveDiscovered(ctx, []Discovered{other}, t0.Add(2*time.Hour), 60, 5); err != nil || len(added) != 1 {
		t.Fatalf("new port: %v, %v", added, err)
	}
}

func TestManualServices(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	st := cycleOnce(t, s, time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC))
	g := guestID(t, st, "100")
	list := []ManualService{
		{Name: "gateway ping", Kind: "icmp", Target: "10.0.0.1", IntervalS: 60, TimeoutS: 5},
		{Name: "app health", DeviceID: g, Kind: "http", Target: "http://10.0.2.18:3000/health", Port: 3000, IntervalS: 30, TimeoutS: 3, Expect: "200"},
	}
	if err := s.SyncManualServices(ctx, list); err != nil {
		t.Fatal(err)
	}
	// A discovered service on the same port doesn't collide with a manual one.
	if _, err := s.SaveDiscovered(ctx, []Discovered{{DeviceID: g, Name: "HTTP :3000", Port: 3000, Protocol: "http", Kind: "http",
		Target: "http://10.0.2.18:3000/"}}, time.Now(), 60, 5); err != nil {
		t.Fatal(err)
	}
	list[1].Expect = "200-299"
	if err := s.SyncManualServices(ctx, list[1:]); err != nil {
		t.Fatal(err)
	}
	svcs, _ := s.Services(ctx)
	if len(svcs) != 2 {
		t.Fatalf("services = %+v", svcs)
	}
	for _, v := range svcs {
		if v.Source == ServiceManual && (v.Name != "app health" || v.Check.Expect != "200-299" || !v.Check.Manual || v.DeviceID != g) {
			t.Fatalf("manual = %+v", v)
		}
	}
	var checks int
	_ = s.DB().QueryRow(`SELECT count(*) FROM "check"`).Scan(&checks)
	if checks != 2 {
		t.Fatalf("orphan checks: %d", checks)
	}
}

func TestDeleteService(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	t0 := time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)
	st := cycleOnce(t, s, t0)
	g := guestID(t, st, "100")
	ids, err := s.SaveDiscovered(ctx, []Discovered{{DeviceID: g, Name: "HTTP :7878", Port: 7878, Protocol: "http", Kind: "http",
		Target: "http://10.0.2.18:7878/"}}, t0, 60, 5)
	if err != nil || len(ids) != 1 {
		t.Fatalf("%v %v", ids, err)
	}
	if err := s.SyncManualServices(ctx, []ManualService{{Name: "gw ping", Kind: "icmp", Target: "10.0.0.1", IntervalS: 60, TimeoutS: 5}}); err != nil {
		t.Fatal(err)
	}
	svcs, _ := s.Services(ctx)
	var scan, manual Service
	for _, v := range svcs {
		if v.Source == ServiceManual {
			manual = v
		} else {
			scan = v
		}
	}
	if _, err := s.SaveCheckResults(ctx, []Outcome{{CheckID: scan.Check.ID, TS: t0, OK: false, Status: "unknown", Fails: 1}}, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteService(ctx, manual.ID); !errors.Is(err, ErrManualService) {
		t.Fatalf("deleting a config service: %v", err)
	}
	card := fmt.Sprintf("service:%d", scan.ID)
	if err := s.SetHomeTile(ctx, HomeTile{Key: card, Name: "Films", Pinned: true}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteService(ctx, scan.ID); err != nil {
		t.Fatal(err)
	}
	if tiles, err := s.HomeTiles(ctx); err != nil || len(tiles) != 0 {
		t.Fatalf("its card's settings stayed: %+v %v", tiles, err)
	}
	if err := s.DeleteService(ctx, scan.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete: %v", err)
	}
	var checks, results int
	_ = s.db.QueryRowContext(ctx, `SELECT count(*) FROM "check" WHERE id = ?`, scan.Check.ID).Scan(&checks)
	_ = s.db.QueryRowContext(ctx, `SELECT count(*) FROM check_result WHERE check_id = ?`, scan.Check.ID).Scan(&results)
	if checks != 0 || results != 0 {
		t.Fatalf("left behind: %d checks, %d results", checks, results)
	}
	// Discovery may add it again if the port answers.
	if ids, err := s.SaveDiscovered(ctx, []Discovered{{DeviceID: g, Name: "HTTP :7878", Port: 7878, Protocol: "http", Kind: "http",
		Target: "http://10.0.2.18:7878/"}}, t0.Add(time.Hour), 60, 5); err != nil || len(ids) != 1 {
		t.Fatalf("re-added: %v %v", ids, err)
	}
}

// A container's image and digest are stored with it and change in place (M14).
func TestContainerImageRoundTrip(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	t0 := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	res := labResult(t)
	for i := range res.Devices {
		if res.Devices[i].GuestID == "100" {
			res.Devices[i].Image, res.Devices[i].ImageDigest = "nginx:1.27", "sha256:aaa"
			res.Devices[i].Install = &model.Install{By: model.InstallCompose, Dir: "/opt/web", Service: "web"}
		}
	}
	next, evs := diff.Diff(&diff.State{}, res, diff.Options{Now: t0, GoneAfter: 2})
	if _, err := s.SaveCycle(ctx, next, evs, nil); err != nil {
		t.Fatal(err)
	}
	st, err := s.LoadState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range st.Devices {
		if d.GuestID == "100" && (d.Image != "nginx:1.27" || d.ImageDigest != "sha256:aaa") {
			t.Errorf("stored = %q %q", d.Image, d.ImageDigest)
		}
		if d.GuestID == "100" && (d.Install == nil || d.Install.Dir != "/opt/web") || d.GuestID != "100" && d.Install != nil {
			t.Errorf("%s: install = %+v", d.ID, d.Install) // decision 0183
		}
		if d.GuestID != "100" && d.Image != "" {
			t.Errorf("%s has image %q", d.ID, d.Image)
		}
	}
	// Updated: the new digest replaces the old.
	for i := range res.Devices {
		if res.Devices[i].GuestID == "100" {
			res.Devices[i].ImageDigest = "sha256:bbb"
		}
	}
	next, evs = diff.Diff(st, res, diff.Options{Now: t0.Add(time.Minute), GoneAfter: 2})
	if _, err := s.SaveCycle(ctx, next, evs, nil); err != nil {
		t.Fatal(err)
	}
	st, _ = s.LoadState(ctx)
	for _, d := range st.Devices {
		if d.GuestID == "100" && d.ImageDigest != "sha256:bbb" {
			t.Errorf("updated digest = %q", d.ImageDigest)
		}
	}
}
