package api

import (
	"context"
	"encoding/csv"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/ipam"
	"github.com/Bestbow35/rackward/internal/store"
)

func recordAt(t *testing.T, rep ipam.Report, ip string) *ipam.Record {
	t.Helper()
	for _, s := range rep.Subnets {
		for _, x := range s.IPs {
			if x.IP == ip {
				return x.Record
			}
		}
	}
	for _, x := range rep.Outside {
		if x.IP == ip {
			return x.Record
		}
	}
	return nil
}

// Writing down an address, who may, and who reads what (decision 0199).
func TestIPRecordsAPI(t *testing.T) {
	l, viewer, _ := newViewerLab(t, nil)
	records := l.url + "/api/ip-records"
	resp, body := do(t, l.c, "POST", records, `{"ip":"198.51.100.20","name":"hvac-01","description":"=Heating, don't scan","contact":"Facilities","status":"planned"}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("add: %d %s", resp.StatusCode, body)
	}
	one := records + "/" + itoa(decode[struct{ ID int64 }](t, body).ID)
	for _, c := range []struct {
		body, says string
		code       int
	}{
		{`{"ip":"198.51.100.20","name":"twice"}`, "already has a record (hvac-01)", http.StatusConflict},
		{`{"ip":"nonsense","name":"x"}`, "is not an IP address", http.StatusBadRequest},
		{`{"ip":"198.51.100.21"}`, "give it a name or a description", http.StatusBadRequest},
		{`{"ip":"198.51.100.21","name":"x","device_id":"dev_nope"}`, "no such device", http.StatusBadRequest},
		{`{"ip":"198.51.100.21","name":"x","owner":"me"}`, "", http.StatusBadRequest},
	} {
		if resp, body := do(t, l.c, "POST", records, c.body); resp.StatusCode != c.code || !strings.Contains(body, c.says) {
			t.Errorf("%s: %d %s", c.body, resp.StatusCode, body)
		}
	}

	// People read all of it, whether they may change it or not. A token gets the name and the status.
	for who, c := range map[string]*http.Client{"admin": l.c, "view-only": viewer} {
		_, body := do(t, c, "GET", l.url+"/api/ipam", "")
		if r := recordAt(t, decode[ipam.Report](t, body), "198.51.100.20"); r == nil || r.Name != "hvac-01" || r.Status != store.IPPlanned ||
			r.Description == "" || r.Contact != "Facilities" || (r.UpdatedBy == "") {
			t.Errorf("%s reads %+v", who, r)
		}
	}
	token, _ := l.mint(t, "dashboard")
	_, body = do(t, nil, "GET", l.url+"/api/ipam", "", bearerOf(token)...)
	if r := recordAt(t, decode[ipam.Report](t, body), "198.51.100.20"); r == nil || *r != (ipam.Record{Name: "hvac-01", Status: store.IPPlanned}) {
		t.Errorf("a token reads %+v", r)
	}

	// The export has the descriptions, so tokens don't get it. A cell can't become a formula.
	if code := l.code(t, nil, "GET", "/api/ipam.csv", "", bearerOf(token)...); code != http.StatusForbidden {
		t.Errorf("export with a token: %d", code)
	}
	resp, body = do(t, viewer, "GET", l.url+"/api/ipam.csv", "")
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(body, "\uFEFFAddress,") || !strings.Contains(resp.Header.Get("Content-Disposition"), ".csv") {
		t.Fatalf("export: %d %.80s", resp.StatusCode, body)
	}
	rows, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(body, "\uFEFF"))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range rows {
		if r[0] == "198.51.100.20" {
			found = true
			if r[1] != "hvac-01" || r[2] != "'=Heating, don't scan" || r[3] != "Facilities" || r[4] != "planned" || r[5] != "planned" || r[12] != "by hand" {
				t.Errorf("exported %q", r)
			}
		}
	}
	if !found || len(rows) < 5 {
		t.Errorf("%d rows, the record among them: %v", len(rows), found)
	}

	// Only an admin writes.
	for _, m := range []string{"PUT", "DELETE"} {
		if resp, _ := do(t, viewer, m, one, `{"ip":"198.51.100.20","name":"mine"}`); resp.StatusCode != http.StatusForbidden {
			t.Errorf("%s as a view-only user: %d", m, resp.StatusCode)
		}
		if resp, _ := do(t, nil, m, one, `{"ip":"198.51.100.20","name":"mine"}`, bearerOf(token)...); resp.StatusCode != http.StatusForbidden {
			t.Errorf("%s with a token: %d", m, resp.StatusCode)
		}
	}
	if resp, body := do(t, l.c, "PUT", one, `{"ip":"198.51.100.20","name":"hvac-01","status":"in_use"}`); resp.StatusCode != http.StatusNoContent {
		t.Errorf("change: %d %s", resp.StatusCode, body)
	}
	if list, _ := l.st.IPRecords(context.Background()); len(list) != 1 || list[0].Status != store.IPInUse || list[0].Description != "" {
		t.Errorf("changed to %+v", list)
	}
	if code := l.code(t, l.c, "PUT", "/api/ip-records/999", `{"ip":"198.51.100.22","name":"x"}`); code != http.StatusNotFound {
		t.Errorf("change one that isn't there: %d", code)
	}
	if resp, _ := do(t, l.c, "DELETE", one, ""); resp.StatusCode != http.StatusNoContent {
		t.Errorf("remove: %d", resp.StatusCode)
	}
	if code := l.code(t, l.c, "DELETE", "/api/ip-records/x", ""); code != http.StatusNotFound {
		t.Errorf("remove nonsense: %d", code)
	}
	_, body = do(t, l.c, "GET", l.url+"/api/ipam", "")
	if r := recordAt(t, decode[ipam.Report](t, body), "198.51.100.20"); r != nil {
		t.Errorf("still there: %+v", r)
	}
}

// An assistant learns an address's name and whether it is planned, and that it isn't free, but not what else is written there.
func TestIPRecordsInMCP(t *testing.T) {
	st := demoStore(t)
	// Without a login, where the MCP server's requests come from an admin.
	u := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}}).URL
	free := callTool(t, u, "ipam", map[string]any{"subnet": "10.10.0.1"})["next_free"].(string)
	if resp, body := do(t, nil, "POST", u+"/api/ip-records", `{"ip":"`+free+`","name":"nas-02","status":"planned","description":"SECRET-text","contact":"SECRET-who"}`); resp.StatusCode != http.StatusCreated {
		t.Fatalf("add: %d %s", resp.StatusCode, body)
	}
	sub := callTool(t, u, "ipam", map[string]any{"subnet": "10.10.0.1", "limit": 100})
	if sub["next_free"] == free {
		t.Errorf("%s is still offered", free)
	}
	want := map[string]any{"name": "nas-02", "status": "planned"}
	found := callTool(t, u, "find", map[string]any{"address": free})
	if mustJSON(found["written_down"]) != mustJSON(want) {
		t.Errorf("find: %v", found)
	}
	if s := mustJSON(sub); !strings.Contains(s, `"written_down":`+mustJSON(want)) {
		t.Errorf("ipam: %s", s)
	}
	if s := mustJSON(sub) + mustJSON(found); strings.Contains(s, "SECRET") {
		t.Error("the description or contact went to the assistant")
	}
	// The page, on the same server, has them.
	if _, body := do(t, nil, "GET", u+"/api/ipam", ""); !strings.Contains(body, "SECRET-text") || !strings.Contains(body, "SECRET-who") {
		t.Error("the page lacks the description or contact")
	}
}

// Naming a subnet: who may, who reads it, and going back to the reported name.
func TestSubnetNameAPI(t *testing.T) {
	l, viewer, _ := newViewerLab(t, nil)
	token, _ := l.mint(t, "dashboard")
	first := func(c *http.Client, hdr ...string) ipam.Subnet {
		t.Helper()
		_, body := do(t, c, "GET", l.url+"/api/ipam", "", hdr...)
		rep := decode[ipam.Report](t, body)
		if len(rep.Subnets) == 0 {
			t.Fatal("no subnets")
		}
		return rep.Subnets[0]
	}
	was := first(l.c)
	put := func(c *http.Client, cidr, name string, hdr ...string) int {
		t.Helper()
		resp, _ := do(t, c, "PUT", l.url+"/api/ip-subnets", `{"cidr":"`+cidr+`","name":"`+name+`"}`, hdr...)
		return resp.StatusCode
	}
	for want, got := range map[int]int{
		http.StatusBadRequest: put(l.c, "10.0.0.5/24", "x"),
		http.StatusForbidden:  put(viewer, was.CIDR, "x"),
	} {
		if got != want {
			t.Errorf("%d, want %d", got, want)
		}
	}
	if code := put(nil, was.CIDR, "x", bearerOf(token)...); code != http.StatusForbidden {
		t.Errorf("with a token: %d", code)
	}
	if s := first(l.c); s.Named {
		t.Errorf("named after refusals: %+v", s.Name)
	}
	if code := put(l.c, was.CIDR, "Clients"); code != http.StatusNoContent {
		t.Fatalf("name: %d", code)
	}
	for who, s := range map[string]ipam.Subnet{"admin": first(l.c), "view-only": first(viewer), "token": first(nil, bearerOf(token)...)} {
		if s.Name != "Clients" || !s.Named || s.Reported != was.Name {
			t.Errorf("%s reads %q %v %q", who, s.Name, s.Named, s.Reported)
		}
	}
	if _, body := do(t, l.c, "GET", l.url+"/api/ipam.csv", ""); !strings.Contains(body, was.CIDR+",Clients,") {
		t.Error("the export has the old name")
	}
	if code := put(l.c, was.CIDR, ""); code != http.StatusNoContent {
		t.Fatalf("clear: %d", code)
	}
	if s := first(l.c); s.Name != was.Name || s.Named || s.Reported != "" {
		t.Errorf("cleared: %q %v %q, was %q", s.Name, s.Named, s.Reported, was.Name)
	}
}

// An assistant finds a renamed subnet by either name.
func TestSubnetNameInMCP(t *testing.T) {
	u := apiServer(t, Deps{Data: demoStore(t), Auth: AuthConfig{Mode: AuthNone}}).URL
	was, cidr := "", ""
	_, body := do(t, nil, "GET", u+"/api/ipam", "")
	for _, s := range decode[ipam.Report](t, body).Subnets {
		if s.Name != "" {
			was, cidr = s.Name, s.CIDR
		}
	}
	if resp, body := do(t, nil, "PUT", u+"/api/ip-subnets", `{"cidr":"`+cidr+`","name":"Quite another"}`); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}
	for _, want := range []string{was, "quite another", cidr} {
		if got := callTool(t, u, "ipam", map[string]any{"subnet": want}); got["cidr"] != cidr || got["name"] != "Quite another" || got["reported_name"] != was {
			t.Errorf("%s: %v %v %v", want, got["cidr"], got["name"], got["reported_name"])
		}
	}
}

// A subnet's VLAN said by hand, and a virtual address (decision 0208).
func TestSubnetVLANAndVirtualIPAPI(t *testing.T) {
	l, viewer, _ := newViewerLab(t, nil)
	read := func() ipam.Report {
		_, body := do(t, l.c, "GET", l.url+"/api/ipam", "")
		return decode[ipam.Report](t, body)
	}
	before := read().Subnets[0]
	set := func(c *http.Client, body string) int {
		resp, _ := do(t, c, "PUT", l.url+"/api/subnet-vlans", body)
		return resp.StatusCode
	}
	body := `{"cidr":"` + before.CIDR + `","vlan":321}`
	if code := set(viewer, body); code != http.StatusForbidden {
		t.Errorf("view-only: %d", code)
	}
	for _, bad := range []string{`{"cidr":"nonsense","vlan":1}`, `{"cidr":"` + before.CIDR + `","vlan":4095}`} {
		if code := set(l.c, bad); code != http.StatusBadRequest {
			t.Errorf("%s: %d", bad, code)
		}
	}
	if code := set(l.c, body); code != http.StatusNoContent {
		t.Fatalf("set: %d", code)
	}
	rep := read()
	if s := rep.Subnets[0]; s.VLAN != 321 || !s.VLANByHand || s.VLANFound != before.VLAN {
		t.Errorf("assigned: %+v, before %d", s, before.VLAN)
	}
	listed := false
	for _, v := range rep.VLANs {
		listed = listed || v.ID == 321 && !v.Found // only said by hand
	}
	if !listed {
		t.Errorf("VLAN 321 isn't listed: %+v", rep.VLANs)
	}
	if code := set(l.c, `{"cidr":"`+before.CIDR+`","vlan":0}`); code != http.StatusNoContent {
		t.Fatalf("take back: %d", code)
	}
	if s := read().Subnets[0]; s.VLAN != before.VLAN || s.VLANByHand {
		t.Errorf("taken back: %+v", s)
	}

	// Virtual alone is something to keep: no name needed.
	resp, out := do(t, l.c, "POST", l.url+"/api/ip-records", `{"ip":"198.51.100.30","virtual":true}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("add: %d %s", resp.StatusCode, out)
	}
	if r := recordAt(t, read(), "198.51.100.30"); r == nil || !r.Virtual {
		t.Errorf("record %+v", r)
	}
}

// A number a source reports links the subnet to that VLAN (decision 0208).
func TestSubnetOnADiscoveredVLAN(t *testing.T) {
	l, _, _ := newViewerLab(t, nil)
	read := func() ipam.Report {
		_, body := do(t, l.c, "GET", l.url+"/api/ipam", "")
		return decode[ipam.Report](t, body)
	}
	rep := read()
	var vlan ipam.VLAN
	for _, v := range rep.VLANs {
		if v.Found {
			vlan = v
			break
		}
	}
	var cidr string
	for _, s := range rep.Subnets {
		if s.VLAN != vlan.ID {
			cidr = s.CIDR
			break
		}
	}
	if vlan.ID == 0 || cidr == "" {
		t.Fatalf("the lab has no VLAN and subnet to join: %+v", rep.VLANs)
	}
	if resp, body := do(t, l.c, "PUT", l.url+"/api/subnet-vlans", `{"cidr":"`+cidr+`","vlan":`+itoa(int64(vlan.ID))+`}`); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("set: %d %s", resp.StatusCode, body)
	}
	for _, v := range read().VLANs {
		if v.ID == vlan.ID && v.Found && v.Name == vlan.Name && slices.Contains(v.Subnets, cidr) {
			return
		}
	}
	t.Errorf("%s isn't linked to VLAN %+v", cidr, vlan)
}
