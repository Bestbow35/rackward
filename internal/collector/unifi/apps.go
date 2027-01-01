package unifi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/model"
)

// The applications of a UniFi OS console and their updates (decision 0210).
// A self-hosted Network application has no console to ask.
const (
	FileSystem = "system.json" // GET /api/system, reduced to System
	FileInfo   = "info.json"   // GET /proxy/network/integration/v1/info (API key only)
)

// System is what is kept of GET /api/system. The full answer also holds the
// owner's account, the public address and the location. An API key, or an
// account with few rights, gets an answer without apps.
type System struct {
	MAC      string `json:"mac,omitempty"`
	Hardware struct {
		Shortname string `json:"shortname,omitempty"` // the model code: "UDMPRO"
	} `json:"hardware"`
	Apps struct {
		// Only the applications the account has a role in are listed: one that is
		// missing may well be installed.
		Controllers []Controller `json:"controllers,omitempty"`
	} `json:"apps"`
}

// Controller is one application of the console.
type Controller struct {
	Name        string `json:"name"`              // network, protect
	Version     string `json:"version,omitempty"` // "" when it was never set up
	IsInstalled *bool  `json:"isInstalled,omitempty"`
	// UpdateAvailable: a version = offered, null = up to date, left out = not said.
	UpdateAvailable json.RawMessage `json:"updateAvailable,omitempty"`
}

// Info is the Network application's own version, which an API key may read.
type Info struct {
	ApplicationVersion string `json:"applicationVersion"`
}

// appNames are the applications people know and update. The console also runs
// parts of its own, which aren't listed.
var appNames = map[string]string{
	"network":    "UniFi Network",
	"protect":    "UniFi Protect",
	"access":     "UniFi Access",
	"talk":       "UniFi Talk",
	"connect":    "UniFi Connect",
	"innerspace": "UniFi InnerSpace",
	"drive":      "UniFi Drive",
}

// fetchApps reads the console's applications. Nothing else depends on them: a
// failure only means no answer, or the last one when the console was busy.
func (c *Collector) fetchApps(ctx context.Context, raw collector.Raw) {
	if c.cfg.Flavor == "controller" {
		return
	}
	b, err := httpx.Get(ctx, c.hc, c.base+"/api/system")
	if err == nil {
		b, err = reduce[System](b)
	}
	c.appsMu.Lock()
	switch {
	case err == nil:
		c.lastSystem = b
	case !passing(err):
		c.lastSystem = nil
	}
	b = c.lastSystem
	c.appsMu.Unlock()
	if err != nil {
		c.log.Debug("unifi applications not read", "collector", c.cfg.Name, "err", err)
	}
	if b != nil {
		raw[FileSystem] = b
	}
	if c.cfg.APIKey == "" {
		return // a session login is refused here
	}
	b, err = httpx.Get(ctx, c.hc, c.base+c.prefix+"/integration/v1/info")
	if err == nil {
		b, err = reduce[Info](b)
	}
	if err != nil {
		c.log.Debug("unifi network version not read", "collector", c.cfg.Name, "err", err)
		return
	}
	raw[FileInfo] = b
}

// passing reports whether a failure says nothing about what the account may
// see: a timeout or a busy console, not a refusal or an unreadable answer.
func passing(err error) bool {
	var se *httpx.StatusError
	if errors.As(err, &se) {
		return se.Code == 429 || se.Code >= 500
	}
	var syn *json.SyntaxError
	var typ *json.UnmarshalTypeError
	return !errors.As(err, &syn) && !errors.As(err, &typ)
}

// reduce keeps only the fields of T.
func reduce[T any](b []byte) ([]byte, error) {
	var v T
	if err := json.Unmarshal(b, &v); err != nil {
		return nil, err
	}
	return json.Marshal(v)
}

// parseApps reports each application's version and the one offered. consoleKey
// finds the device they run on.
func parseApps(snap *collector.Snapshot, raw collector.Raw, consoleKey func(*System) string) error {
	var sys System
	b, ok := raw[FileSystem]
	if !ok {
		return nil
	}
	if err := json.Unmarshal(b, &sys); err != nil {
		return fmt.Errorf("unifi %s: %w", FileSystem, err)
	}
	key := consoleKey(&sys)
	if key == "" {
		return nil // which device it is isn't known, and isn't guessed
	}
	network := false
	for _, a := range sys.Apps.Controllers {
		name := appNames[a.Name]
		if name == "" || (a.IsInstalled != nil && !*a.IsInstalled) {
			continue
		}
		u := model.UpdateInfo{DeviceKey: key, Source: snap.Collector, Product: name, App: true, Current: plainVersion(a.Version)}
		var offer string
		switch {
		case json.Unmarshal(a.UpdateAvailable, &offer) != nil: // left out, or something else than a version
			u.NotSaid = true
		case !bytes.Equal(a.UpdateAvailable, []byte("null")):
			u.Latest = plainVersion(offer)
		}
		if u.Current == "" && u.Latest == "" {
			continue
		}
		network = network || a.Name == "network"
		snap.Updates = append(snap.Updates, u)
	}
	if b, ok := raw[FileInfo]; ok && !network {
		var info Info
		if err := json.Unmarshal(b, &info); err != nil {
			return fmt.Errorf("unifi %s: %w", FileInfo, err)
		}
		if v := plainVersion(info.ApplicationVersion); v != "" {
			snap.Updates = append(snap.Updates, model.UpdateInfo{DeviceKey: key, Source: snap.Collector,
				Product: appNames["network"], App: true, Current: v, NotSaid: true})
		}
	}
	return nil
}

// plainVersion drops a leading "v" and the build: "v7.4.120+3fbc1da" → "7.4.120".
func plainVersion(v string) string {
	v, _, _ = strings.Cut(strings.TrimSpace(v), "+")
	return strings.TrimPrefix(v, "v")
}
