package msa

import (
	"context"
	"crypto/md5" //nolint:gosec // the array's own login scheme
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

const fixture = "../../../testdata/msa/synthetic-p2000-g3"

func md5hex(s string) string {
	m := md5.Sum([]byte(s)) //nolint:gosec // the array's own login scheme
	return hex.EncodeToString(m[:])
}

func TestParse(t *testing.T) {
	raw, err := collector.ReadRaw(fixture)
	if err != nil {
		t.Fatal(err)
	}
	s, err := parse("san", raw, "10.0.0.41")
	if err != nil {
		t.Fatal(err)
	}
	d := s.Devices[0]
	if d.Name != "san-01" || d.Model != "P2000 G3 SAS" || d.OSVersion != "TS251P006-02" || d.MgmtIP != "10.0.0.41" || len(d.MACs) != 2 {
		t.Errorf("device %+v", d)
	}
	if len(s.Interfaces) != 2 || s.Interfaces[0].Label != "Controller A" || !s.Interfaces[0].OperUp || s.Interfaces[0].SpeedMbps != 100 || s.Interfaces[1].OperUp || len(s.Addresses) != 1 {
		t.Errorf("ports %+v, addresses %+v", s.Interfaces, s.Addresses)
	}
	h := map[string]model.Health{}
	for _, x := range s.Health {
		if _, twice := h[x.Key()]; twice {
			t.Errorf("%s twice", x.Key())
		}
		h[x.Key()] = x
	}
	for key, want := range map[string]model.HealthStatus{
		"sensor/Controller A": model.HealthOK, "sensor/Controller B": model.HealthDegraded, "sensor/Enclosure 1": model.HealthOK,
		"pool/vd01": model.HealthOK, "pool/vd02": model.HealthDegraded,
		"disk/1.1": model.HealthOK, "disk/1.3": model.HealthDegraded, "disk/1.4": model.HealthWarning, "disk/1.5": model.HealthOK, "disk/1.6": model.HealthOK,
		"psu/PSU 1, Left, enclosure 1": model.HealthOK, "psu/PSU 2, Right, enclosure 1": model.HealthDegraded,
		"sensor/Fan 1 Enclosure 1, Left":                    model.HealthOK,
		"sensor/On-Board Temperature 1-Ctlr A, enclosure 1": model.HealthOK, "sensor/Overall Unit Status, enclosure 1": model.HealthWarning,
		"sensor/Voltage 5V Loc: right-PSU, enclosure 1": model.HealthDegraded, "sensor/Host port A1": model.HealthOK,
	} {
		if h[key].Status != want {
			t.Errorf("%s = %+v, want %s", key, h[key], want)
		}
	}
	if len(h) != 19 {
		t.Errorf("%d items: %v", len(h), h)
	}
	if p := h["pool/vd01"]; p.UsedPct != nil || p.Detail["size"] != int64(1757812500*512) {
		t.Errorf("a vdisk given out completely isn't full: %+v", p)
	}
	if x := h["disk/1.6"]; x.TempC == nil || *x.TempC != 31 {
		t.Errorf("temperature %+v", x)
	}
	if len(s.Storage) != 4 {
		t.Errorf("storage %+v", s.Storage)
	}
}

// array answers like a P2000; with sha it only knows the newer login.
func array(t *testing.T, sha bool, asked *[]string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*asked = append(*asked, r.URL.Path)
		cmd := strings.TrimPrefix(r.URL.Path, "/api/")
		status := func(code, text string) {
			_, _ = w.Write([]byte(`<RESPONSE VERSION="L100"><OBJECT basetype="status" name="status" oid="1"><PROPERTY name="response">` + text +
				`</PROPERTY><PROPERTY name="return-code">` + code + `</PROPERTY></OBJECT></RESPONSE>`))
		}
		if hash, ok := strings.CutPrefix(cmd, "login/"); ok {
			want := md5hex("rackward_secret")
			if sha {
				s := sha256.Sum256([]byte("rackward_secret"))
				want = hex.EncodeToString(s[:])
			}
			if hash == want {
				status("1", "session-1")
			} else {
				status("2", "Authentication Unsuccessful")
			}
			return
		}
		if r.Header.Get("sessionKey") != "session-1" || r.Header.Get("dataType") != "api" {
			t.Errorf("%s without its session", cmd)
		}
		if cmd == "exit" {
			status("0", "")
			return
		}
		if cmd == "show/ports" {
			status("-10028", "The command is ambiguous.")
			return
		}
		b, err := os.ReadFile(fixture + "/" + File(cmd))
		if err != nil {
			t.Errorf("asked for %s", cmd)
		}
		_, _ = w.Write(b)
	}))
}

func TestFetch(t *testing.T) {
	for _, sha := range []bool{false, true} {
		var asked []string
		srv := array(t, sha, &asked)
		c, err := New(config.MSA{Common: config.Common{Name: "san", Enabled: true, URL: srv.URL}, Username: "rackward", Password: "secret"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		s, err := c.Collect(context.Background())
		if err != nil || len(s.Health) != 0 || len(s.HealthRead) != 0 {
			t.Fatalf("%v %+v", err, s)
		}
		if asked[len(asked)-1] != "/api/exit" {
			t.Errorf("not logged out: %v", asked)
		}
		s, err = c.Collect(collector.WithHealth(context.Background(), func(string) bool { return true }))
		if err != nil || len(s.HealthRead) != 1 || len(s.HealthPartly) != 1 || len(s.Warnings) != 1 || !strings.Contains(s.Warnings[0], "ambiguous") {
			t.Fatalf("%v %+v", err, s.Warnings)
		}
		// This API also makes changes with GET: nothing but the list leaves.
		n := len(asked)
		for _, p := range []string{"/api/create/vdisk/level/r5/disks/1.1-3/vd01", "/api/delete/volumes/v1", "/api/show/disks/x", "/api/show/system?x=1", "/"} {
			if _, err := httpx.Get(context.Background(), c.hc, srv.URL+p); err == nil {
				t.Errorf("%s was let through", p)
			}
		}
		if len(asked) != n {
			t.Errorf("sent: %v", asked[n:])
		}
		srv.Close()
	}
}

// The login's hash is as good as the password: no error may show it.
func TestLoginErrorsHideTheHash(t *testing.T) {
	var asked []string
	srv := array(t, false, &asked)
	bad := func(u string) string {
		c, err := New(config.MSA{Common: config.Common{Name: "san", Enabled: true, URL: u}, Username: "rackward", Password: "wrong"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		_, err = c.Collect(context.Background())
		if err == nil {
			t.Fatal("no error")
		}
		if strings.Contains(err.Error(), md5hex("rackward_wrong")) || strings.Contains(err.Error(), "login/") {
			t.Errorf("shows the hash: %v", err)
		}
		return err.Error()
	}
	if e := bad(srv.URL); !strings.Contains(e, "account was refused (Authentication Unsuccessful)") {
		t.Error(e)
	}
	url := srv.URL
	srv.Close()
	bad(url) // nothing listens
	missing := httptest.NewServer(http.NotFoundHandler())
	defer missing.Close()
	if e := bad(missing.URL); !strings.Contains(e, "management port") {
		t.Error(e)
	}
}
