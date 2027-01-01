package updates

import (
	"slices"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
)

// Statuses.
const (
	Outdated = "outdated" // a newer version is known
	Current  = "current"  // the newest known version runs
	Unknown  = "unknown"  // nothing says what the newest is
)

// Where the newest version came from.
const (
	FromDevice   = "device"   // the system's own update check
	FromRelease  = "release"  // a release feed (GitHub, Codeberg, MikroTik, OpenWrt, Plex): online checks
	FromRegistry = "registry" // the image's registry: online checks
)

// Running is a version something runs (diff's version state, or a media app).
type Running struct {
	Key      string
	DeviceID string
	Kind     string // os | container | app | media | web (KindWeb)
	Name     string // "Proxmox VE", "nginx", "pihole", "radarr", "firmware"
	Version  string
	Digest   string
	Since    time.Time
}

// Release is a product's newest release, from its feed.
type Release struct {
	Version   string    `json:"version"`
	URL       string    `json:"url,omitempty"`
	Published time.Time `json:"published,omitzero"`
	// Between: for Rackward itself, the releases after the one that ran at the
	// lookup and before this one, newest first (decision 0177).
	Between []Release `json:"between,omitempty"`
}

// ImageInfo is a registry's answer for one image and tag: the newest tag of
// the same shape (NewerTag) and the digest the tag points at now.
type ImageInfo struct {
	Newer  string `json:"newer,omitempty"`
	Digest string `json:"digest,omitempty"`
}

// Known is what online lookups found, by cache key (FeedKey, ImageKey,
// CVEKey). Empty when online checks are off.
type Known struct {
	Releases map[string]Release
	Images   map[string]ImageInfo
	CVEs     map[string][]CVE
	// Checked is when each key was fetched.
	Checked map[string]time.Time
}

// Item is one thing that runs a version, and what's known about newer ones.
type Item struct {
	Key      string    `json:"key"`
	DeviceID string    `json:"device_id,omitempty"`
	Kind     string    `json:"kind"`              // os | firmware | container | app | media
	Name     string    `json:"name"`              // what runs
	Product  string    `json:"product,omitempty"` // catalog ID
	Version  string    `json:"version"`           // "" = an update is offered, what runs isn't said
	Since    time.Time `json:"since,omitzero"`
	Status   string    `json:"status"`
	Latest   string    `json:"latest,omitempty"`
	From     string    `json:"from,omitempty"` // device | release | registry
	Packages int       `json:"packages,omitempty"`
	Notes    string    `json:"notes,omitempty"`
	URL      string    `json:"url,omitempty"`
	Checked  time.Time `json:"checked,omitzero"`
	CVEs     []Vuln    `json:"cves,omitempty"`
	// Ignored: the user doesn't want to hear about it (IgnoredAlways,
	// IgnoredVersion; MarkIgnored). "" = it counts.
	Ignored string `json:"ignored,omitempty"`

	digest string // of the image offered, when its tag stays the same
}

// Assess pairs what runs with the newer versions known (the systems' own
// reports first, then online lookups) and the CVEs that affect it. Reports
// that belong to nothing running (RouterBOOT next to RouterOS) are items of
// their own. Outdated first, then the worst CVEs, then by name.
func Assess(running []Running, reports []model.UpdateInfo, k Known) []Item {
	used := make([]bool, len(reports))
	var out []Item
	for _, r := range running {
		it := Item{Key: r.Key, DeviceID: r.DeviceID, Kind: r.Kind, Name: r.Name, Version: r.Version, Since: r.Since, Status: Unknown}
		var p *Product
		switch r.Kind {
		case "os", "app", "media", KindWeb:
			p = ProductFor(r.Kind, r.Name)
		}
		if p != nil {
			it.Product, it.Name = p.ID, p.Name
		}
		if r.Kind == "os" || r.Kind == "package" {
			if i := pickReport(reports, used, r); i >= 0 {
				used[i] = true
				applyReport(&it, reports[i])
				if r.Name == "firmware" {
					it.Kind, it.Name = "firmware", reports[i].Product
				}
			}
		}
		if r.Kind == "package" || r.Kind == KindWeb {
			it.Kind = "app" // listed as any app; only its host knows a package's versions
		}
		switch {
		case it.From != "":
		case r.Kind == "container":
			applyImage(&it, r, k)
		case p != nil && p.FeedFor(r.Version) != "":
			feed := FeedKey(p.FeedFor(r.Version))
			if rel, ok := k.Releases[feed]; ok && rel.Version != "" {
				it.From, it.URL, it.Checked = FromRelease, rel.URL, k.Checked[feed]
				if Compare(r.Version, rel.Version) < 0 {
					it.Status, it.Latest = Outdated, rel.Version
				} else {
					it.Status = Current
				}
			}
		}
		if p != nil && p.CPE != "" {
			it.CVEs = Affecting(k.CVEs[CVEKey(p.CPE)], r.Version)
		}
		out = append(out, it)
	}
	for i, u := range reports {
		if used[i] || u.DeviceID == "" || (u.Current == "" && (!u.App || u.Latest == "")) {
			continue
		}
		it := Item{Key: "update:" + u.Key(), DeviceID: u.DeviceID, Kind: "firmware", Name: u.Product, Version: u.Current, Status: Unknown}
		if u.App {
			it.Kind = "app"
		}
		applyReport(&it, u)
		out = append(out, it)
	}
	slices.SortStableFunc(out, func(a, b Item) int {
		if ra, rb := rank(a), rank(b); ra != rb {
			return ra - rb
		}
		if sa, sb := worst(a), worst(b); sa != sb {
			if sa > sb {
				return -1
			}
			return 1
		}
		if c := strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); c != 0 {
			return c
		}
		return strings.Compare(a.Key, b.Key)
	})
	return out
}

// pickReport finds the device's own report for its OS: one naming the same
// product, else one about the version it runs.
func pickReport(reports []model.UpdateInfo, used []bool, r Running) int {
	match := -1
	for i, u := range reports {
		if used[i] || u.DeviceID != r.DeviceID {
			continue
		}
		if strings.EqualFold(u.Product, r.Name) {
			return i
		}
		if match < 0 && !u.App && u.Current == r.Version {
			match = i
		}
	}
	return match
}

func applyReport(it *Item, u model.UpdateInfo) {
	if u.NotSaid && u.Latest == "" {
		return // it stays unknown
	}
	it.From, it.Packages, it.Notes, it.Status = FromDevice, u.Packages, u.Notes, Current
	if u.Checked != nil {
		it.Checked = *u.Checked
	}
	// A report read before the device was upgraded can name what now runs.
	if u.Latest != "" && (it.Version == "" || Compare(it.Version, u.Latest) < 0) {
		it.Status, it.Latest = Outdated, u.Latest
	}
}

func applyImage(it *Item, r Running, k Known) {
	im, ok := ParseImage(r.Version)
	if !ok {
		return
	}
	it.Name = im.Name()
	if i := strings.LastIndex(it.Name, ":"); i > 0 {
		it.Name = it.Name[:i]
	}
	info, ok := k.Images[ImageKey(im)]
	if !ok {
		return
	}
	it.From, it.Status, it.Checked = FromRegistry, Current, k.Checked[ImageKey(im)]
	switch {
	case info.Newer != "":
		it.Status, it.Latest = Outdated, info.Newer
	case info.Digest != "" && r.Digest != "" && info.Digest != r.Digest:
		it.Status, it.Latest = Outdated, im.Tag+" (newer image)"
		it.digest = info.Digest
	}
}

func rank(it Item) int {
	switch it.Status {
	case Outdated:
		return 0
	case Current:
		if len(it.CVEs) > 0 {
			return 1
		}
		return 2
	}
	return 3
}

func worst(it Item) float64 {
	if len(it.CVEs) == 0 {
		return 0
	}
	return it.CVEs[0].Score
}

// Summary counts items by what they need.
type Summary struct {
	Outdated int `json:"outdated"`
	Current  int `json:"current"`
	Unknown  int `json:"unknown"`
	// Vulnerable counts items with a known CVE (any status).
	Vulnerable int `json:"vulnerable"`
	// Ignored items count nowhere else.
	Ignored int `json:"ignored"`
}

// Summarize counts items.
func Summarize(items []Item) Summary {
	var s Summary
	for _, it := range items {
		if it.Ignored != "" {
			s.Ignored++
			continue
		}
		switch it.Status {
		case Outdated:
			s.Outdated++
		case Current:
			s.Current++
		default:
			s.Unknown++
		}
		if len(it.CVEs) > 0 {
			s.Vulnerable++
		}
	}
	return s
}
