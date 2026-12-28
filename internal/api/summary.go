package api

import (
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/Bestbow35/rackward/internal/assets"
	"github.com/Bestbow35/rackward/internal/backup"
	"github.com/Bestbow35/rackward/internal/checks"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// summaryVersion is "v" in GET /api/summary. Fields are only ever added; a
// change that removes or renames one makes this 2, so a widget that reads v 1
// keeps working.
const summaryVersion = 1

// certWindow is how soon a certificate counts as expiring (M27).
const certWindow = 14 * 24 * time.Hour

// Summary is GET /api/summary: the lab in a dozen numbers, for a dashboard
// widget (gethomepage, Home Assistant) or a quick look. Counts only: no names
// except the sources that failed, nothing a stored secret could be in.
type Summary struct {
	V           int       `json:"v"`
	GeneratedAt time.Time `json:"generated_at"`
	// Devices are the lab's own hardware: present, not a guest and not a
	// client (a phone leaving the Wi-Fi isn't a problem). Up + down + unknown
	// = total.
	Devices struct {
		Total   int `json:"total"`
		Up      int `json:"up"`
		Down    int `json:"down"`
		Unknown int `json:"unknown"`
	} `json:"devices"`
	// Guests are the VMs and containers: a stopped one is on purpose as often
	// as not, so they are counted apart from the devices.
	Guests struct {
		Total   int `json:"total"`
		Running int `json:"running"`
	} `json:"guests"`
	// Services are the checks that are switched on. Up + down + unknown =
	// total; paused ones are counted apart.
	Services struct {
		Total   int `json:"total"`
		Up      int `json:"up"`
		Down    int `json:"down"`
		Unknown int `json:"unknown"`
		Paused  int `json:"paused"`
	} `json:"services"`
	// Alerts are the incidents that aren't resolved (incidents have no
	// severity): Open counts them all, Recovering the ones whose root cause
	// has cleared and that wait for what it took down.
	Alerts struct {
		Open       int `json:"open"`
		Recovering int `json:"recovering"`
	} `json:"alerts"`
	Updates struct {
		Available  int `json:"available"`  // versions behind the newest known
		Vulnerable int `json:"vulnerable"` // of them, with a known CVE
	} `json:"updates"`
	// Exposures are what the internet can reach, graded as the Exposure page
	// does: Fix is its red, Check its amber. What the user accepted is in neither.
	Exposures struct {
		Fix   int `json:"fix"`
		Check int `json:"check"`
	} `json:"exposures"`
	// Backups: Failing = the newest copy failed or the last good one is too
	// old; Missing = guests and datasets in no job at all.
	Backups struct {
		Failing int `json:"failing"`
		Missing int `json:"missing"`
	} `json:"backups"`
	// Certificates: Expiring = running out within 14 days (expired ones
	// included), Expired = already past.
	Certificates struct {
		Expiring int `json:"expiring"`
		Expired  int `json:"expired"`
	} `json:"certificates"`
	// Assets: what the user wrote down under Assets whose end of life has passed or comes within 6 months (decision 0141).
	Assets struct {
		EOLSoon int `json:"eol_soon"`
		EOLPast int `json:"eol_past"`
	} `json:"assets"`
	// Power: the UPSes Rackward reads and how many run on their battery now
	// (added in M28 for Home Assistant's "UPS on battery").
	Power struct {
		UPS       int `json:"ups"`
		OnBattery int `json:"on_battery"`
	} `json:"power"`
	Scan struct {
		Last        *time.Time `json:"last"` // the newest source read, any source
		Sources     int        `json:"sources"`
		Failed      int        `json:"failed"`
		FailedNames []string   `json:"failed_names"`
	} `json:"scan"`
	// Missing names the parts that couldn't be counted here (no store behind
	// them), so a 0 is never mistaken for "all good".
	Missing []string `json:"missing"`
}

// GET /api/summary
func (s *server) summary(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	sum, err := s.buildSummary(ctx, time.Now())
	if err != nil {
		s.log.Error("api: summary", "err", err)
		writeError(w, http.StatusInternalServerError, "could not load the lab")
		return
	}
	writeJSON(w, http.StatusOK, sum)
}

func (s *server) buildSummary(ctx context.Context, now time.Time) (*Summary, error) {
	st, err := s.data.LoadState(ctx)
	if err != nil {
		return nil, err
	}
	sum := &Summary{V: summaryVersion, GeneratedAt: now.UTC(), Missing: []string{}}
	sum.Scan.FailedNames = []string{}

	for i := range st.Devices {
		d := &st.Devices[i]
		switch {
		case !d.Present:
		case d.IsGuest():
			sum.Guests.Total++
			if d.Status == model.StatusUp {
				sum.Guests.Running++
			}
		case d.Kind == model.KindClient:
		default:
			sum.Devices.Total++
			switch d.Status {
			case model.StatusUp:
				sum.Devices.Up++
			case model.StatusDown:
				sum.Devices.Down++
			default:
				sum.Devices.Unknown++
			}
		}
	}

	var svcs []store.Service
	if sd, ok := s.data.(RouteData); ok {
		if svcs, err = sd.Services(ctx); err != nil {
			return nil, err
		}
		for _, v := range svcs {
			if !v.Check.Enabled {
				continue
			}
			switch v.Check.Status {
			case checks.StatusPaused:
				sum.Services.Paused++
				continue
			case checks.StatusUp:
				sum.Services.Up++
			case checks.StatusDown:
				sum.Services.Down++
			default:
				sum.Services.Unknown++
			}
			sum.Services.Total++
		}
	} else {
		sum.Missing = append(sum.Missing, "services")
	}

	if ad, ok := s.data.(AlertData); ok {
		open, err := ad.Incidents(ctx, store.IncidentQuery{Open: true, Problems: true, Limit: 500})
		if err != nil {
			return nil, err
		}
		sum.Alerts.Open = len(open)
		for _, in := range open {
			if in.State == store.IncidentRecovering {
				sum.Alerts.Recovering++
			}
		}
	} else {
		sum.Missing = append(sum.Missing, "alerts")
	}

	if s.updatesSet.Store != nil {
		rep, err := s.buildUpdates(ctx, s.updatesSet)
		if err != nil {
			return nil, err
		}
		sum.Updates.Available, sum.Updates.Vulnerable = rep.Summary.Outdated, rep.Summary.Vulnerable
	} else {
		sum.Missing = append(sum.Missing, "updates")
	}

	exp, err := s.exposureFor(ctx, st)
	if err != nil {
		return nil, err
	}
	sum.Exposures.Fix, sum.Exposures.Check = exp.Counts.Danger, exp.Counts.Warning

	bk := buildBackups(st, s.rules, now)
	sum.Backups.Failing = bk.Counts[backup.StatusFailed] + bk.Counts[backup.StatusStale]
	sum.Backups.Missing = bk.Counts[backup.StatusMissing]
	for _, c := range bk.CheckIns { // one that backs up a listed guest is told by the check-in, not twice by the guest
		if c.State == backup.CheckInFailed && !failedGuest(bk.Items, c.DeviceID) || c.State == backup.CheckInLate {
			sum.Backups.Failing++
		}
	}

	for i := range st.Health {
		h := &st.Health[i]
		if h.Kind != model.HealthCert || h.NotAfter == nil {
			continue
		}
		if until := h.NotAfter.Sub(now); until < certWindow {
			sum.Certificates.Expiring++
			if until <= 0 {
				sum.Certificates.Expired++
			}
		}
	}

	if ad, ok := s.data.(AssetsData); ok {
		list, err := ad.Assets(ctx)
		if err != nil {
			return nil, err
		}
		n := assets.Build(assets.Input{Assets: list, Today: now.Local(), WarrantyDays: assets.DefaultWarrantyDays}).Counts
		sum.Assets.EOLSoon, sum.Assets.EOLPast = n.EOLSoon, n.EOLPast
	} else {
		sum.Missing = append(sum.Missing, "assets")
	}

	for i := range st.Power {
		if p := &st.Power[i]; p.Kind == model.PowerUPS {
			sum.Power.UPS++
			if p.State == model.UPSOnBattery {
				sum.Power.OnBattery++
			}
		}
	}

	runs, err := s.data.LastRuns(ctx)
	if err != nil {
		return nil, err
	}
	list, err := s.enabledCollectors(ctx)
	if err != nil {
		return nil, err
	}
	last := map[string]store.Run{}
	for _, r := range runs {
		last[r.Collector] = r
	}
	sum.Scan.Sources = len(list)
	for _, c := range list {
		r, ran := last[c.Name]
		if !ran {
			continue
		}
		if sum.Scan.Last == nil || r.Finished.After(*sum.Scan.Last) {
			t := r.Finished.UTC()
			sum.Scan.Last = &t
		}
		if !r.OK {
			sum.Scan.Failed++
			sum.Scan.FailedNames = append(sum.Scan.FailedNames, c.Name)
		}
	}
	slices.Sort(sum.Scan.FailedNames)
	return sum, nil
}

// failedGuest: this guest is counted as failed already.
func failedGuest(items []BackupItemDTO, id string) bool {
	return id != "" && slices.ContainsFunc(items, func(x BackupItemDTO) bool {
		return x.DeviceID == id && !x.Ignored && x.Status == backup.StatusFailed
	})
}
