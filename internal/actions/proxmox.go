package actions

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
)

// pveHost starts and stops guests of one Proxmox source.
type pveHost struct{ c *client }

const pveNode = `/api2/json/nodes/[A-Za-z0-9][A-Za-z0-9.-]*`

var pveRules = []rule{
	allow(http.MethodGet, `/api2/json/cluster/resources`),
	allow(http.MethodGet, pveNode+`/(qemu|lxc)/[0-9]+/config`),
	allow(http.MethodPost, pveNode+`/(qemu|lxc)/[0-9]+/status/(start|shutdown|reboot|stop)`),
	allow(http.MethodGet, pveNode+`/tasks/UPID:[^/]+/status`),
}

func newPVE(e config.ActionProxmox, log *slog.Logger) (*pveHost, error) {
	t := e.ActionTarget
	t.URL = strings.TrimSuffix(strings.TrimRight(t.URL, "/"), "/api2/json")
	auth := "PVEAPIToken=" + e.TokenID + "=" + e.TokenSecret
	c, err := newClient(clientOptions{target: t, label: "proxmox", rules: pveRules, log: log,
		decorate: func(r *http.Request) { r.Header.Set("Authorization", auth) }})
	if err != nil {
		return nil, err
	}
	return &pveHost{c: c}, nil
}

// offerGuest: power for a VM or container a Proxmox source with an action
// entry reports.
func (r *Runner) offerGuest(d *diff.Device) []Action {
	if !d.Present || (d.GuestKind != model.GuestVM && d.GuestKind != model.GuestLXC) {
		return nil
	}
	i := slices.IndexFunc(d.Sources, func(s string) bool { return r.proxmox[s] != nil })
	if i < 0 {
		return nil
	}
	src := d.Sources[i]
	h, dev := r.proxmox[src], *d
	what := "VM"
	if d.GuestKind == model.GuestLXC {
		what = "container"
	}
	mk := func(verb, label, detail string, dangerous bool) Action {
		a := Action{Kind: config.ActionKindGuestPower, Verb: verb, Label: label, Target: nameOf(d), Via: "Proxmox " + src,
			Detail: fmt.Sprintf(detail, what+" "+d.GuestID), Dangerous: dangerous,
			run: func(ctx context.Context) (Result, error) { return h.power(ctx, &dev, verb, r.poll) }}
		if dangerous {
			a.Affects = []string{d.ID}
		}
		return a
	}
	if d.Status != model.StatusUp {
		return []Action{mk(VerbStart, "Start", "Proxmox starts %s.", false)}
	}
	return []Action{
		mk(VerbShutdown, "Shut down", "Proxmox asks %s to shut down cleanly. It stays off until started again.", true),
		mk(VerbReboot, "Reboot", "Proxmox shuts %s down cleanly and starts it again.", true),
		mk(VerbStop, "Power off", "Proxmox cuts the power of %s at once: no clean shutdown, unsaved data is lost.", true),
	}
}

type pveResource struct {
	Type string `json:"type"`
	VMID int    `json:"vmid"`
	Node string `json:"node"`
	Name string `json:"name"`
}

var anyMAC = regexp.MustCompile(`(?i)\b[0-9a-f]{2}(?::[0-9a-f]{2}){5}\b`)

// power runs one status change on the guest d, after checking that its VMID
// is still that guest (Proxmox reuses VMIDs).
func (h *pveHost) power(ctx context.Context, d *diff.Device, verb string, poll time.Duration) (Result, error) {
	typ := "qemu"
	if d.GuestKind == model.GuestLXC {
		typ = "lxc"
	}
	vmid, err := strconv.Atoi(d.GuestID)
	if err != nil {
		return Result{}, fmt.Errorf("%q is not a VMID", d.GuestID)
	}
	var res struct {
		Data []pveResource `json:"data"`
	}
	if err := h.c.getJSON(ctx, "/api2/json/cluster/resources", url.Values{"type": {"vm"}}, &res); err != nil {
		return Result{}, err
	}
	i := slices.IndexFunc(res.Data, func(x pveResource) bool { return x.VMID == vmid && x.Type == typ })
	if i < 0 {
		return Result{}, fmt.Errorf("the action's token sees no %s %d (gone, or the token lacks VM.Audit on it)", typ, vmid)
	}
	g := res.Data[i]
	base := "/api2/json/nodes/" + g.Node + "/" + typ + "/" + strconv.Itoa(vmid)
	if !sameHost(g.Name, d.SourceName()) && !sameHost(g.Name, d.Hostname) {
		var cfg struct {
			Data map[string]any `json:"data"`
		}
		if err := h.c.getJSON(ctx, base+"/config", nil, &cfg); err != nil {
			return Result{}, err
		}
		if !sharesMAC(cfg.Data, d.MACs) {
			return Result{}, fmt.Errorf("%s %d is now %q, not %q: nothing was done (scan again)", typ, vmid, g.Name, cmp.Or(d.SourceName(), nameOf(d)))
		}
	}
	b, _, err := h.c.do(ctx, request{method: http.MethodPost, path: base + "/status/" + verb})
	if err != nil {
		return Result{}, err
	}
	var task struct {
		Data string `json:"data"`
	}
	if err := json.Unmarshal(b, &task); err != nil || !strings.HasPrefix(task.Data, "UPID:") {
		return Result{Message: "Proxmox accepted it", Pending: true}, nil
	}
	return h.wait(ctx, g.Node, task.Data, poll)
}

func sharesMAC(cfg map[string]any, macs []string) bool {
	for k, v := range cfg {
		s, ok := v.(string)
		if !ok || !strings.HasPrefix(k, "net") {
			continue
		}
		for _, m := range anyMAC.FindAllString(s, -1) {
			if slices.Contains(macs, model.MustMAC(m)) {
				return true
			}
		}
	}
	return false
}

// wait follows the task until Proxmox says how it ended.
func (h *pveHost) wait(ctx context.Context, node, upid string, poll time.Duration) (Result, error) {
	path := "/api2/json/nodes/" + node + "/tasks/" + upid + "/status"
	for {
		var st struct {
			Data struct {
				Status     string `json:"status"`
				ExitStatus string `json:"exitstatus"`
			} `json:"data"`
		}
		if err := h.c.getJSON(ctx, path, nil, &st); err != nil {
			if errors.Is(err, context.DeadlineExceeded) {
				return Result{Message: "Proxmox accepted it and is still working on it", Pending: true}, nil
			}
			return Result{Message: "Proxmox accepted it, but its result couldn't be read: " + err.Error(), Pending: true}, nil
		}
		if st.Data.Status == "stopped" {
			switch x := st.Data.ExitStatus; {
			case x == "OK":
				return Result{Message: "done"}, nil
			case strings.HasPrefix(x, "WARNINGS"):
				return Result{Message: "done, with " + strings.ToLower(x) + " in the Proxmox task log"}, nil
			default:
				return Result{}, fmt.Errorf("the Proxmox task failed: %s", x)
			}
		}
		select {
		case <-ctx.Done():
			return Result{Message: "Proxmox accepted it and is still working on it", Pending: true}, nil
		case <-time.After(poll):
		}
	}
}
