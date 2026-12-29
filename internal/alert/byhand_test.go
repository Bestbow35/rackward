package alert

import (
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/checks"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// deskSwitch adds an unmanaged switch by hand behind sw-core-01 Port5, both
// ends of its cable named, with three devices on it that have one check each
// and one (tv) that has none.
func deskSwitch(t *testing.T, l *testLab) (id string) {
	t.Helper()
	l.state.Interfaces = append(l.state.Interfaces, model.Interface{DeviceID: "sw-core-01", Name: "Port5", Kind: model.IfRJ45, OperUp: true, Source: "swos"})
	var found []store.Discovered
	for _, n := range []string{"printer", "camera", "nas", "tv"} {
		l.state.Devices = append(l.state.Devices, diff.Device{Device: model.Device{ID: n, Kind: model.KindClient, Name: n, Status: model.StatusUp,
			Source: "unifi", Sources: []string{"unifi"}}, Present: true, FirstSeen: l.now, LastSeen: l.now})
		if n != "tv" {
			found = append(found, store.Discovered{DeviceID: n, Name: "Web", Port: 80, Protocol: "tcp", Kind: "tcp", Target: n + ":80"})
		}
	}
	l.save()
	id, err := l.st.AddManualDevice(l.ctx, store.ManualDevice{Name: "desk switch", Kind: model.KindUnmanaged, Ports: 8})
	if err != nil {
		t.Fatal(err)
	}
	cable := func(a, b store.ManualLinkEnd) {
		if _, err := l.st.AddManualLink(l.ctx, a, b); err != nil {
			t.Fatal(err)
		}
	}
	cable(store.ManualLinkEnd{DeviceID: "sw-core-01", Interface: "Port5"}, store.ManualLinkEnd{DeviceID: id, Interface: "Port1"})
	for i, n := range []string{"printer", "camera", "nas", "tv"} {
		cable(store.ManualLinkEnd{DeviceID: id, Interface: "Port" + string(rune('2'+i))}, store.ManualLinkEnd{DeviceID: n})
	}
	if _, err := l.st.SaveDiscovered(l.ctx, found, l.now, 60, 5); err != nil {
		t.Fatal(err)
	}
	if l.state, err = l.st.LoadState(l.ctx); err != nil {
		t.Fatal(err)
	}
	l.check(true, "printer/Web", "camera/Web", "nas/Web")
	return id
}

// Nothing reports the ports of a device added by hand, so they say nothing
// about its cables.
func TestPortsAddedByHandAreNotDown(t *testing.T) {
	l := newLab(t)
	id := deskSwitch(t, l)
	if f := l.graph().Check(DeviceKey(id)); f.Down {
		t.Fatalf("a healthy switch = %+v", f)
	}
	l.down("printer/Web")
	if f := l.graph().Root(ServiceKey(l.svc["printer/Web"].ID)); f.DeviceID == id {
		t.Fatalf("the switch is blamed for one printer: %+v", f)
	}
	// The other end is a port a source does report: that still counts.
	l.setPorts(false, "sw-core-01/Port5")
	l.save()
	if f := l.graph().Check(DeviceKey(id)); !f.Down || !strings.Contains(f.Cause, "sw-core-01 Port5") {
		t.Fatalf("its uplink is down: %+v", f)
	}
}

func TestSwitchByHandDark(t *testing.T) {
	l := newLab(t)
	id := deskSwitch(t, l)
	check := func(want bool, why string) {
		t.Helper()
		if f := l.graph().Check(DeviceKey(id)); f.Down != want {
			t.Fatalf("%s: %+v", why, f)
		}
	}
	l.check(false, "printer/Web", "camera/Web")
	check(false, "the NAS still answers through it")
	l.check(false, "nas/Web")
	check(true, "nothing behind it answers")
	if f := l.graph().Check(DeviceKey(id)); f.Title != "desk switch probably down" || !strings.Contains(f.Cause, "3 devices") {
		t.Fatalf("finding = %+v", f)
	}
	// A switch a source reads is never guessed about.
	if f := l.graph().Check("device:sw-core-01"); f.Down {
		t.Fatalf("core = %+v", f)
	}
	l.check(true, "camera/Web")
	check(false, "one is back")
}

// A second switch behind the first: what answers there proves both work, and
// when only that one's devices fail, the first isn't blamed.
func TestSwitchByHandBehindAnother(t *testing.T) {
	l := newLab(t)
	id := deskSwitch(t, l)
	far, err := l.st.AddManualDevice(l.ctx, store.ManualDevice{Name: "far switch", Kind: model.KindUnmanaged})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.st.AddManualLink(l.ctx, store.ManualLinkEnd{DeviceID: id, Interface: "Port8"}, store.ManualLinkEnd{DeviceID: far}); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"door", "light"} {
		l.state.Devices = append(l.state.Devices, diff.Device{Device: model.Device{ID: n, Kind: model.KindClient, Name: n, Status: model.StatusUp,
			Source: "unifi", Sources: []string{"unifi"}}, Present: true, FirstSeen: l.now, LastSeen: l.now})
	}
	l.save()
	var found []store.Discovered
	for _, n := range []string{"door", "light"} {
		if _, err := l.st.AddManualLink(l.ctx, store.ManualLinkEnd{DeviceID: far}, store.ManualLinkEnd{DeviceID: n}); err != nil {
			t.Fatal(err)
		}
		found = append(found, store.Discovered{DeviceID: n, Name: "Web", Port: 80, Protocol: "tcp", Kind: "tcp", Target: n + ":80"})
	}
	if _, err := l.st.SaveDiscovered(l.ctx, found, l.now, 60, 5); err != nil {
		t.Fatal(err)
	}
	l.check(true, "door/Web", "light/Web")

	l.check(false, "printer/Web", "camera/Web", "nas/Web")
	if f := l.graph().Check(DeviceKey(id)); f.Down {
		t.Fatalf("the far switch's devices answer through it: %+v", f)
	}
	l.check(true, "printer/Web", "camera/Web", "nas/Web")
	l.check(false, "door/Web", "light/Web")
	g := l.graph()
	if a, b := g.Check(DeviceKey(id)), g.Check(DeviceKey(far)); a.Down || !b.Down {
		t.Fatalf("near = %+v, far = %+v", a, b)
	}
}

// live answers for the lab from now on: what is in dead fails, the rest
// answers, at each round and whenever the loop asks for a check again.
func (l *testLab) live(d time.Duration, dead ...string) {
	l.t.Helper()
	byID := map[int64]string{}
	l.reloadServices()
	for n, v := range l.svc {
		byID[v.Check.ID] = n
	}
	run := func(names []string) {
		var ok, bad []string
		for _, n := range names {
			if l.svc[n].Check.Status == checks.StatusPaused {
				continue
			}
			if slices.Contains(dead, n) {
				bad = append(bad, n)
			} else {
				ok = append(ok, n)
			}
		}
		l.check(true, ok...)
		l.check(false, bad...)
	}
	var again []string
	l.loop.Settle, l.loop.CycleWait = DefaultSettle, DefaultCycleWait
	l.loop.Recheck = func(ids []int64) {
		for _, id := range ids {
			again = append(again, byID[id])
		}
	}
	all := slices.Sorted(maps.Keys(l.svc))
	for end, i := l.now.Add(d), 0; l.now.Before(end); i++ {
		if i%4 == 0 { // every 20 s, each service a third of the time
			for k, n := range all {
				if (i/4+k)%3 == 0 {
					again = append(again, n)
				}
			}
		}
		names := again
		again = nil
		run(names)
		l.wait(5 * time.Second)
	}
}

func (l *testLab) addClients(under string, names ...string) {
	l.t.Helper()
	var found []store.Discovered
	for _, n := range names {
		l.state.Devices = append(l.state.Devices, diff.Device{Device: model.Device{ID: n, Kind: model.KindClient, Name: n, Status: model.StatusUp,
			Source: "unifi", Sources: []string{"unifi"}}, Present: true, FirstSeen: l.now, LastSeen: l.now})
		found = append(found, store.Discovered{DeviceID: n, Name: "Web", Port: 80, Protocol: "tcp", Kind: "tcp", Target: n + ":80"})
	}
	l.save()
	for _, n := range names {
		if _, err := l.st.AddManualLink(l.ctx, store.ManualLinkEnd{DeviceID: under}, store.ManualLinkEnd{DeviceID: n}); err != nil {
			l.t.Fatal(err)
		}
	}
	if _, err := l.st.SaveDiscovered(l.ctx, found, l.now, 60, 5); err != nil {
		l.t.Fatal(err)
	}
	for _, n := range names {
		l.check(true, n+"/Web")
	}
}

func (l *testLab) lastBody() string { return l.sent.msgs[len(l.sent.msgs)-1] }

var behindDesk = []string{"printer/Web", "camera/Web", "nas/Web"}

func TestSwitchByHandOneMessage(t *testing.T) {
	l := newLab(t)
	id := deskSwitch(t, l)
	// One problem behind it re-runs the checks of everything behind it, and some beside it.
	host, ids := l.graph().related(ServiceKey(l.svc["printer/Web"].ID))
	for _, n := range behindDesk {
		if !slices.Contains(ids, l.svc[n].Check.ID) {
			t.Errorf("%s isn't checked again", n)
		}
	}
	if host != id || len(ids) != 3+besideChecks {
		t.Errorf("related = %s, %v", host, ids)
	}
	l.live(time.Minute)
	l.live(6*time.Minute, behindDesk...) // its uplink port stays up
	l.wantSent(1, "desk switch probably down")
	l.live(2 * time.Minute)
	l.wantSent(2, "", "RESOLVED: desk switch probably down")
	if b := l.lastBody(); !strings.Contains(b, "Back after") {
		t.Errorf("recovery = %s", b)
	}
}

// The devices behind a dead switch leave their controller's list, and their
// checks stop. That doesn't mean it is back.
func TestSwitchByHandDevicesGone(t *testing.T) {
	l := newLab(t)
	deskSwitch(t, l)
	l.live(5*time.Minute, behindDesk...)
	l.wantSent(1, "desk switch probably down")
	var ids []int64
	for i := range l.state.Devices {
		if d := &l.state.Devices[i]; slices.Contains(behindDesk, d.ID+"/Web") {
			d.Present = false
			ids = append(ids, l.svc[d.ID+"/Web"].Check.ID)
		}
	}
	if err := l.st.SetCheckStatus(l.ctx, ids, checks.StatusPaused, l.now); err != nil { // as the check loop does
		t.Fatal(err)
	}
	l.cycle()
	l.live(12 * time.Minute)
	l.wantSent(2)
	if b := l.lastBody(); !strings.Contains(b, "Not known to be back") || strings.Contains(b, "Back after") || strings.Contains(b, "back too") {
		t.Errorf("last message = %s", b)
	}
}

// Two that were switched off a day apart aren't one dead switch.
func TestSwitchByHandUnrelatedFailures(t *testing.T) {
	l := newLab(t)
	deskSwitch(t, l)
	l.live(3*time.Minute, "printer/Web", "camera/Web")
	l.now = l.now.Add(24 * time.Hour)
	l.cycle()
	l.live(5*time.Minute, behindDesk...)
	for _, s := range l.sent.titles() {
		if strings.Contains(s, "desk switch") {
			t.Errorf("sent %q", l.sent.titles())
		}
	}
}

// When what is above the switch fails, the switch isn't the one to look at.
func TestSwitchByHandTroubleAbove(t *testing.T) {
	l := newLab(t)
	id := deskSwitch(t, l)
	l.live(5*time.Minute, append(allServices(), behindDesk...)...)
	for _, s := range l.sent.titles() {
		if strings.Contains(s, "desk switch") {
			t.Errorf("sent %q", l.sent.titles())
		}
	}
	if f := l.graph().Check(DeviceKey(id)); f.Down {
		t.Errorf("switch = %+v", f)
	}
}

// A container in a VM behind the switch answers: the switch works.
func TestSwitchByHandNestedGuest(t *testing.T) {
	l := newLab(t)
	id := deskSwitch(t, l)
	l.addClients(id, "host2")
	for _, x := range []struct {
		id, parent string
		kind       model.GuestKind
	}{{"vm", "host2", model.GuestVM}, {"ctr", "vm", model.GuestContainer}} {
		l.state.Devices = append(l.state.Devices, diff.Device{Device: model.Device{ID: x.id, Kind: model.KindOther, Name: x.id, Status: model.StatusUp,
			Source: "proxmox", Sources: []string{"proxmox"}, GuestKind: x.kind, GuestID: x.id, ParentID: x.parent}, Present: true, FirstSeen: l.now, LastSeen: l.now})
	}
	l.save()
	if _, err := l.st.SaveDiscovered(l.ctx, []store.Discovered{{DeviceID: "ctr", Name: "Web", Port: 80, Protocol: "tcp", Kind: "tcp", Target: "ctr:80"}}, l.now, 60, 5); err != nil {
		t.Fatal(err)
	}
	l.check(true, "ctr/Web")
	l.check(false, append([]string{"host2/Web"}, behindDesk...)...)
	if f := l.graph().Check(DeviceKey(id)); f.Down {
		t.Fatalf("switch = %+v", f)
	}
	l.check(false, "ctr/Web")
	if f := l.graph().Check(DeviceKey(id)); !f.Down {
		t.Fatalf("switch = %+v", f)
	}
}

// The near one of two switches in a row dies, and the far one's devices are
// noticed first: one message, about the near one.
func TestSwitchByHandNearOneDies(t *testing.T) {
	l := newLab(t)
	id := deskSwitch(t, l)
	far, err := l.st.AddManualDevice(l.ctx, store.ManualDevice{Name: "far switch", Kind: model.KindUnmanaged})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.st.AddManualLink(l.ctx, store.ManualLinkEnd{DeviceID: id}, store.ManualLinkEnd{DeviceID: far}); err != nil {
		t.Fatal(err)
	}
	l.addClients(far, "door", "light")
	host, ids := l.graph().related(ServiceKey(l.svc["door/Web"].ID))
	if host != id || !slices.Contains(ids, l.svc["nas/Web"].Check.ID) {
		t.Errorf("related = %s, %v", host, ids)
	}
	l.check(false, "door/Web", "light/Web")
	l.check(false, "door/Web", "light/Web") // one more and they are down
	l.live(6*time.Minute, append([]string{"door/Web", "light/Web"}, behindDesk...)...)
	l.wantSent(1, "desk switch probably down")
}

// Apps that are only checked by a name through a reverse proxy (decision 0169):
// with the proxy gone their names all fail, which says nothing about the switch
// they are on. With the proxy answering it does.
func TestSwitchByHandNamesThroughAProxy(t *testing.T) {
	l := newLab(t)
	id := deskSwitch(t, l)
	svcs, err := l.st.Services(l.ctx)
	if err != nil {
		t.Fatal(err)
	}
	l.state.Routes = nil
	for i := range svcs {
		v := &svcs[i]
		if n := v.DeviceID; n == "printer" || n == "camera" || n == "nas" {
			v.Source, v.Name = store.ServiceName, n+".example.com"
			v.Check.Status, v.Check.LastOK, v.Check.LastTS, v.Check.Since = checks.StatusDown, false, l.now, l.now
			l.state.Routes = append(l.state.Routes, model.Route{Proxy: "caddy", Source: "caddy", DeviceID: "sw-core-01", Host: v.Name, Enabled: true})
		}
	}
	if f := NewGraph(l.state, svcs, nil, l.now).Check(DeviceKey(id)); f.Down {
		t.Errorf("nothing says the proxy works, and the switch is blamed: %+v", f)
	}
	door := store.Service{ID: 9001, DeviceID: "sw-core-01", Name: "HTTP :443", Port: 443, Source: store.ServiceScan,
		Check: store.Check{ID: 9001, Enabled: true, Status: checks.StatusUp, LastOK: true, LastTS: l.now}}
	if f := NewGraph(l.state, append(svcs, door), nil, l.now).Check(DeviceKey(id)); !f.Down {
		t.Errorf("the proxy answers and nothing behind the switch does: %+v", f)
	}
	other := door
	other.Name, other.Source = "wiki.example.com", store.ServiceName
	l.state.Routes = append(l.state.Routes, model.Route{Proxy: "caddy", Source: "caddy", DeviceID: "sw-core-01", Host: other.Name, Enabled: true})
	if f := NewGraph(l.state, append(svcs, other), nil, l.now).Check(DeviceKey(id)); !f.Down {
		t.Errorf("another name through the proxy answers: %+v", f)
	}
}
