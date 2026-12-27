package proxmox

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

// A VM that is off stays "stopped" while vzdump has it started, and in the seconds after, when the cluster's list still
// says "running" (decision 0140). A running VM in its backup stays up.
func TestVMStartedByItsBackup(t *testing.T) {
	files := map[string]string{
		"version":        `{"data":{"version":"9.2.1"}}`,
		"cluster/status": `{"data":[{"type":"node","name":"pve-01","ip":"10.0.0.2"}]}`,
		"nodes":          `{"data":[{"node":"pve-01","status":"online"},{"node":"pve-02","status":"offline"}]}`,
		"cluster/resources": `{"data":[
			{"type":"qemu","node":"pve-01","vmid":101,"name":"off-in-backup","status":"running"},
			{"type":"qemu","node":"pve-01","vmid":102,"name":"on-in-backup","status":"running"},
			{"type":"qemu","node":"pve-01","vmid":103,"name":"off-just-after","status":"running"},
			{"type":"qemu","node":"pve-01","vmid":104,"name":"on","status":"running"},
			{"type":"lxc","node":"pve-01","vmid":105,"name":"container","status":"running"},
			{"type":"qemu","node":"pve-02","vmid":106,"name":"elsewhere","status":"unknown"}]}`,
		"nodes/pve-01/network": `{"data":[]}`,
		"nodes/pve-01/qemu": `{"data":[{"vmid":101,"status":"running","lock":"backup"},{"vmid":"102","status":"running","lock":"backup"},
			{"vmid":103,"status":"stopped"},{"vmid":104,"status":"running"}]}`,
		"nodes/pve-01/qemu/101/status/current": `{"data":{"status":"running","qmpstatus":"prelaunch"}}`,
		"nodes/pve-01/qemu/102/status/current": `{"data":{"status":"running","qmpstatus":"running"}}`,
	}
	for _, id := range []string{"qemu/101", "qemu/102", "qemu/103", "qemu/104", "lxc/105"} {
		files["nodes/pve-01/"+id+"/config"] = `{"data":{"agent":"1"}}`
	}
	noList := false
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/api2/json/")
		if strings.HasSuffix(p, "/current") {
			asked = append(asked, p)
		}
		b, ok := files[p]
		if !ok || (noList && p == "nodes/pve-01/qemu") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		_, _ = w.Write([]byte(b))
	}))
	defer srv.Close()
	c, err := New(config.Proxmox{Common: config.Common{Name: "pve", URL: srv.URL}, TokenID: "a@pve!b", TokenSecret: "x"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	states := func() map[string]model.Status {
		t.Helper()
		snap, err := c.Collect(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]model.Status{}
		for _, g := range snap.Guests {
			out[g.Name] = g.Status
		}
		return out
	}
	want := map[string]model.Status{"off-in-backup": model.StatusDown, "on-in-backup": model.StatusUp, "off-just-after": model.StatusDown,
		"on": model.StatusUp, "container": model.StatusUp, "elsewhere": model.StatusUnknown}
	got := states()
	for n, w := range want {
		if got[n] != w {
			t.Errorf("%s: %q, want %q", n, got[n], w)
		}
	}
	if len(asked) != 2 {
		t.Errorf("only the VMs in a backup are asked one by one: %v", asked)
	}
	// Without the node's list, a VM is what the cluster says.
	noList = true
	if got := states(); got["off-in-backup"] != model.StatusUp {
		t.Errorf("no list: %v", got)
	}
	for _, f := range []string{VMListFile("pve-01"), VMStatusFile("pve-01", 101)} {
		if WireType(f) == nil {
			t.Errorf("%s: no wire type", f)
		}
	}
	if _, err := Parse("pve", collector.Raw{FileNodes: []byte(files["nodes"]), FileResources: []byte(files["cluster/resources"]),
		VMListFile("pve-01"): []byte("no json")}); err == nil {
		t.Error("a broken list isn't reported")
	}
}
