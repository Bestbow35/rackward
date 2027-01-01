package crowdsec

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

func TestParse(t *testing.T) {
	raw, err := collector.ReadRaw("../../../testdata/crowdsec/synthetic-1.8")
	if err != nil {
		t.Fatal(err)
	}
	snap, err := Parse("cs", raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Devices) != 1 || snap.Devices[0].MgmtIP != "10.0.0.5" || !snap.Devices[0].Observed {
		t.Errorf("only the server is a device: %+v", snap.Devices)
	}
	b := snap.Blockers[0]
	if b.Total != 5 || len(b.Blocked) != 5 || b.Lists == nil || b.Lists.Total != 15240 {
		t.Fatalf("blocker = %+v", b)
	}
	if x := b.Blocked[0]; x.Value != "10.0.0.71" || !x.Private() || x.ByHand {
		t.Errorf("the private address comes first: %+v", x)
	}
	if x := b.Blocked[1]; x.Value != "203.0.113.77" || x.Scenario != "crowdsecurity/ssh-bf" || x.Until.Format("15:04") != "15:59" {
		t.Errorf("blocked twice, the longer one counts: %+v", x)
	}
	if c := b.Causes[0]; c.Scenario != "" || c.Count != 3 {
		t.Errorf("by hand = %+v", b.Causes)
	}
	if x := b.Blocked[3]; x.Scope != model.BlockRange || x.Type != "captcha" {
		t.Errorf("range = %+v", x)
	}
}

func TestFetch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method != http.MethodGet || r.URL.Path != "/v1/decisions":
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		case r.Header.Get("X-Api-Key") != "key":
			http.Error(w, `{"message":"access forbidden"}`, http.StatusForbidden)
		case strings.Contains(r.URL.Query().Get("origins"), "CAPI"):
			_, _ = fmt.Fprint(w, `[{"id":1,"origin":"CAPI","scenario":"ssh:bruteforce","value":"203.0.113.1"},
				{"id":2,"origin":"CAPI","scenario":"http:scan","value":"203.0.113.2"},{"id":3,"origin":"lists","scenario":"some-list","value":"203.0.113.3"}]`)
		default:
			_, _ = fmt.Fprint(w, "null\n")
		}
	}))
	defer srv.Close()
	fetch := func(ctx context.Context, url, key string) (collector.Raw, error) {
		c, err := New(config.CrowdSec{Common: config.Common{Name: "cs", URL: url}, APIKey: key}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return c.Fetch(ctx)
	}
	raw, err := fetch(t.Context(), srv.URL+"/", "key")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := raw[FileLists]; ok {
		t.Error("the lists are read only with health")
	}
	if snap, err := Parse("cs", raw); err != nil || snap.Blockers[0].Total != 0 || snap.Blockers[0].Lists != nil {
		t.Errorf("nothing blocked: %+v, %v", snap, err)
	}
	raw, err = fetch(collector.WithHealth(t.Context(), func(string) bool { return true }), srv.URL, "key")
	if err != nil {
		t.Fatal(err)
	}
	snap, err := Parse("cs", raw)
	if err != nil {
		t.Fatal(err)
	}
	if l := snap.Blockers[0].Lists; l == nil || l.Total != 3 || l.From[0] != (model.BlockCount{Scenario: "CAPI", Count: 2}) {
		t.Errorf("lists = %+v", l)
	}
	if strings.Contains(string(raw[FileLists]), "203.0.113") {
		t.Error("a list's addresses are kept")
	}
	if _, err := fetch(t.Context(), srv.URL, "wrong"); err == nil || !strings.Contains(err.Error(), "refused the key") {
		t.Errorf("a wrong key: %v", err)
	}
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprint(w, "<html>") }))
	defer page.Close()
	if _, err := fetch(t.Context(), page.URL, "key"); err == nil || !strings.Contains(err.Error(), "doesn't answer as CrowdSec") {
		t.Errorf("a web page: %v", err)
	}
}
