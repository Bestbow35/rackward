package diff

import (
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// A node that runs an OS, a container on it, and the node's own update report.
type versionWorld struct {
	os, image, digest string
	latest            string
	noUpdates         bool // health not due: no UpdateInfo this run
}

func (v *versionWorld) snaps() map[string]*collector.Snapshot {
	s := collector.NewSnapshot("pve", "proxmox")
	s.Devices = []model.Device{{Key: "node", Kind: model.KindServer, Name: "pve-01", Serial: "P1", OS: "Proxmox VE",
		OSVersion: v.os, Status: model.StatusUp, Source: "proxmox"}}
	s.Guests = []model.Device{{Key: "ctr:web", Name: "web", ParentKey: "node", GuestKind: model.GuestContainer, GuestID: "web",
		Image: v.image, ImageDigest: v.digest, Status: model.StatusUp, Source: "proxmox", MACs: []string{"02:00:00:00:02:01"}}}
	if !v.noUpdates {
		s.Updates = []model.UpdateInfo{{DeviceKey: "node", Source: "pve", Product: "Proxmox VE", Current: v.os, Latest: v.latest}}
	}
	return map[string]*collector.Snapshot{"pve": s}
}

func TestVersionChanged(t *testing.T) {
	w := newWorld(t)
	v := &versionWorld{os: "9.2.21", image: "nginx:1.27", digest: "sha256:aaaaaaaaaaaaaaaa", latest: "9.3.1"}
	want(t, w.cycle(v.snaps()), model.EventBaseline) // first sight: inventory, no version events
	if len(w.state.Versions) != 2 || len(w.state.Updates) != 1 || w.state.Updates[0].Latest != "9.3.1" ||
		w.state.Updates[0].DeviceID == "" {
		t.Fatalf("versions %+v updates %+v", w.state.Versions, w.state.Updates)
	}
	since := w.state.Versions[0].Since
	want(t, w.cycle(v.snaps()))
	if w.state.Versions[0].Since != since {
		t.Error("an unchanged version keeps its since")
	}

	// Health not due: the update report is kept.
	v.noUpdates = true
	want(t, w.cycle(v.snaps()))
	if len(w.state.Updates) != 1 {
		t.Errorf("updates not kept: %+v", w.state.Updates)
	}

	// The node is upgraded: one version_changed, with the old version and since.
	v.os, v.latest, v.noUpdates = "9.3.1", "", false
	evs := w.cycle(v.snaps())
	want(t, evs, model.EventVersionChanged)
	e := evs[0]
	if e.Summary != "pve-01: Proxmox VE 9.2.21 → 9.3.1" || e.Before["version"] != "9.2.21" || e.After["version"] != "9.3.1" ||
		e.DeviceID == "" || !strings.HasPrefix(e.Subject, "version:os:") {
		t.Errorf("event %+v", e)
	}
	if w.state.Updates[0].Latest != "" {
		t.Errorf("update report not replaced: %+v", w.state.Updates)
	}

	// Same tag, new digest (a re-pulled image): counts.
	v.digest = "sha256:bbbbbbbbbbbbbbbb"
	evs = w.cycle(v.snaps())
	want(t, evs, model.EventVersionChanged)
	if !strings.Contains(evs[0].Summary, "web: image nginx:1.27 updated (aaaaaaaaaaaa → bbbbbbbbbbbb)") {
		t.Errorf("digest event %q", evs[0].Summary)
	}
	v.image = "nginx:1.29"
	evs = w.cycle(v.snaps())
	want(t, evs, model.EventVersionChanged)
	if !strings.Contains(evs[0].Summary, "web: image nginx:1.27 → nginx:1.29") {
		t.Errorf("tag event %q", evs[0].Summary)
	}

	// The source fails: versions are kept, no events.
	want(t, w.cycle(map[string]*collector.Snapshot{}, "pve"))
	if len(w.state.Versions) != 2 {
		t.Errorf("versions not kept on a failed read: %+v", w.state.Versions)
	}
}

// A host's packaged app (a TrueNAS app) is tracked by the version its host
// numbers it with.
func TestPackageVersionChanged(t *testing.T) {
	w := newWorld(t)
	snaps := func(v string) map[string]*collector.Snapshot {
		s := collector.NewSnapshot("nas", "truenas")
		s.Devices = []model.Device{{Key: "system", Kind: model.KindNAS, Name: "nas-01", Serial: "N1", Status: model.StatusUp, Source: "truenas"}}
		s.Guests = []model.Device{{Key: "app:jellyfin", Name: "jellyfin", ParentKey: "system", GuestKind: model.GuestApp,
			GuestID: "jellyfin", OS: "Jellyfin", OSVersion: v, Status: model.StatusUp, Source: "truenas"}}
		return map[string]*collector.Snapshot{"nas": s}
	}
	want(t, w.cycle(snaps("1.1.4")), model.EventBaseline)
	if len(w.state.Versions) != 1 || w.state.Versions[0].Kind != VersionPackage || w.state.Versions[0].Name != "Jellyfin" {
		t.Fatalf("versions %+v", w.state.Versions)
	}
	evs := w.cycle(snaps("1.1.6"))
	want(t, evs, model.EventVersionChanged)
	if evs[0].Summary != "jellyfin: Jellyfin 1.1.4 → 1.1.6" || !strings.HasPrefix(evs[0].Subject, "version:package:") {
		t.Errorf("event %+v", evs[0])
	}
}

func TestImageName(t *testing.T) {
	for in, want := range map[string]string{
		"nginx:1.27": "nginx", "ghcr.io/home-assistant/home-assistant:2025.1": "home-assistant",
		"lscr.io/linuxserver/radarr@sha256:abc": "radarr", "localhost:5000/app": "app",
	} {
		if got := imageName(in); got != want {
			t.Errorf("imageName(%q) = %q, want %q", in, got, want)
		}
	}
}

// Without a running pod a cluster doesn't know an app's digest: that is no update, and neither is knowing it again.
func TestDigestUnknownForAWhile(t *testing.T) {
	w := newWorld(t)
	v := &versionWorld{os: "9.2", image: "redis:8", digest: "sha256:aaaaaaaaaaaaaaaa"}
	w.cycle(v.snaps())
	for _, d := range []string{"", "sha256:aaaaaaaaaaaaaaaa"} {
		v.digest = d
		want(t, w.cycle(v.snaps()))
	}
	v.digest = "sha256:bbbbbbbbbbbbbbbb"
	want(t, w.cycle(v.snaps()), model.EventVersionChanged)
}
