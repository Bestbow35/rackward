package api

import (
	"cmp"
	"context"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/Bestbow35/rackward/internal/backup"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/metrics"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// GET /metrics (M28, decision 0056): the lab as it is now, in the Prometheus
// text format. It is built from the same functions as the pages and the
// summary, so the three agree. Current state only: history is Prometheus's job.
// Series are bounded: one per device, service, link, UPS, health item, backup
// target, certificate and collector. Nothing here holds a stored secret (the
// same scan that guards the token routes reads it).

// LoopStats are the scheduler loops' timings since the process started, for
// /metrics: how long the last collection cycle and the last check round took.
// The zero value (and nil) is fine: nothing is reported until a loop has run.
type LoopStats struct {
	mu        sync.Mutex
	cycleAt   time.Time
	cycleTook time.Duration
	roundAt   time.Time
	roundTook time.Duration
}

// CycleDone records a finished collection cycle.
func (l *LoopStats) CycleDone(started time.Time, took time.Duration) {
	if l == nil {
		return
	}
	l.mu.Lock()
	l.cycleAt, l.cycleTook = started, took
	l.mu.Unlock()
}

// RoundDone records a check round that ran checks.
func (l *LoopStats) RoundDone(at time.Time, took time.Duration) {
	if l == nil {
		return
	}
	l.mu.Lock()
	l.roundAt, l.roundTook = at, took
	l.mu.Unlock()
}

func (l *LoopStats) snapshot() (cycleAt time.Time, cycleTook time.Duration, roundAt time.Time, roundTook time.Duration) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.cycleAt, l.cycleTook, l.roundAt, l.roundTook
}

// GET /metrics
func (s *server) metricsPage(w http.ResponseWriter, r *http.Request) {
	if s.data == nil {
		writeError(w, http.StatusServiceUnavailable, "no inventory store")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	set, err := s.buildMetrics(ctx, time.Now())
	if err != nil {
		s.log.Error("api: metrics", "err", err)
		writeError(w, http.StatusInternalServerError, "could not load the lab")
		return
	}
	if n := set.Duplicates(); n > 0 {
		s.log.Warn("api: metrics: series were dropped because their labels repeat", "count", n)
	}
	w.Header().Set("Content-Type", metrics.ContentType)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = set.WriteTo(w)
}

// healthStatusValue is the number a health item's status is exposed as, so an
// alert is `rackward_health_status > 0`. Unknown has no sample.
func healthStatusValue(h model.HealthStatus) (float64, bool) {
	switch h {
	case model.HealthOK:
		return 0, true
	case model.HealthWarning:
		return 1, true
	case model.HealthDegraded:
		return 2, true
	}
	return 0, false
}

// usageFresh: an older reading of a machine whose source stopped answering is
// no sample.
const usageFresh = 15 * time.Minute

func unix(t time.Time) float64 { return float64(t.UnixMilli()) / 1000 }

func (s *server) buildMetrics(ctx context.Context, now time.Time) (*metrics.Set, error) {
	st, err := s.data.LoadState(ctx)
	if err != nil {
		return nil, err
	}
	ix := newIndex(st)
	set := metrics.New()
	name := func(id string) string {
		if d := ix.devices[id]; d != nil {
			return displayName(d)
		}
		return id
	}

	// Devices: the lab's hardware and its guests; clients (phones, laptops)
	// come and go and are not a problem when they leave.
	devUp := set.Gauge("rackward_device_up", "1 when the device is up and 0 when it is down. A device whose state isn't known has no sample. VMs and containers are included (guest says which), clients are not.")
	for i := range st.Devices {
		d := &st.Devices[i]
		if !d.Present || d.Kind == model.KindClient {
			continue
		}
		switch d.Status {
		case model.StatusUp:
			devUp.Add(1, "device", displayName(d), "id", d.ID, "kind", string(d.Kind), "guest", string(d.GuestKind))
		case model.StatusDown:
			devUp.Add(0, "device", displayName(d), "id", d.ID, "kind", string(d.Kind), "guest", string(d.GuestKind))
		}
	}

	// What machines use now (decision 0156).
	cpu := set.Gauge("rackward_device_cpu_ratio", "How busy a machine's processor is, 0 to 1 of all its cores.")
	memUsed := set.Gauge("rackward_device_memory_used_bytes", "The memory in use, without what the system only caches where the source tells them apart.")
	memTotal := set.Gauge("rackward_device_memory_bytes", "The memory a machine has.")
	started := set.Gauge("rackward_device_start_time_seconds", "When the machine last started, as a Unix time.")
	for i := range st.Devices {
		d := &st.Devices[i]
		u, ok := ix.usage[d.ID]
		if !ok || !d.Present || now.Sub(u.ReadAt) > usageFresh {
			continue
		}
		labels := []string{"device", displayName(d), "id", d.ID, "kind", string(d.Kind), "guest", string(d.GuestKind)}
		if u.CPUPct != nil {
			cpu.Add(*u.CPUPct/100, labels...)
		}
		if u.MemUsed != nil {
			memUsed.Add(float64(*u.MemUsed), labels...)
		}
		if u.MemTotal > 0 {
			memTotal.Add(float64(u.MemTotal), labels...)
		}
		if u.Started != nil {
			started.Add(unix(*u.Started), labels...)
		}
	}

	// Services: the checks that are switched on and have an answer.
	if sd, ok := s.data.(RouteData); ok {
		svcs, err := sd.Services(ctx)
		if err != nil {
			return nil, err
		}
		up := set.Gauge("rackward_service_up", "1 when the service's check passes and 0 when it is down. Paused, switched-off and not yet checked services have no sample.")
		lat := set.Gauge("rackward_service_check_latency_seconds", "How long the service's last passing check took to connect or answer.")
		for _, v := range svcs {
			if !v.Check.Enabled || (v.DeviceID != "" && !v.DevicePresent) || v.DeviceMayBeOff {
				continue
			}
			labels := []string{"service", v.Name, "device", v.DeviceName, "id", strconv.FormatInt(v.ID, 10), "check", v.Check.Kind}
			switch v.Check.Status {
			case "up":
				up.Add(1, labels...)
				if v.Check.LastOK && v.Check.LastLatencyMS != nil && !v.Check.LastTS.IsZero() {
					lat.Add(*v.Check.LastLatencyMS/1000, labels...)
				}
			case "down":
				up.Add(0, labels...)
			}
		}
	}

	// Links: cables as they were last read, with the slower end's speed.
	linkUp := set.Gauge("rackward_link_up", "1 when the cable's link is up and 0 when it is down.")
	linkSpeed := set.Gauge("rackward_link_speed_bits_per_second", "The link's speed: the slower end's, and for a bond the sum of its members that are up. Not reported when neither end says.")
	for i := range st.Links {
		l := ix.link(&st.Links[i])
		labels := []string{"id", l.ID, "a", name(l.A.DeviceID), "a_port", l.A.Label, "b", name(l.B.DeviceID), "b_port", l.B.Label}
		linkUp.Add(metrics.Bool(l.Status == diff.LinkUp), labels...)
		if l.SpeedMbps > 0 {
			linkSpeed.Add(float64(l.SpeedMbps)*1e6, labels...)
		}
	}

	// Alerts: incidents that aren't resolved (they have no severity, decision 0055).
	if ad, ok := s.data.(AlertData); ok {
		open, err := ad.Incidents(ctx, store.IncidentQuery{Open: true, Problems: true, Limit: 500})
		if err != nil {
			return nil, err
		}
		var firing, recovering int
		for _, in := range open {
			if in.State == store.IncidentRecovering {
				recovering++
			} else {
				firing++
			}
		}
		g := set.Gauge("rackward_alerts_open", "Incidents that aren't resolved: open (the cause is still down) or recovering (it cleared and Rackward waits for what it took down).")
		g.Add(float64(firing), "state", "open")
		g.Add(float64(recovering), "state", "recovering")
	}

	// UPSes.
	onBat := set.Gauge("rackward_ups_on_battery", "1 when the UPS has lost mains and runs on its battery, 0 when it is on mains, off or in bypass.")
	charge := set.Gauge("rackward_ups_battery_charge_ratio", "The UPS's battery charge, 0 to 1.")
	load := set.Gauge("rackward_ups_load_ratio", "The UPS's output load, 0 to 1 of its rated power.")
	runtime := set.Gauge("rackward_ups_runtime_seconds", "How long the UPS says it can run at the current load.")
	for i := range st.Power {
		p := &st.Power[i]
		if p.Kind != model.PowerUPS {
			continue
		}
		labels := []string{"device", name(p.DeviceID), "id", p.DeviceID, "ups", p.Name}
		if p.State != "" && p.State != model.UPSUnknown {
			onBat.Add(metrics.Bool(p.State == model.UPSOnBattery), labels...)
		}
		if p.ChargePct != nil {
			charge.Add(*p.ChargePct/100, labels...)
		}
		if p.LoadPct != nil {
			load.Add(*p.LoadPct/100, labels...)
		}
		if p.RuntimeS != nil {
			runtime.Add(*p.RuntimeS, labels...)
		}
	}
	// Watts: per device where something measures it, and the lab's total.
	if pd, ok := s.data.(PowerData); ok {
		rep, err := s.buildPower(ctx, pd, now)
		if err != nil {
			return nil, err
		}
		devW := set.Gauge("rackward_device_power_watts", "What a device draws, where a meter, a plug, a PDU outlet or its management controller measures it. Estimates (a UPS's load times its rated power) are not here.")
		for _, d := range rep.Devices {
			if d.DeviceID != "" && d.Watts != nil && !d.Estimated {
				devW.Add(*d.Watts, "device", d.Name, "id", d.DeviceID, "kind", d.Kind)
			}
		}
		if rep.Lab.Meters > 0 {
			set.Gauge("rackward_lab_power_watts", "What the whole lab draws: every meter nothing upstream measures, once.").Add(rep.Lab.Watts)
		}
	}

	// Health: disks, pools and storage graded as the Health page does; every
	// certificate's expiry.
	hs := set.Gauge("rackward_health_status", "A disk, pool or storage's health: 0 ok, 1 warning, 2 degraded. Items whose state isn't known have no sample.")
	used := set.Gauge("rackward_storage_used_ratio", "How full a pool or storage is, 0 to 1.")
	full := set.Gauge("rackward_storage_full_timestamp_seconds", "When a pool or storage will be full at the rate it has been growing, as a Unix time. Only for what is growing. Subtract time() for what is left.")
	cert := set.Gauge("rackward_certificate_expiry_timestamp_seconds", "When a certificate a proxy serves expires, as a Unix time. Subtract time() for what is left.")
	for i := range st.Health {
		h := &st.Health[i]
		labels := []string{"device", name(h.DeviceID), "id", h.DeviceID, "kind", string(h.Kind), "name", h.Name}
		switch h.Kind {
		case model.HealthDisk, model.HealthPool, model.HealthStorage, model.HealthFilesystem:
			if v, ok := healthStatusValue(h.Status); ok {
				hs.Add(v, labels...)
			}
			if h.UsedPct != nil && h.Kind != model.HealthDisk {
				used.Add(*h.UsedPct/100, labels...)
			}
			if h.Full != nil && forecastHolds(h, now) {
				full.Add(unix(h.Full.FullAt), labels...)
			}
		case model.HealthCert:
			if h.NotAfter != nil {
				cert.Add(unix(*h.NotAfter), "device", name(h.DeviceID), "id", h.DeviceID, "name", h.Name)
			}
		}
	}

	// Backups: the age of the newest good copy, and whether it counts.
	bkOK := set.Gauge("rackward_backup_ok", "1 when a guest or dataset has a good copy within health.backup_max_age, 0 when its last backup failed, is too old, is only a local snapshot or doesn't exist. New ones that haven't run yet have no sample.")
	bkAge := set.Gauge("rackward_backup_age_seconds", "How old the newest good copy of a guest or dataset is.")
	for _, it := range buildBackups(st, s.rules, now).Items {
		if it.Status == backup.StatusPending {
			continue
		}
		labels := []string{"key", it.Key, "target", cmp.Or(it.DeviceName, it.Name, it.Target), "system", it.System}
		bkOK.Add(metrics.Bool(it.Status == backup.StatusOK), labels...)
		if it.LastSuccess != nil {
			bkAge.Add(max(0, now.Sub(*it.LastSuccess).Seconds()), labels...)
		}
	}

	// Updates: totals, never one series per version.
	if s.updatesSet.Store != nil {
		rep, err := s.buildUpdates(ctx, s.updatesSet)
		if err != nil {
			return nil, err
		}
		set.Gauge("rackward_updates_available", "Things running an older version than the newest known.").Add(float64(rep.Summary.Outdated))
		set.Gauge("rackward_updates_vulnerable", "Things running a version with a known CVE.").Add(float64(rep.Summary.Vulnerable))
	}

	// Rackward itself.
	set.Gauge("rackward_build_info", "The running build; the value is always 1.").Add(1,
		"version", s.build.Version, "commit", s.build.Commit, "date", s.build.Date)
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
	colUp := set.Gauge("rackward_collector_up", "1 when the source's last read worked, 0 when it failed. A source that hasn't been read yet has no sample.")
	colTook := set.Gauge("rackward_collector_duration_seconds", "How long the source's last read took.")
	colAt := set.Gauge("rackward_collector_last_run_timestamp_seconds", "When the source's last read finished, as a Unix time.")
	var newest time.Time
	for _, c := range list {
		r, ran := last[c.Name]
		if !ran {
			continue
		}
		labels := []string{"collector", c.Name, "kind", c.Kind}
		colUp.Add(metrics.Bool(r.OK), labels...)
		colTook.Add(r.Finished.Sub(r.Started).Seconds(), labels...)
		colAt.Add(unix(r.Finished), labels...)
		if r.Finished.After(newest) {
			newest = r.Finished
		}
	}
	cycleAt, cycleTook, roundAt, roundTook := s.loops.snapshot()
	if !newest.IsZero() {
		set.Gauge("rackward_cycle_last_timestamp_seconds", "When the newest source read finished, as a Unix time: the last collection cycle.").Add(unix(newest))
	}
	if !cycleAt.IsZero() {
		set.Gauge("rackward_cycle_duration_seconds", "How long the last collection cycle took, from reading every source to saving. Since Rackward started.").Add(cycleTook.Seconds())
	}
	if !roundAt.IsZero() {
		set.Gauge("rackward_check_loop_duration_seconds", "How long the last service check round took. Since Rackward started.").Add(roundTook.Seconds())
		set.Gauge("rackward_check_loop_last_round_timestamp_seconds", "When the last service check round ran, as a Unix time.").Add(unix(roundAt))
	}
	return set, nil
}
