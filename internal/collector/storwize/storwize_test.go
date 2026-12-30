package storwize

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"net"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

const fixture = "../../../testdata/storwize/synthetic-v5000"

func TestParse(t *testing.T) {
	raw, err := collector.ReadRaw(fixture)
	if err != nil {
		t.Fatal(err)
	}
	s, err := parse("san", raw, "10.0.0.51")
	if err != nil {
		t.Fatal(err)
	}
	d := s.Devices[0]
	if d.Name != "san-02" || d.Model != "Storwize V5000" || d.OSVersion != "7.8.1" || d.MgmtIP != "10.0.0.51" || len(d.MACs) != 3 {
		t.Errorf("device %+v", d)
	}
	if len(s.Interfaces) != 3 || s.Interfaces[0].SpeedMbps != 1000 || !s.Interfaces[0].OperUp || s.Interfaces[1].OperUp || len(s.Addresses) != 1 {
		t.Errorf("ports %+v %+v", s.Interfaces, s.Addresses)
	}
	h := map[string]model.Health{}
	for _, x := range s.Health {
		h[x.Key()] = x
	}
	for key, want := range map[string]model.HealthStatus{
		"sensor/Enclosure 1": model.HealthOK, "sensor/Enclosure 2": model.HealthWarning, "sensor/Canister 2, enclosure 2": model.HealthDegraded,
		"psu/Power supply 1, enclosure 1": model.HealthOK, "psu/Power supply 2, enclosure 1": model.HealthDegraded,
		"sensor/Battery 1, enclosure 1": model.HealthOK, "sensor/Battery 2, enclosure 1": model.HealthWarning, "sensor/Air, enclosure 2": model.HealthOK,
		"disk/1.1": model.HealthOK, "disk/1.2": model.HealthWarning, "disk/1.3": model.HealthDegraded, "disk/2.1": model.HealthOK,
		"pool/mdisk0": model.HealthOK, "pool/mdisk1": model.HealthDegraded, "storage/pool-hdd": model.HealthOK, "sensor/Volume test": model.HealthWarning,
	} {
		if h[key].Status != want {
			t.Errorf("%s = %+v, want %s", key, h[key], want)
		}
	}
	// Given out completely is normal; promised twice over can run full.
	if h["storage/pool-hdd"].UsedPct != nil || h["storage/pool-thin"].UsedPct == nil || *h["storage/pool-thin"].UsedPct != 75 {
		t.Errorf("pools %+v %+v", h["storage/pool-hdd"], h["storage/pool-thin"])
	}
	if len(s.Power) != 1 || *s.Power[0].Watts != 460 || *s.Power[0].TempC != 24 {
		t.Errorf("power %+v", s.Power)
	}
	if len(s.Storage) != 4 {
		t.Errorf("storage %+v", s.Storage)
	}
}

func TestSize(t *testing.T) {
	for in, want := range map[string]int64{"1024": 1024, "1.5KB": 1536, "2GB": 2 << 30, "": 0, "x": 0, "-1": 0} {
		if got := size(in); got != want {
			t.Errorf("size(%q) = %d, want %d", in, got, want)
		}
	}
}

type system struct {
	addr, key string
	mu        sync.Mutex
	commands  []string
	passwords int
}

// serve is a system that only knows the key exchange and cipher of its time.
func serve(t *testing.T) *system {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	x := &system{key: ssh.FingerprintSHA256(signer.PublicKey())}
	cfg := &ssh.ServerConfig{PasswordCallback: func(c ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) {
		x.mu.Lock()
		x.passwords++
		x.mu.Unlock()
		if c.User() != "rackward" || string(p) != "secret" {
			return nil, os.ErrPermission
		}
		return nil, nil
	}}
	cfg.KeyExchanges, cfg.Ciphers = []string{"diffie-hellman-group14-sha1"}, []string{"aes128-cbc"}
	cfg.AddHostKey(signer)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	x.addr = l.Addr().String()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go x.handle(c, cfg)
		}
	}()
	return x
}

func (x *system) handle(c net.Conn, cfg *ssh.ServerConfig) {
	defer func() { _ = c.Close() }()
	_, chans, reqs, err := ssh.NewServerConn(c, cfg)
	if err != nil {
		return
	}
	go ssh.DiscardRequests(reqs)
	for nc := range chans {
		ch, reqs, err := nc.Accept()
		if err != nil {
			return
		}
		for r := range reqs {
			if r.Type != "exec" {
				_ = r.Reply(false, nil)
				continue
			}
			_ = r.Reply(true, nil)
			line := string(r.Payload[4:])
			x.mu.Lock()
			x.commands = append(x.commands, line)
			x.mu.Unlock()
			name, _, _ := strings.Cut(line, " ")
			status := []byte{0, 0, 0, 0}
			if b, err := os.ReadFile(fixture + "/" + File(name)); err == nil && name != "lsenclosurestats" {
				_, _ = ch.Write(b)
			} else {
				_, _ = ch.Stderr().Write([]byte("CMMVC5709E [-delim] is not a supported parameter.\n"))
				status[3] = 1
			}
			_, _ = ch.SendRequest("exit-status", false, status)
			break
		}
		_ = ch.Close()
	}
}

func TestFetch(t *testing.T) {
	x := serve(t)
	cfg := config.Storwize{Name: "san", Enabled: true, Target: x.addr, Username: "rackward", Password: "secret"}
	all := collector.WithHealth(context.Background(), func(string) bool { return true })

	// Before its key is known, the password stays here.
	if _, err := New(cfg).Collect(all); err == nil || !strings.Contains(err.Error(), x.key) || !strings.Contains(err.Error(), "Nothing was sent") {
		t.Errorf("without a key: %v", err)
	}
	cfg.HostKey = "SHA256:another"
	if _, err := New(cfg).Collect(all); err == nil || !strings.Contains(err.Error(), "another SSH key") {
		t.Errorf("another key: %v", err)
	}
	if x.passwords != 0 {
		t.Fatalf("the password was sent %d times to a system nobody confirmed", x.passwords)
	}
	cfg.HostKey = " " + x.key
	s, err := New(cfg).Collect(context.Background())
	if err != nil || len(s.HealthRead) != 0 || s.Devices[0].Name != "san-02" {
		t.Fatalf("%v %+v", err, s)
	}
	x.mu.Lock()
	if !slices.Equal(x.commands, []string{"lssystem -delim ,", "lsportip -delim ,"}) {
		t.Errorf("sent %q", x.commands)
	}
	x.mu.Unlock()
	s, err = New(cfg).Collect(all)
	if err != nil || len(s.HealthPartly) != 1 || len(s.Warnings) != 1 || !strings.Contains(s.Warnings[0], "CMMVC5709E") {
		t.Fatalf("%v %+v", err, s)
	}
	x.mu.Lock()
	for _, c := range x.commands {
		if !strings.HasPrefix(c, "ls") {
			t.Errorf("sent %q", c)
		}
	}
	x.mu.Unlock()
	cfg.Password = "wrong"
	if _, err := New(cfg).Collect(all); err == nil || !strings.Contains(err.Error(), "account was refused") {
		t.Errorf("wrong password: %v", err)
	}
}
