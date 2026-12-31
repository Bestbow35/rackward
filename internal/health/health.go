// Package health grades health items (M7) against the configured thresholds.
// Pure: no I/O, the caller passes the clock.
//
// Collectors report what the source says (a pool's state, SMART's verdict, a
// backup run's result) as Status + Reasons, plus the numbers they read
// (UsedPct, LifeLeftPct, LastScrub, LastSuccess). Grade only ever raises a
// status: a source's "degraded" is never softened by a number.
package health

import (
	"fmt"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

// Rules are the thresholds (config `health:`).
type Rules = config.Health

// Grade raises each item's status by the thresholds and records why. A
// source verdict of unknown with no threshold hit stays unknown.
func Grade(items []model.Health, r Rules, now time.Time) {
	for i := range items {
		grade(&items[i], r, now)
	}
}

func grade(h *model.Health, r Rules, now time.Time) {
	raise := func(s model.HealthStatus, why string) {
		h.Status = h.Status.Worse(s)
		for _, x := range h.Reasons {
			if x == why {
				return
			}
		}
		h.Reasons = append(h.Reasons, why)
	}
	if h.Status == "" {
		h.Status = model.HealthUnknown
	}
	if u := h.UsedPct; u != nil {
		switch {
		case *u >= r.StorageDegraded:
			raise(model.HealthDegraded, fmt.Sprintf("%s%% full", pct(*u)))
		case *u >= r.StorageWarn:
			raise(model.HealthWarning, fmt.Sprintf("%s%% full", pct(*u)))
		}
	}
	if l := h.LifeLeftPct; l != nil && *l <= r.LifeLeftWarn {
		raise(model.HealthWarning, fmt.Sprintf("%s%% endurance left", pct(*l)))
	}
	if t := h.LastScrub; t != nil && !t.IsZero() && now.Sub(*t) > r.ScrubMaxAge {
		raise(model.HealthWarning, "last scrub "+Age(now.Sub(*t))+" ago")
	}
	if h.Kind == model.HealthBackup && h.LastSuccess != nil {
		if t := *h.LastSuccess; t.IsZero() {
			raise(model.HealthWarning, "no successful backup on record")
		} else if now.Sub(t) > r.BackupMaxAge {
			raise(model.HealthWarning, "last good backup "+Age(now.Sub(t))+" ago")
		}
	}
	if h.Kind == model.HealthVPNKey && h.NotAfter != nil && !h.NotAfter.IsZero() {
		if s, why := vpnKey(h.NotAfter.Sub(now), r); why != "" {
			raise(s, why)
		}
	}
	if h.Kind == model.HealthCert && h.NotAfter != nil && !h.NotAfter.IsZero() {
		warn, degr := CertLimits(h, r)
		switch left := h.NotAfter.Sub(now); {
		case left <= 0:
			raise(model.HealthDegraded, "certificate expired "+Age(-left)+" ago")
		case left <= degr:
			raise(model.HealthDegraded, "certificate expires in "+Age(left))
		case left <= warn:
			raise(model.HealthWarning, "certificate expires in "+Age(left))
		}
	}
}

// vpnKey grades when a machine's key in a private network ends.
func vpnKey(left time.Duration, r Rules) (model.HealthStatus, string) {
	switch {
	case left <= 0:
		return model.HealthDegraded, "key expired " + Age(-left) + " ago"
	case left <= r.CertDegraded:
		return model.HealthDegraded, "key expires in " + Age(left)
	case left <= r.CertWarn:
		return model.HealthWarning, "key expires in " + Age(left)
	}
	return model.HealthOK, ""
}

// CertLimits are a certificate's warning and degraded thresholds: the
// configured ones, or a fifth and a twelfth of its lifetime when that is
// less. A 12-hour certificate (Caddy's local CA) renews with 4 hours left, so
// it only warns when renewal has failed, like a 90-day one does.
func CertLimits(h *model.Health, r Rules) (warn, degraded time.Duration) {
	warn, degraded = r.CertWarn, r.CertDegraded
	if h.NotBefore != nil && h.NotAfter != nil {
		if life := h.NotAfter.Sub(*h.NotBefore); life > 0 {
			warn, degraded = min(warn, life/5), min(degraded, life/12)
		}
	}
	return warn, degraded
}

func pct(f float64) string {
	s := fmt.Sprintf("%.1f", f)
	return strings.TrimSuffix(s, ".0")
}

// Age is a short human duration: "40 days", "3 h", "12 min".
func Age(d time.Duration) string {
	switch {
	case d >= 48*time.Hour:
		return fmt.Sprintf("%d days", int(d.Hours()/24))
	case d >= 2*time.Hour:
		return fmt.Sprintf("%d h", int(d.Hours()))
	default:
		return fmt.Sprintf("%d min", int(d.Minutes()))
	}
}

// Summary is one line for an item: its reasons, or its status.
func Summary(h *model.Health) string {
	if len(h.Reasons) > 0 {
		rs := make([]string, len(h.Reasons))
		for i, r := range h.Reasons {
			rs[i] = strings.TrimRight(strings.TrimSpace(r), ".") // sources' sentences end in "."
		}
		return strings.Join(rs, "; ")
	}
	return string(h.Status)
}

// Label names an item for people: "pool tank", "disk sda", "storage local",
// "certificate plex.example.com".
func Label(h *model.Health) string {
	switch h.Kind {
	case model.HealthCert:
		return "certificate " + h.Name
	case model.HealthUPS, model.HealthBattery: // M21: "UPS", "UPS battery", "UPS rack battery" (NUT names)
		n := "UPS"
		if h.Name != "" && h.Name != "ups" {
			n += " " + h.Name
		}
		if h.Kind == model.HealthBattery {
			n += " battery"
		}
		return n
	case model.HealthSensor, model.HealthPSU:
		return h.Name
	case model.HealthPrinter: // one for each device, which has the name
		return "printer"
	case model.HealthRestart:
		return "updates"
	case model.HealthFilesystem:
		return "disk space on " + h.Name
	case model.HealthVPN:
		return "VPN tunnel " + h.Name
	case model.HealthVPNKey:
		if h.Name == model.VPNKeyOwn {
			return h.Name
		}
		return "VPN key of " + h.Name
	}
	return string(h.Kind) + " " + h.Name
}

// FromZFS maps a ZFS pool or vdev state to a status: ONLINE is ok; DEGRADED,
// FAULTED, OFFLINE, UNAVAIL, REMOVED, SUSPENDED are degraded.
func FromZFS(state string) model.HealthStatus {
	switch strings.ToUpper(strings.TrimSpace(state)) {
	case "ONLINE":
		return model.HealthOK
	case "":
		return model.HealthUnknown
	}
	return model.HealthDegraded
}
