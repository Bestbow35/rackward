package actions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
)

// unifiSite reboots access points and power-cycles ports of one controller.
type unifiSite struct {
	c             *client
	allow         []string
	login, logout string
	api           string // …/api/s/<site>
	user, pass    string
}

func newUniFi(e config.ActionUniFi, log *slog.Logger) (*unifiSite, error) {
	u := &unifiSite{allow: e.Allow, login: "/api/auth/login", logout: "/api/auth/logout", user: e.Username, pass: e.Password}
	prefix := "/proxy/network"
	if e.Flavor == "controller" {
		prefix, u.login, u.logout = "", "/api/login", "/api/logout"
	}
	u.api = prefix + "/api/s/" + e.Site
	c, err := newClient(clientOptions{target: e.ActionTarget, label: "unifi", log: log, rules: []rule{
		allow(http.MethodPost, regexp.QuoteMeta(u.login)),
		allow(http.MethodPost, regexp.QuoteMeta(u.logout)),
		allow(http.MethodGet, regexp.QuoteMeta(u.api+"/stat/device")),
		allow(http.MethodPost, regexp.QuoteMeta(u.api+"/cmd/devmgr")),
	}})
	if err != nil {
		return nil, err
	}
	u.c = c
	return u, nil
}

// offerUniFi: reboot for an access point, a power cycle per port that is
// supplying PoE.
func (r *Runner) offerUniFi(d *diff.Device, inv Inventory) []Action {
	if !d.Present || d.IsGuest() || len(d.MACs) == 0 {
		return nil
	}
	i := slices.IndexFunc(d.Sources, func(s string) bool { return r.unifi[s] != nil })
	if i < 0 {
		return nil
	}
	src := d.Sources[i]
	site, via := r.unifi[src], "UniFi "+src
	macs := slices.Clone(d.MACs)
	var out []Action
	if d.SourceKind() == model.KindAP && slices.Contains(site.allow, config.ActionKindAPReboot) {
		out = append(out, Action{Kind: config.ActionKindAPReboot, Verb: VerbReboot, Label: "Reboot access point", Target: nameOf(d),
			Via: via, Detail: "The controller reboots the access point. Wi-Fi on it is gone for a minute or two.",
			Dangerous: true, Affects: []string{d.ID},
			run: func(ctx context.Context) (Result, error) { return site.reboot(ctx, macs) }})
	}
	if !slices.Contains(site.allow, config.ActionKindPortCycle) {
		return out
	}
	var ports []model.Interface
	for _, p := range inv.Interfaces {
		if p.DeviceID == d.ID && p.Kind.IsPhysical() && p.PortIndex > 0 && p.PoEWatts > 0 {
			ports = append(ports, p)
		}
	}
	slices.SortFunc(ports, func(a, b model.Interface) int { return a.PortIndex - b.PortIndex })
	for _, p := range ports {
		idx := p.PortIndex
		var powered, names []string
		for _, l := range inv.Links {
			far := ""
			switch {
			case l.A.DeviceID == d.ID && l.A.Interface == p.Name:
				far = l.B.DeviceID
			case l.B.DeviceID == d.ID && l.B.Interface == p.Name:
				far = l.A.DeviceID
			}
			if j := slices.IndexFunc(inv.Devices, func(x diff.Device) bool { return x.ID == far }); j >= 0 {
				powered, names = append(powered, far), append(names, nameOf(&inv.Devices[j]))
			}
		}
		what := p.Display()
		detail := fmt.Sprintf("Power on %s is cut and given back: what it feeds (%.1f W now) restarts.", p.Name, p.PoEWatts)
		if len(names) > 0 {
			what += " → " + strings.Join(names, ", ")
		}
		out = append(out, Action{Kind: config.ActionKindPortCycle, Verb: VerbCycle, Arg: p.Name, Label: "Power-cycle " + what,
			Target: nameOf(d), Via: via, Detail: detail, Dangerous: true, Affects: powered,
			run: func(ctx context.Context) (Result, error) { return site.cycle(ctx, macs, idx) }})
	}
	return out
}

type unifiDevice struct {
	MAC       string `json:"mac"`
	Type      string `json:"type"`
	PortTable []struct {
		PortIdx   int    `json:"port_idx"`
		PortPoE   bool   `json:"port_poe"`
		PoEEnable bool   `json:"poe_enable"`
		PoEMode   string `json:"poe_mode"`
	} `json:"port_table"`
}

// session logs in, finds the device by one of its MACs, runs f and logs out.
func (u *unifiSite) session(ctx context.Context, macs []string,
	f func(c *client, d *unifiDevice, hdr map[string]string) error) error {
	c, err := u.c.session()
	if err != nil {
		return err
	}
	body, err := json.Marshal(map[string]string{"username": u.user, "password": u.pass})
	if err != nil {
		return err
	}
	_, h, err := c.do(ctx, request{method: http.MethodPost, path: u.login, body: string(body), contentType: "application/json"})
	if err != nil {
		if statusIs(err, 400) || statusIs(err, 401) || statusIs(err, 403) {
			return errors.New("the controller refused the action account's login (check it; MFA must be off for it)")
		}
		return err
	}
	hdr := map[string]string{}
	if t := h.Get("X-Csrf-Token"); t != "" {
		hdr["X-Csrf-Token"] = t
	}
	defer func() {
		lctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_, _, _ = c.do(lctx, request{method: http.MethodPost, path: u.logout, header: hdr})
	}()
	var devs struct {
		Data []unifiDevice `json:"data"`
	}
	if err := c.getJSON(ctx, u.api+"/stat/device", nil, &devs); err != nil {
		return err
	}
	for i := range devs.Data {
		if m := model.MustMAC(devs.Data[i].MAC); m != "" && slices.Contains(macs, m) {
			return f(c, &devs.Data[i], hdr)
		}
	}
	return errors.New("the controller doesn't list this device: nothing was done")
}

func (u *unifiSite) command(ctx context.Context, c *client, hdr map[string]string, cmd map[string]any) error {
	body, err := json.Marshal(cmd)
	if err != nil {
		return err
	}
	b, _, err := c.do(ctx, request{method: http.MethodPost, path: u.api + "/cmd/devmgr", body: string(body),
		contentType: "application/json", header: hdr})
	if err != nil {
		return err
	}
	var res struct {
		Meta struct {
			RC  string `json:"rc"`
			Msg string `json:"msg"`
		} `json:"meta"`
	}
	if err := json.Unmarshal(b, &res); err != nil || res.Meta.RC != "ok" {
		return fmt.Errorf("the controller refused: %s", errorText(b, "no reason given"))
	}
	return nil
}

func (u *unifiSite) reboot(ctx context.Context, macs []string) (Result, error) {
	err := u.session(ctx, macs, func(c *client, d *unifiDevice, hdr map[string]string) error {
		if d.Type != "uap" {
			return fmt.Errorf("the controller calls this device %q, not an access point: nothing was done", d.Type)
		}
		return u.command(ctx, c, hdr, map[string]any{"cmd": "restart", "mac": d.MAC})
	})
	if err != nil {
		return Result{}, err
	}
	return Result{Message: "the controller is rebooting it"}, nil
}

func (u *unifiSite) cycle(ctx context.Context, macs []string, port int) (Result, error) {
	err := u.session(ctx, macs, func(c *client, d *unifiDevice, hdr map[string]string) error {
		for _, p := range d.PortTable {
			if p.PortIdx != port {
				continue
			}
			if !p.PortPoE || !p.PoEEnable || p.PoEMode == "off" {
				return fmt.Errorf("port %s isn't supplying PoE: nothing was done", strconv.Itoa(port))
			}
			return u.command(ctx, c, hdr, map[string]any{"cmd": "power-cycle", "mac": d.MAC, "port_idx": port})
		}
		return fmt.Errorf("the controller lists no port %d on this device: nothing was done", port)
	})
	if err != nil {
		return Result{}, err
	}
	return Result{Message: "the controller is power-cycling the port"}, nil
}
