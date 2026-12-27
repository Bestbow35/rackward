package media

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// A custom app (decision 0134) is one Rackward has no reader for: a Discord bot people ask for titles in, a script. It
// has no key and says nothing about itself, so what is shown comes from the user (its name, where it sends requests)
// and from what Rackward sees anyway: whether its address answers, or whether the container, VM or machine it runs on is up.

// answerFile marks a custom app as read: its address answered, or it has none.
const answerFile = "answer.txt"

// custom asks a custom app's address whether anything answers there. Any answer below 500 will do, also a login page.
func (f *Fetcher) custom(ctx context.Context, s *Source, w *raw) {
	if s.URL != "" {
		u := s.URL
		if p, err := url.Parse(u); err == nil && p.Path == "" {
			u += "/"
		}
		_, err := httpx.Get(ctx, s.client, u)
		var se *httpx.StatusError
		if err != nil && (!errors.As(err, &se) || se.Code >= http.StatusInternalServerError) {
			w.put(s.Name+"/error.txt", []byte(err.Error()))
			return
		}
	}
	w.put(s.Name+"/"+answerFile, []byte("ok"))
}

// runsOn finds the device a custom app was put on: by its ID (the app's form), or by its name (config.yaml) when only one has it.
func (inv Inventory) runsOn(ref string) *diff.Device {
	if ref == "" || inv.State == nil {
		return nil
	}
	var named *diff.Device
	n := 0
	for i := range inv.State.Devices {
		d := &inv.State.Devices[i]
		if d.ID == ref {
			return d
		}
		if d.Present && (strings.EqualFold(d.Name, ref) || strings.EqualFold(d.SourceName(), ref)) {
			named = d
			n++
		}
	}
	if n != 1 {
		return nil
	}
	return named
}

// stopped says why nothing can run on a device now: it is down itself, or what it runs on is. "" when neither is known.
func (inv Inventory) stopped(d *diff.Device) string {
	if d.Status == model.StatusDown {
		what, how := "the machine it runs on", "is offline"
		switch d.GuestKind {
		case model.GuestVM:
			what, how = "its VM", "is stopped"
		case model.GuestLXC, model.GuestContainer:
			what, how = "its container", "is stopped"
		case model.GuestApp:
			what, how = "the app it runs in", "is stopped"
		}
		return fmt.Sprintf("%s, %s, %s", what, deviceName(d), how)
	}
	for id, depth := d.ParentID, 0; id != "" && depth < 4; depth++ {
		next := ""
		for i := range inv.State.Devices {
			if p := &inv.State.Devices[i]; p.ID == id {
				if p.Status == model.StatusDown {
					return deviceName(p) + ", which " + deviceName(d) + " is on, is down"
				}
				next = p.ParentID
				break
			}
		}
		id = next
	}
	return ""
}

func deviceName(d *diff.Device) string {
	for _, s := range []string{d.Name, d.Hostname, d.MgmtIP} {
		if s != "" {
			return s
		}
	}
	return d.ID
}

// customState is what is known of a custom app: where it runs, and its state when it has no address to ask.
type customState struct {
	app       AppState // with Up, Error and Issues filled in
	deviceID  string
	unchecked bool // nothing says whether it is up
	sure      bool // down, and not because it didn't answer: no second round is waited for
}

func (b *builder) custom(a *AppState, inv Inventory) customState {
	c := customState{app: *a}
	c.app.Issues = append([]Issue(nil), a.Issues...)
	d := inv.runsOn(a.RunsOn)
	if d != nil && d.Present {
		c.deviceID = d.ID
	}
	lost := a.RunsOn != "" && c.deviceID == "" && inv.State != nil && len(inv.State.Devices) > 0
	if lost {
		c.app.Issues = append(c.app.Issues, Issue{Level: "warning", Source: "rackward",
			Message: "Rackward doesn't see what it runs on any more. Choose it again under Set up apps."})
	}
	if a.SendsTo != "" && b.s.app(a.SendsTo) == nil {
		c.app.Issues = append(c.app.Issues, Issue{Level: "warning", Source: "rackward",
			Message: "It sends requests to " + a.SendsTo + ", which isn't on this page any more. Choose another app under Set up apps."})
	}
	off := ""
	if c.deviceID != "" {
		off = inv.stopped(d)
	}
	if a.URL != "" { // asked itself; what it runs on may say why there was no answer
		if !a.Up && off != "" {
			c.app.Error, c.sure = off, true
		}
		return c
	}
	switch {
	case off != "":
		c.app.Up, c.app.Error, c.sure = false, off, true
	case c.deviceID != "" && d.Status == model.StatusUp:
		c.app.Up = true
		c.app.Issues = append(c.app.Issues, Issue{Level: "info", Source: "rackward",
			Message: "It counts as up because " + deviceName(d) + ", which it runs on, is up. The app itself isn't checked."})
	default:
		c.app.Up, c.unchecked = true, true
		if a.RunsOn == "" {
			c.app.Issues = append(c.app.Issues, Issue{Level: "info", Source: "rackward",
				Message: "Nothing says whether it is up. Choose what it runs on under Set up apps, or give its address."})
		} else if !lost {
			c.app.Issues = append(c.app.Issues, Issue{Level: "info", Source: "rackward",
				Message: "Rackward doesn't know whether what it runs on is up."})
		}
	}
	return c
}

// customEdges are the lines from custom apps to where they send requests: the app chosen, else the only one that takes any.
func customEdges(s *Snapshot, apps map[string]store.MediaApp, add func(from, to, role, detail string)) {
	var takes []string
	for _, a := range s.Apps {
		if apps[a.Name].TakesRequests {
			takes = append(takes, a.Name)
		}
	}
	for _, a := range s.Apps {
		if a.Kind != config.MediaCustom {
			continue
		}
		to := a.SendsTo
		if to == "" && len(takes) == 1 {
			to = takes[0]
		}
		if t := s.app(to); t != nil && t.Kind != config.MediaCustom {
			add(a.Name, t.Name, "requests", "sends its requests there, as you set up")
		}
	}
}
