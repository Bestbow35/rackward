package diff

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
)

// Version kinds (M19, decision 0034).
const (
	VersionOS        = "os"        // a device's OS or firmware (Device.OSVersion)
	VersionContainer = "container" // a container's image (tag + digest)
	VersionApp       = "app"       // an app a source reads (a DNS server)
	// VersionPackage is an app its host installs and updates (a TrueNAS app),
	// numbered by the host's catalog: only the host says what is newer.
	VersionPackage = "package"
)

// VersionState is the version a thing runs and since when (M19). The
// history is the thing's version_changed events (never pruned).
type VersionState struct {
	Key      string    `json:"key"` // "os:<device>", "container:<device>", "app:<device>/<kind>", "package:<device>"
	DeviceID string    `json:"device_id"`
	Kind     string    `json:"kind"`
	Name     string    `json:"name"` // what runs: "Proxmox VE", "nginx", "pihole"
	Version  string    `json:"version"`
	Digest   string    `json:"digest,omitempty"` // containers: the image's registry digest
	Since    time.Time `json:"since"`            // when Rackward first saw this version
}

// VersionSubject is a version's event subject.
func VersionSubject(key string) string { return "version:" + key }

// updates carries what systems say about their own updates (M19), like
// backups: a source that reported replaces its own, one that ran without
// reporting (they're read with health) or failed keeps its last, one no
// longer configured loses them.
func (d *differ) updates(next *State) {
	reported := map[string]bool{}
	for _, u := range d.res.Updates {
		reported[u.Source] = true
		u.DeviceID = d.stable(u.DeviceID)
		next.Updates = append(next.Updates, u)
	}
	next.Updates = carry(next.Updates, d.prev.Updates, func(u *model.UpdateInfo) string { return u.Source }, d.unreportedKeeps(reported))
	slices.SortStableFunc(next.Updates, func(a, b model.UpdateInfo) int { return strings.Compare(a.Key(), b.Key()) })
}

// versions tracks what every device runs and raises version_changed when a
// fresh read reports another version than the last one. Never on first
// sight (a new device, or a version not known before): that's inventory.
// A device not read this cycle keeps its versions, and so does one that is
// gone, for when it comes back (Store.Versions leaves those out); one that
// was removed from the inventory loses them.
func (d *differ) versions(next *State, baseline bool) {
	prev := map[string]*VersionState{}
	for i := range d.prev.Versions {
		prev[d.prev.Versions[i].Key] = &d.prev.Versions[i]
	}
	seen := map[string]bool{}
	keep := func(v VersionState) {
		if p := prev[v.Key]; p != nil && p.Version == v.Version && p.Digest == v.Digest {
			v.Since = p.Since
		} else {
			if p != nil && p.Version != "" && !baseline {
				d.versionChanged(p, &v)
			}
			v.Since = d.o.Now
		}
		seen[v.Key] = true
		next.Versions = append(next.Versions, v)
	}
	known := map[string]bool{}
	for i := range next.Devices {
		n := &next.Devices[i]
		known[n.ID] = true
		if !n.Present || n.Observed {
			continue
		}
		if n.OSVersion != "" {
			name, kind := n.OS, VersionOS
			if name == "" {
				name = "firmware"
			}
			if n.GuestKind == model.GuestApp {
				kind = VersionPackage
			}
			keep(VersionState{Key: kind + ":" + n.ID, DeviceID: n.ID, Kind: kind, Name: name, Version: n.OSVersion})
		}
		if n.Image != "" {
			v := VersionState{Key: VersionContainer + ":" + n.ID, DeviceID: n.ID, Kind: VersionContainer,
				Name: imageName(n.Image), Version: n.Image, Digest: n.ImageDigest}
			if p := prev[v.Key]; p != nil && p.Version == v.Version {
				if v.Digest == "" { // not known now: an app in a cluster without a running pod
					v.Digest = p.Digest
				} else if p.Digest == "" { // known for the first time: nothing was updated
					p.Digest = v.Digest
				}
			}
			keep(v)
		}
	}
	for _, x := range next.DNS {
		if x.DeviceID == "" || x.Version == "" || d.o.Failed[x.Source] {
			continue
		}
		keep(VersionState{Key: VersionApp + ":" + x.DeviceID + "/" + x.Kind, DeviceID: x.DeviceID, Kind: VersionApp,
			Name: x.Kind, Version: x.Version})
	}
	for _, p := range d.prev.Versions {
		if !seen[p.Key] && known[p.DeviceID] {
			next.Versions = append(next.Versions, p)
		}
	}
	slices.SortStableFunc(next.Versions, func(a, b VersionState) int { return strings.Compare(a.Key, b.Key) })
}

func (d *differ) versionChanged(p, n *VersionState) {
	who := "?"
	if dev := d.next[n.DeviceID]; dev != nil {
		who = label(&dev.Device)
	}
	var what string
	switch {
	case n.Kind == VersionContainer && p.Version == n.Version:
		what = fmt.Sprintf("%s: image %s updated (%s → %s)", who, n.Version, shortDigest(p.Digest), shortDigest(n.Digest))
	case n.Kind == VersionContainer:
		what = fmt.Sprintf("%s: image %s → %s", who, p.Version, n.Version)
	default:
		what = fmt.Sprintf("%s: %s %s → %s", who, n.Name, p.Version, n.Version)
	}
	before := map[string]any{"version": p.Version, "since": p.Since}
	after := map[string]any{"version": n.Version, "kind": n.Kind, "name": n.Name}
	if n.Kind == VersionContainer {
		before["digest"], after["digest"] = p.Digest, n.Digest
	}
	d.emit(model.Event{Kind: model.EventVersionChanged, DeviceID: n.DeviceID, Subject: VersionSubject(n.Key),
		Summary: what, Before: before, After: after})
}

// imageName is an image reference without its registry, tag and digest:
// "ghcr.io/home-assistant/home-assistant:2025.1" → "home-assistant".
func imageName(ref string) string {
	ref, _, _ = strings.Cut(ref, "@")
	if i := strings.LastIndex(ref, "/"); i >= 0 {
		ref = ref[i+1:]
	}
	name, _, _ := strings.Cut(ref, ":")
	return name
}

func shortDigest(s string) string {
	s = strings.TrimPrefix(s, "sha256:")
	if len(s) > 12 {
		s = s[:12]
	}
	if s == "" {
		return "no digest"
	}
	return s
}
