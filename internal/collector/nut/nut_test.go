package nut

import (
	"bufio"
	"context"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

func TestParse(t *testing.T) {
	raw, err := collector.ReadRaw("../../../testdata/nut/synthetic-2.8")
	if err != nil {
		t.Fatal(err)
	}
	s, err := Parse("n", raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Devices) != 2 || len(s.Power) != 2 || len(s.Health) != 4 || len(s.Warnings) != 1 {
		t.Fatalf("devices %d power %d health %d warnings %v", len(s.Devices), len(s.Power), len(s.Health), s.Warnings)
	}
	var rack, desk model.PowerInfo
	for _, p := range s.Power {
		if p.Name == "rack" {
			rack = p
		} else {
			desk = p
		}
	}
	if rack.State != model.UPSOnline || *rack.ChargePct != 100 || *rack.RuntimeS != 2310 || *rack.RatedW != 1000 ||
		rack.Watts != nil || *rack.LoadPct != 23 || rack.TestResult != "passed" || len(rack.Clients) != 2 || rack.Via != "NUT on 10.0.0.5:3493" {
		t.Errorf("rack: %+v", rack)
	}
	if desk.State != model.UPSOnBattery || !desk.LowBattery || *desk.Watts != 108 {
		t.Errorf("desk: %+v", desk)
	}
	for _, d := range s.Devices {
		if d.Name == "rack" && (d.Serial != "AS0000000003" || d.Model != "Smart-UPS 1500") {
			t.Errorf("rack device: %+v", d)
		}
		if d.Name == "desk" && (d.Serial != "" || d.Model != "CP1500EPFCLCD") {
			t.Errorf("desk device: %+v", d)
		}
	}
	for _, h := range s.Health {
		if h.Name == "desk" && h.Kind == model.HealthBattery && h.Status != model.HealthDegraded {
			t.Errorf("desk battery: %+v", h)
		}
	}
}

func TestWords(t *testing.T) {
	got := words(`VAR ups ups.mfr "A \"quoted\" one" ""`)
	if len(got) != 5 || got[3] != `A "quoted" one` || got[4] != "" {
		t.Errorf("%q", got)
	}
}

// A fake upsd: answers the fixture and records every command.
func TestFetchSendsOnlyReads(t *testing.T) {
	raw, _ := collector.ReadRaw("../../../testdata/nut/synthetic-2.8")
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	var mu sync.Mutex
	var cmds []string
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				r := bufio.NewReader(c)
				for {
					l, err := r.ReadString('\n')
					if err != nil {
						return
					}
					l = strings.TrimSpace(l)
					mu.Lock()
					cmds = append(cmds, l)
					mu.Unlock()
					f := strings.Fields(l)
					switch {
					case l == "LIST UPS":
						_, _ = c.Write(raw[FileUPS])
					case len(f) == 3 && f[0] == "LIST" && f[1] == "VAR":
						_, _ = c.Write(raw[VarsFile(f[2])])
					case len(f) == 3 && f[0] == "LIST" && f[1] == "CLIENT":
						if b, ok := raw[ClientsFile(f[2])]; ok {
							_, _ = c.Write(b)
						} else {
							_, _ = c.Write([]byte("ERR ACCESS-DENIED\n"))
						}
					case len(f) == 4 && f[0] == "GET":
						_, _ = c.Write([]byte("VAR " + f[2] + " ups.status \"OL\"\n"))
					case l == "LOGOUT":
						_, _ = c.Write([]byte("OK Goodbye\n"))
						return
					default:
						_, _ = c.Write([]byte("ERR UNKNOWN-COMMAND\n"))
					}
				}
			}(c)
		}
	}()
	c, err := New(config.NUT{Name: "n", Target: ln.Addr().String()}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s, err := c.Collect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Power) != 2 {
		t.Errorf("power: %d", len(s.Power))
	}
	w, err := c.WatchPower(ctx)
	if err != nil || !strings.Contains(w, `ups.status "OL"`) {
		t.Errorf("watch %q %v", w, err)
	}
	time.Sleep(50 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if len(cmds) == 0 {
		t.Fatal("no commands recorded")
	}
	for _, l := range cmds {
		if !allowed(l) {
			t.Errorf("sent %q", l)
		}
	}
	if allowed("SET VAR rack ups.delay.shutdown 10") || allowed("INSTCMD rack load.off") || allowed("FSD rack") || allowed("LOGIN rack") {
		t.Error("allow-list lets a write through")
	}
}

// A server that lists a UPS without a name (decision 0131): no UPS, no panic,
// also while watching for a power cut.
func TestLineWithoutAName(t *testing.T) {
	if got := parseList([]byte("BEGIN LIST UPS\nUPS \nUPS rack \"Rack\"\nEND LIST UPS\n"), "UPS"); len(got) != 1 || got[0][0] != "rack" {
		t.Errorf("parseList = %q", got)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				s := bufio.NewScanner(c)
				for s.Scan() {
					answer := "OK\n"
					if s.Text() == "LIST UPS" {
						answer = "BEGIN LIST UPS\nUPS \nEND LIST UPS\n"
					}
					_, _ = c.Write([]byte(answer))
				}
			}()
		}
	}()
	c, err := New(config.NUT{Name: "n", Target: ln.Addr().String()}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := c.WatchPower(ctx); err != nil {
		t.Logf("watch: %v", err) // an error is fine
	}
}
