package actions

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"encoding/pem"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

// newKey is a fresh ed25519 SSH key.
func newKey(t *testing.T) (ed25519.PrivateKey, ssh.Signer) {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	s, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	return priv, s
}

// sshKeys writes a client key file and returns it with some host's public key.
func sshKeys(t *testing.T) (keyFile, hostKey string) {
	t.Helper()
	priv, _ := newKey(t)
	block, err := ssh.MarshalPrivateKey(priv, "test")
	if err != nil {
		t.Fatal(err)
	}
	keyFile = filepath.Join(t.TempDir(), "id_ed25519")
	if err := os.WriteFile(keyFile, pem.EncodeToMemory(block), 0o600); err != nil {
		t.Fatal(err)
	}
	_, host := newKey(t)
	return keyFile, strings.TrimSpace(string(ssh.MarshalAuthorizedKey(host.PublicKey())))
}

// sshServer accepts one client key and answers exec requests from reply.
type sshServer struct {
	addr    string
	hostKey string
	mu      sync.Mutex
	cmds    []string
}

func newSSHServer(t *testing.T, client ssh.PublicKey, reply func(cmd string) (string, uint32)) *sshServer {
	t.Helper()
	_, host := newKey(t)
	cfg := &ssh.ServerConfig{PublicKeyCallback: func(_ ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
		if !bytes.Equal(k.Marshal(), client.Marshal()) {
			return nil, os.ErrPermission
		}
		return nil, nil
	}}
	cfg.AddHostKey(host)
	var lc net.ListenConfig
	l, err := lc.Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	s := &sshServer{addr: l.Addr().String(), hostKey: strings.TrimSpace(string(ssh.MarshalAuthorizedKey(host.PublicKey())))}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				_, chans, reqs, err := ssh.NewServerConn(c, cfg)
				if err != nil {
					return
				}
				go ssh.DiscardRequests(reqs)
				for nc := range chans {
					ch, creqs, err := nc.Accept()
					if err != nil {
						return
					}
					for q := range creqs {
						if q.Type != "exec" {
							_ = q.Reply(false, nil)
							continue
						}
						cmd := string(q.Payload[4:])
						s.mu.Lock()
						s.cmds = append(s.cmds, cmd)
						s.mu.Unlock()
						_ = q.Reply(true, nil)
						out, code := reply(cmd)
						_, _ = ch.Write([]byte(out))
						_, _ = ch.SendRequest("exit-status", false, binary.BigEndian.AppendUint32(nil, code))
						_ = ch.Close()
					}
				}
			}()
		}
	}()
	return s
}

func (s *sshServer) commands() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.cmds)
}

func TestServiceRestart(t *testing.T) {
	keyFile, _ := sshKeys(t)
	b, err := os.ReadFile(keyFile)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.ParsePrivateKey(b)
	if err != nil {
		t.Fatal(err)
	}
	state := "active"
	srv := newSSHServer(t, signer.PublicKey(), func(cmd string) (string, uint32) {
		if strings.HasPrefix(cmd, "systemctl is-active") {
			code := uint32(0)
			if state != "active" {
				code = 3
			}
			return state + "\n", code
		}
		if strings.Contains(cmd, "broken") {
			return "Unit broken.service not found.\n", 5
		}
		return "", 0
	})
	conf := func(hostKey, user string) *Runner {
		return testRunner(t, config.Actions{Enabled: true, SSH: map[string]config.ActionSSH{"web": {
			Allow: []string{config.ActionKindServiceRestart}, Device: "app-01", Address: srv.addr, User: user,
			KeyFile: keyFile, HostKey: hostKey, Units: []string{"nginx.service", "broken.service"}}}})
	}
	r := conf(srv.hostKey, "rackward")
	offered := r.Offer("device:web", lab())
	if len(offered) != 2 || offered[0].Arg != "nginx.service" || offered[0].Dangerous {
		t.Fatalf("offers: %+v", offered)
	}
	res, err := r.Run(context.Background(), offered[0])
	if err != nil || res.Message != "nginx.service restarted; it's active" {
		t.Fatalf("restart: %+v %v", res, err)
	}
	want := []string{"sudo -n systemctl restart -- nginx.service", "systemctl is-active -- nginx.service"}
	if got := srv.commands(); !slices.Equal(got, want) {
		t.Errorf("commands: %q", got)
	}
	if _, err := r.Run(context.Background(), offered[1]); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("failing unit: %v", err)
	}
	state = "failed"
	if _, err := r.Run(context.Background(), offered[0]); err == nil || !strings.Contains(err.Error(), "it's failed") {
		t.Errorf("failed after restart: %v", err)
	}
	// root doesn't go through sudo.
	state = "active"
	r = conf(srv.hostKey, "root")
	if _, err := r.Run(context.Background(), r.Offer("device:web", lab())[0]); err != nil {
		t.Fatal(err)
	}
	if got := srv.commands(); got[len(got)-2] != "systemctl restart -- nginx.service" {
		t.Errorf("root: %q", got)
	}
	// Another host key: refused, and no command reaches the host.
	before := len(srv.commands())
	_, other := newKey(t)
	r = conf(strings.TrimSpace(string(ssh.MarshalAuthorizedKey(other.PublicKey()))), "rackward")
	if _, err := r.Run(context.Background(), r.Offer("device:web", lab())[0]); err == nil ||
		!strings.Contains(err.Error(), "pinned") || len(srv.commands()) != before {
		t.Errorf("host key mismatch: %v", err)
	}
	// Matched by address when no device is named; an unreadable key = no buttons.
	r = testRunner(t, config.Actions{Enabled: true, SSH: map[string]config.ActionSSH{
		"web": {Allow: []string{config.ActionKindServiceRestart}, Address: "10.0.0.50", User: "root", KeyFile: keyFile,
			HostKey: srv.hostKey, Units: []string{"nginx"}},
		"gone": {Allow: []string{config.ActionKindServiceRestart}, Address: "10.0.0.50", User: "root", KeyFile: keyFile + ".missing",
			HostKey: srv.hostKey, Units: []string{"other"}}}})
	if got := r.Offer("device:web", lab()); len(got) != 1 || got[0].Arg != "nginx" || got[0].Via != "SSH web" {
		t.Errorf("by address: %+v", got)
	}
	if got := r.Offer("device:vm", lab()); len(got) != 0 {
		t.Errorf("another device: %+v", got)
	}
}

func TestWakeOnLAN(t *testing.T) {
	r := testRunner(t, config.Actions{Enabled: true, WoL: config.ActionWoL{Enabled: true, Broadcast: []string{"10.9.9.255"}}})
	type sent struct {
		to netip.AddrPort
		p  []byte
	}
	var got []sent
	r.wolSend = func(_ context.Context, to netip.AddrPort, p []byte) error {
		got = append(got, sent{to, p})
		return nil
	}
	r.wolLocal = func() []netip.Prefix { return []netip.Prefix{netip.MustParsePrefix("10.0.0.5/24")} }
	a := find(t, r, "device:pc", config.ActionKindWoL, VerbWake, lab())
	if a.Dangerous || a.Target != "desk-pc" {
		t.Errorf("action: %+v", a)
	}
	res, err := r.Run(context.Background(), a)
	if err != nil {
		t.Fatal(err)
	}
	var to []string
	for _, s := range got {
		if s.to.Port() != 9 {
			t.Errorf("port %d", s.to.Port())
		}
		if !slices.Contains(to, s.to.Addr().String()) {
			to = append(to, s.to.Addr().String())
		}
	}
	if want := []string{"10.9.9.255", "10.0.20.255", "10.0.0.255", "255.255.255.255"}; !slices.Equal(to, want) {
		t.Errorf("destinations %v, want %v", to, want)
	}
	if len(got) != 4*wolRounds {
		t.Errorf("%d packets", len(got))
	}
	mac, _ := net.ParseMAC(macPC)
	p := got[0].p
	if len(p) != 102 || !bytes.Equal(p[:6], bytes.Repeat([]byte{0xff}, 6)) || !bytes.Equal(p[96:], mac) {
		t.Errorf("magic packet % x", p)
	}
	if !strings.Contains(res.Message, macPC) || !strings.Contains(res.Message, "10.0.20.255") {
		t.Errorf("message %q", res.Message)
	}

	// Never network gear, guests or a machine that's up; never without a MAC.
	inv := lab()
	for _, s := range []string{"device:sw", "device:ap", "device:vm", "device:web", "device:pve"} {
		if x := r.Offer(s, inv); len(x) != 0 {
			t.Errorf("%s: %+v", s, x)
		}
	}
	inv.Devices[2].Status = model.StatusDown // app-01 off
	if x := r.Offer("device:web", inv); len(x) != 1 {
		t.Errorf("a server that's down: %+v", x)
	}

	// The real sender, to a socket of our own.
	var lc net.ListenConfig
	l, err := lc.ListenPacket(context.Background(), "udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if err := sendUDP(context.Background(), netip.MustParseAddrPort(l.LocalAddr().String()), magicPacket(mac)); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 200)
	_ = l.SetReadDeadline(time.Now().Add(3 * time.Second))
	n, _, err := l.ReadFrom(buf)
	if err != nil || n != 102 {
		t.Errorf("received %d: %v", n, err)
	}
}

// Updating Rackward itself (decisions 0042, 0164): the helper is the switch,
// whatever the config says.
func TestUpgrade(t *testing.T) {
	ctx, now := context.Background(), time.Now()
	r := testRunner(t, config.Actions{})
	inv := Inventory{Latest: "1.1.0"} // as the release check keeps it
	if st := r.Upgrades(); st != (UpgradeStatus{State: UpgradeReady}) {
		t.Fatalf("with the helper: %+v", st)
	}
	a := find(t, r, SubjectRackward, config.ActionKindUpgrade, VerbUpgrade, inv)
	if a.Arg != "v1.1.0" {
		t.Errorf("asks for %q", a.Arg)
	}
	find(t, r, SubjectRackward, config.ActionKindUpgrade, VerbUpgrade, Inventory{Latest: "v1.1.0"})
	for _, bad := range []string{"", "v", "1.0.0", "v0.9.0", "v1.1.0-rc1", "v1.1.0; reboot", "vv1.1.0", "../x"} {
		if got := r.Offer(SubjectRackward, Inventory{Latest: bad}); len(got) != 0 {
			t.Errorf("latest %q offered: %+v", bad, got)
		}
	}
	res, err := r.Run(ctx, a)
	if err != nil || !res.Pending {
		t.Fatalf("request: %+v %v", res, err)
	}
	if b, _ := os.ReadFile(r.upgrade.Request); string(b) != "v1.1.0\n" {
		t.Errorf("request file %q", b)
	}
	running := UpgradeStatus{State: UpgradeRunning, To: "v1.1.0"}
	if st := r.Upgrades(); st != running || len(r.Offer(SubjectRackward, inv)) != 0 {
		t.Errorf("one is waiting: %+v", st)
	}
	// The helper takes the request away first; the update is still running.
	_ = os.Remove(r.upgrade.Request)
	if _, _, found := r.CheckUpgrade(now); found || r.Upgrades() != running || len(r.Offer(SubjectRackward, inv)) != 0 {
		t.Errorf("while the helper works: %+v", r.Upgrades())
	}

	for _, c := range []struct {
		line, want string
		ok, found  bool
		after      UpgradeStatus
	}{
		{"junk\n", "", false, false, running},
		{"failed v1.1.0 download failed\n", "Upgrade to v1.1.0 failed: download failed", false, true,
			UpgradeStatus{State: UpgradeFailed, To: "v1.1.0", Reason: "download failed"}},
		{"ok v1.1.0\n", "Upgrade to v1.1.0 installed", true, true, UpgradeStatus{State: UpgradeReady}},
	} {
		if err := os.WriteFile(r.upgrade.Result, []byte(c.line), 0o600); err != nil {
			t.Fatal(err)
		}
		msg, ok, found := r.CheckUpgrade(now)
		if msg != c.want || ok != c.ok || found != c.found || r.Upgrades() != c.after {
			t.Errorf("%q → %q %v %v, %+v", c.line, msg, ok, found, r.Upgrades())
		}
		if _, _, again := r.CheckUpgrade(now); again {
			t.Error("reported twice")
		}
		// After a failure it can be tried again; while it runs it can't.
		if got := len(r.Offer(SubjectRackward, inv)) == 1; got != (c.after != running) {
			t.Errorf("%q: offered %v", c.line, got)
		}
	}

	// A helper that never answers: given up on, and it can be asked again.
	if _, err := r.Run(ctx, a); err != nil {
		t.Fatal(err)
	}
	if _, _, found := r.CheckUpgrade(now.Add(10 * time.Minute)); found {
		t.Error("given up on too soon")
	}
	if msg, ok, found := r.CheckUpgrade(now.Add(20 * time.Minute)); !found || ok || !strings.Contains(msg, "didn't answer") {
		t.Errorf("no answer: %q %v %v", msg, ok, found)
	}
	if len(r.Offer(SubjectRackward, inv)) != 1 {
		t.Error("can't be tried again")
	}

	// Rackward restarts before the helper took the request: still running, and
	// given up on in the same way.
	if _, err := r.Run(ctx, a); err != nil {
		t.Fatal(err)
	}
	again := New(config.Actions{}, Options{Version: "v1.0.0", Upgrade: r.upgrade})
	if st := again.Upgrades(); st != running || len(again.Offer(SubjectRackward, inv)) != 0 {
		t.Errorf("after a restart: %+v", st)
	}
	if _, _, found := again.CheckUpgrade(now.Add(10 * time.Minute)); found {
		t.Error("after a restart: given up on too soon")
	}
	if msg, ok, found := again.CheckUpgrade(now.Add(20 * time.Minute)); !found || ok || !strings.Contains(msg, "Upgrade to v1.1.0 failed") {
		t.Errorf("after a restart, no answer: %q %v %v", msg, ok, found)
	}
	if len(again.Offer(SubjectRackward, inv)) != 1 {
		t.Error("after a restart: can't be tried again")
	}
	// A request left for the version that runs now (updated by hand), or junk, isn't in the way.
	for _, left := range []string{"v1.0.0\n", "v0.9.0\n", "junk\n", ""} {
		if err := os.WriteFile(r.upgrade.Request, []byte(left), 0o600); err != nil {
			t.Fatal(err)
		}
		n := New(config.Actions{}, Options{Version: "v1.0.0", Upgrade: r.upgrade})
		if st := n.Upgrades(); st.State != UpgradeReady || len(n.Offer(SubjectRackward, inv)) != 1 {
			t.Errorf("left %q: %+v", left, st)
		}
	}

	// A development build never offers one.
	dev := New(config.Actions{}, Options{Version: "dev", Upgrade: r.upgrade})
	if dev.Upgrades().State != "" || len(dev.Offer(SubjectRackward, inv)) != 0 {
		t.Error("offered on a dev build")
	}
	// No helper installed: no button, even for a config from before 0164.
	_ = os.Remove(r.upgrade.Unit)
	old := New(config.Actions{Enabled: true, Upgrade: true}, Options{Version: "v1.0.0", Upgrade: r.upgrade})
	if old.Upgrades().State != UpgradeOff || len(old.Offer(SubjectRackward, inv)) != 0 {
		t.Error("offered without the helper")
	}
	// Not installed by install.sh (a container, a build from source): not even possible.
	_ = os.Remove(r.upgrade.Service)
	if st := old.Upgrades(); st.State != "" {
		t.Errorf("no unit: %+v", st)
	}
	var none *Runner
	if none.Upgrades().State != "" || none.Offer(SubjectRackward, inv) != nil {
		t.Error("no runner, no update")
	}
}

// In the container image the helper is what started Rackward, and says whether it may (decision 0168).
func TestUpgradeInAContainer(t *testing.T) {
	dir := t.TempDir()
	inv := Inventory{Latest: "1.1.0"}
	for helper, want := range map[string]string{"on": UpgradeReady, "off": UpgradeOff, "": ""} {
		f := UpgradeFiles{Container: true, Helper: helper, Request: filepath.Join(dir, "request"), Result: filepath.Join(dir, "result")}
		r := New(config.Actions{}, Options{Version: "v1.0.0", Upgrade: f})
		if st := r.Upgrades().State; st != want {
			t.Errorf("helper %q: %q, want %q", helper, st, want)
		}
		if got := len(r.Offer(SubjectRackward, inv)) == 1; got != (helper == "on") {
			t.Errorf("helper %q: offered %v", helper, got)
		}
	}
	r := New(config.Actions{}, Options{Version: "v1.0.0", Upgrade: UpgradeFiles{Container: true, Helper: "on",
		Request: filepath.Join(dir, "request"), Result: filepath.Join(dir, "result")}})
	a := find(t, r, SubjectRackward, config.ActionKindUpgrade, VerbUpgrade, inv)
	if _, err := r.Run(context.Background(), a); err != nil || strings.Contains(a.Via, "install.sh") {
		t.Fatalf("via %q: %v", a.Via, err)
	}
	if msg, _, found := r.CheckUpgrade(time.Now().Add(time.Hour)); !found || strings.Contains(msg, "journalctl") {
		t.Errorf("no answer: %q %v", msg, found)
	}
}
