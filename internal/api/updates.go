package api

import (
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"time"

	"github.com/Bestbow35/rackward/internal/about"
	"github.com/Bestbow35/rackward/internal/actions"
	"github.com/Bestbow35/rackward/internal/appver"
	"github.com/Bestbow35/rackward/internal/container"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/feeds"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
	"github.com/Bestbow35/rackward/internal/updates"
)

// UpdatesSetup links the Updates and About pages to the version data and
// the opt-in online lookups (M19, decision 0034).
type UpdatesSetup struct {
	Store    feeds.Store
	Settings *feeds.Settings
	// Loop runs the lookups; nil = "Check now" answers 503 (demo).
	Loop *feeds.Loop
	CVEs bool // updates.cves
	// Apps asks the web apps for their version now; nil = they aren't read
	// (services.identify: false). Decision 0147.
	Apps func()
	// About: the changelog the binary carries, the database's schema and path
	// (for the last upgrade's copy).
	Changelog string
	Schema    int64
	DBPath    string
}

// UpdateItemDTO is one thing that runs a version, with where it runs.
type UpdateItemDTO struct {
	updates.Item
	DeviceName string `json:"device_name,omitempty"`
	HostName   string `json:"host_name,omitempty"`
	// How it is installed, for the steps under "How to update" (decision 0183).
	HostOS    string          `json:"host_os,omitempty"` // "Proxmox VE", "TrueNAS", "Kubernetes"…
	GuestKind model.GuestKind `json:"guest_kind,omitempty"`
	GuestID   string          `json:"guest_id,omitempty"`
	Image     string          `json:"image,omitempty"`
	Install   *model.Install  `json:"install,omitempty"`
}

// UnreadAppDTO is an app Rackward recognises that didn't say its version.
type UnreadAppDTO struct {
	Name       string `json:"name"`
	DeviceID   string `json:"device_id,omitempty"`
	DeviceName string `json:"device_name,omitempty"`
	Login      bool   `json:"login,omitempty"` // it wants a login: its Home widget has one
	Error      string `json:"error,omitempty"`
}

// UpdatesReport is the Updates page.
type UpdatesReport struct {
	Online           bool            `json:"online"`
	CVEs             bool            `json:"cves"`
	RackwardReleases bool            `json:"rackward_releases"`
	Checking         bool            `json:"checking"`
	CanCheck         bool            `json:"can_check"`
	Items            []UpdateItemDTO `json:"items"`
	Unread           []UnreadAppDTO  `json:"unread"` // apps that didn't say their version
	Summary          updates.Summary `json:"summary"`
	LastChecked      *time.Time      `json:"last_checked,omitempty"`
	Errors           []string        `json:"errors"` // online lookups that failed last time
	Recent           []model.Event   `json:"recent"` // the latest version changes
}

func (s *server) updatesStore(w http.ResponseWriter) (UpdatesSetup, bool) {
	u := s.updatesSet
	if u.Store == nil {
		writeError(w, http.StatusServiceUnavailable, "updates are not set up")
		return u, false
	}
	return u, true
}

// GET /api/updates
func (s *server) updatesPage(w http.ResponseWriter, r *http.Request) {
	u, ok := s.updatesStore(w)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	rep, err := s.buildUpdates(ctx, u)
	if err != nil {
		s.log.Error("api: updates", "err", err)
		writeError(w, http.StatusInternalServerError, "could not load the versions")
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

func (s *server) buildUpdates(ctx context.Context, u UpdatesSetup) (*UpdatesReport, error) {
	st, err := s.data.LoadState(ctx)
	if err != nil {
		return nil, err
	}
	items, cache, err := assessUpdates(ctx, u, st)
	if err != nil {
		return nil, err
	}
	rep := &UpdatesReport{Online: u.Settings.Online(ctx), CVEs: u.CVEs, RackwardReleases: u.Settings.Rackward(ctx),
		Items: []UpdateItemDTO{}, Unread: []UnreadAppDTO{}, Errors: []string{}, Recent: []model.Event{}}
	rep.CanCheck = u.Apps != nil || (u.Loop != nil && rep.Online)
	if u.Loop != nil {
		rep.Checking = u.Loop.Running()
	}
	for k, c := range cache {
		if k == feeds.RackwardKey || !rep.Online {
			continue
		}
		if rep.LastChecked == nil || c.FetchedAt.After(*rep.LastChecked) {
			t := c.FetchedAt
			rep.LastChecked = &t
		}
		if c.Error != "" {
			rep.Errors = append(rep.Errors, c.Error)
		}
	}
	slices.Sort(rep.Errors)
	ix := newIndex(st)
	rep.Summary = updates.Summarize(items)
	for _, it := range items {
		d := UpdateItemDTO{Item: it}
		if dev := ix.devices[it.DeviceID]; dev != nil {
			d.DeviceName = cmp.Or(dev.Name, dev.Hostname, dev.MgmtIP)
			d.GuestKind, d.GuestID, d.Image, d.Install = dev.GuestKind, dev.GuestID, dev.Image, dev.Install
			if h := ix.devices[dev.ParentID]; h != nil {
				d.HostName, d.HostOS = cmp.Or(h.Name, h.Hostname, h.MgmtIP), h.OS
			}
		}
		rep.Items = append(rep.Items, d)
	}
	unread, err := feeds.UnreadNow(ctx, u.Store)
	if err != nil {
		return nil, err
	}
	for _, x := range unread {
		d := UnreadAppDTO{Name: appver.Name(x.App), DeviceID: x.DeviceID}
		if dev := ix.devices[x.DeviceID]; dev != nil {
			d.DeviceName = cmp.Or(dev.Name, dev.Hostname, dev.MgmtIP)
		}
		if d.Login = x.Why == store.NeedsLogin; !d.Login {
			d.Error = x.Why
		}
		rep.Unread = append(rep.Unread, d)
	}
	if evs, err := s.data.Events(ctx, store.EventQuery{Kinds: []string{string(model.EventVersionChanged)}, Limit: 20}); err == nil {
		rep.Recent = append(rep.Recent, evs...)
	}
	return rep, nil
}

// assessUpdates pairs what runs with the newer versions known, and returns
// the lookups it used. The lookups count only while online checks are on.
func assessUpdates(ctx context.Context, u UpdatesSetup, st *diff.State) ([]updates.Item, map[string]store.Cached, error) {
	running, err := feeds.RunningNow(ctx, u.Store)
	if err != nil {
		return nil, nil, err
	}
	cache, err := u.Store.ReleaseCache(ctx)
	if err != nil {
		return nil, nil, err
	}
	var known updates.Known
	if u.Settings.Online(ctx) {
		known = feeds.KnownFrom(cache)
	}
	ignored, err := u.Store.IgnoredUpdates(ctx)
	if err != nil {
		return nil, nil, err
	}
	return updates.MarkIgnored(updates.Assess(running, st.Updates, known), ignored), cache, nil
}

// PUT /api/updates/ignored {key, ignore}: "version" = not until something newer
// is known, "always" = never, "" = show it again (decision 0135).
func (s *server) ignoreUpdate(w http.ResponseWriter, r *http.Request) {
	u, ok := s.updatesStore(w)
	if !ok {
		return
	}
	ud, ok := u.Store.(interface {
		IgnoreUpdate(ctx context.Context, key string, ig *updates.Ignore) error
	})
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "nothing to save this in")
		return
	}
	var b struct {
		Key    string `json:"key"`
		Ignore string `json:"ignore"`
	}
	if !decodeStrict(w, r, &b) {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	st, err := s.data.LoadState(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the inventory")
		return
	}
	items, _, err := assessUpdates(ctx, u, st)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the versions")
		return
	}
	i := slices.IndexFunc(items, func(x updates.Item) bool { return x.Key == b.Key })
	if i < 0 {
		writeError(w, http.StatusNotFound, "nothing with that key runs")
		return
	}
	var ig *updates.Ignore
	switch b.Ignore {
	case "":
	case updates.IgnoredAlways:
		ig = &updates.Ignore{Always: true}
	case updates.IgnoredVersion:
		now := items[i].IgnoreNow()
		ig = &now
	default:
		writeError(w, http.StatusBadRequest, "ignore must be version, always or empty")
		return
	}
	if err := ud.IgnoreUpdate(ctx, b.Key, ig); err != nil {
		s.manualError(w, "save the choice", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type updateSettingsBody struct {
	Online           *bool `json:"online"`
	RackwardReleases *bool `json:"rackward_releases"`
	ReleaseAlerts    *bool `json:"release_alerts"`
}

// PUT /api/updates/settings: the opt-in switches, and whether a new Rackward
// also goes to the alert targets.
func (s *server) putUpdateSettings(w http.ResponseWriter, r *http.Request) {
	u, ok := s.updatesStore(w)
	if !ok {
		return
	}
	var b updateSettingsBody
	if !decodeStrict(w, r, &b) {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	for key, v := range map[string]*bool{feeds.SettingOnline: b.Online, feeds.SettingRackward: b.RackwardReleases,
		feeds.SettingReleaseAlerts: b.ReleaseAlerts} {
		if v == nil {
			continue
		}
		if err := u.Settings.Set(ctx, key, *v); err != nil {
			s.manualError(w, "save the setting", err)
			return
		}
	}
	if u.Loop != nil {
		u.Loop.Trigger() // a switch turned on: look up now
	}
	w.WriteHeader(http.StatusNoContent)
}

// POST /api/updates/check: ask the web apps, and look up online, now (what wasn't read in the last minutes).
func (s *server) checkUpdates(w http.ResponseWriter, _ *http.Request) {
	if s.updatesSet.Loop == nil && s.updatesSet.Apps == nil {
		writeError(w, http.StatusServiceUnavailable, "online checks aren't available here")
		return
	}
	if s.updatesSet.Apps != nil {
		s.updatesSet.Apps()
	}
	if s.updatesSet.Loop != nil {
		s.updatesSet.Loop.Trigger()
	}
	w.WriteHeader(http.StatusAccepted)
}

// VersionsReport is a device's versions and their history (device page).
type VersionsReport struct {
	Items   []updates.Item `json:"items"`
	History []model.Event  `json:"history"`
}

// GET /api/devices/{id}/versions
func (s *server) deviceVersions(w http.ResponseWriter, r *http.Request) {
	u, ok := s.updatesStore(w)
	if !ok {
		return
	}
	id := r.PathValue("id")
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	st, err := s.data.LoadState(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the inventory")
		return
	}
	running, err := feeds.RunningNow(ctx, u.Store)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the versions")
		return
	}
	var mine []updates.Running
	for _, x := range running {
		if x.DeviceID == id {
			mine = append(mine, x)
		}
	}
	var reports []model.UpdateInfo
	for _, x := range st.Updates {
		if x.DeviceID == id {
			reports = append(reports, x)
		}
	}
	var known updates.Known
	if u.Settings.Online(ctx) {
		if cache, err := u.Store.ReleaseCache(ctx); err == nil {
			known = feeds.KnownFrom(cache)
		}
	}
	ignored, err := u.Store.IgnoredUpdates(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the versions")
		return
	}
	rep := VersionsReport{Items: updates.MarkIgnored(updates.Assess(mine, reports, known), ignored), History: []model.Event{}}
	if rep.Items == nil {
		rep.Items = []updates.Item{}
	}
	evs, err := s.data.Events(ctx, store.EventQuery{DeviceID: id, Kinds: []string{string(model.EventVersionChanged)}, Limit: 200})
	if err == nil {
		rep.History = append(rep.History, evs...)
	}
	writeJSON(w, http.StatusOK, rep)
}

// --- About (Rackward's own version) ---

// ReleaseDTO is Rackward's newest release, as GitHub says.
type ReleaseDTO struct {
	Version   string     `json:"version,omitempty"`
	URL       string     `json:"url,omitempty"`
	Published *time.Time `json:"published,omitempty"`
	Newer     bool       `json:"newer"` // newer than what runs
	// Releases: every release newer than what runs, newest first, when there is
	// more than one. An update goes straight to the first (decision 0177).
	Releases []ReleaseRef `json:"releases,omitempty"`
	// Dismissed: the banner was closed for this release.
	Dismissed bool      `json:"dismissed,omitempty"`
	Checked   time.Time `json:"checked"`
	Error     string    `json:"error,omitempty"`
}

// ReleaseRef is one release and where its notes are.
type ReleaseRef struct {
	Version   string     `json:"version"`
	URL       string     `json:"url,omitempty"`
	Published *time.Time `json:"published,omitempty"`
}

func releaseRef(r updates.Release) ReleaseRef {
	ref := ReleaseRef{Version: r.Version, URL: r.URL}
	if !r.Published.IsZero() {
		ref.Published = &r.Published
	}
	return ref
}

// WhatsNewDTO is the changelog between the version seen last and this one.
type WhatsNewDTO struct {
	From     string          `json:"from"`
	To       string          `json:"to"`
	Sections []about.Section `json:"sections"`
}

// AboutReport is the About page and the sidebar's version line.
type AboutReport struct {
	Version          string `json:"version"`
	Commit           string `json:"commit"`
	Date             string `json:"date"`
	Schema           int64  `json:"schema"`
	Release          bool   `json:"release"` // a release build (not dev)
	RackwardReleases bool   `json:"rackward_releases"`
	// AskReleases: nobody has said yet whether to look for new releases: the
	// app asks (decision 0047). ReleaseAlerts: a new one also goes to the
	// AlertTargets.
	AskReleases   bool            `json:"ask_releases,omitempty"`
	ReleaseAlerts bool            `json:"release_alerts"`
	AlertTargets  int             `json:"alert_targets"`
	Latest        *ReleaseDTO     `json:"latest,omitempty"`
	WhatsNew      *WhatsNewDTO    `json:"whats_new,omitempty"`
	Changelog     []about.Section `json:"changelog"`
	LastUpgrade   *store.Backup   `json:"last_upgrade,omitempty"`
	// Container is set in the container image (decision 0150): the update that didn't start, if one didn't.
	Container *container.Status `json:"container,omitempty"`
	// OneClick is set where Rackward can be updated from the app, or could be
	// after one command (decision 0164).
	OneClick *actions.UpgradeStatus `json:"one_click,omitempty"`
}

// settingSeen is the last version the What's new panel was shown for;
// settingDismissed the release whose banner was closed.
const (
	settingSeen      = "about.seen_version"
	settingDismissed = "about.dismissed_release"
)

// GET /api/about
func (s *server) about(w http.ResponseWriter, r *http.Request) {
	u := s.updatesSet
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	rep := AboutReport{Version: s.build.Version, Commit: s.build.Commit, Date: s.build.Date, Schema: u.Schema,
		Release: about.IsRelease(s.build.Version), Changelog: about.Parse(u.Changelog)}
	if rep.Changelog == nil {
		rep.Changelog = []about.Section{}
	}
	if !identityOf(r).viewer() { // who only looks can't update
		rep.OneClick = s.upgrades()
	}
	if u.Store == nil {
		writeJSON(w, http.StatusOK, rep)
		return
	}
	rep.RackwardReleases = u.Settings.Rackward(ctx)
	// Asked only where an answer does something: a release build that can look.
	rep.AskReleases = rep.Release && u.Loop != nil && !u.Settings.Answered(ctx)
	rep.ReleaseAlerts = u.Settings.ReleaseAlerts(ctx)
	if s.alerter != nil {
		rep.AlertTargets = len(s.alerter.TargetList(ctx))
	}
	rep.Container = container.StatusOf(u.DBPath)
	if rep.Container != nil && rep.Container.NotKept != "" {
		rep.OneClick = nil // it would be refused: there is no way back
	}
	if u.DBPath != "" {
		if b, err := store.ReadBackup(u.DBPath); err == nil {
			b.File = "" // where it is is the host's business
			rep.LastUpgrade = b
		}
	}
	if rep.RackwardReleases {
		if cache, err := u.Store.ReleaseCache(ctx); err == nil {
			if c, ok := cache[feeds.RackwardKey]; ok {
				rep.Latest = latestDTO(c, s.build.Version)
				if v, ok, err := u.Store.Setting(ctx, settingDismissed); err == nil && ok {
					rep.Latest.Dismissed = v == rep.Latest.Version
				}
			}
		}
	}
	rep.WhatsNew = s.whatsNew(ctx, u, rep.Changelog)
	writeJSON(w, http.StatusOK, rep)
}

func latestDTO(c store.Cached, running string) *ReleaseDTO {
	d := &ReleaseDTO{Checked: c.FetchedAt, Error: c.Error}
	var rel updates.Release
	if err := json.Unmarshal([]byte(c.Data), &rel); err == nil && rel.Version != "" {
		d.Version, d.URL = rel.Version, rel.URL
		if !rel.Published.IsZero() {
			p := rel.Published
			d.Published = &p
		}
		d.Newer = about.IsRelease(running) && updates.Compare(running, rel.Version) < 0
		if d.Newer {
			refs := []ReleaseRef{releaseRef(rel)}
			for _, b := range rel.Between {
				if updates.Compare(running, b.Version) < 0 { // an update since the lookup leaves fewer
					refs = append(refs, releaseRef(b))
				}
			}
			if len(refs) > 1 {
				d.Releases = refs
			}
		}
	}
	return d
}

// whatsNew is the changelog since the version last seen. The first time a
// version is seen at all (a new install) there's nothing to show: it's
// recorded as seen.
func (s *server) whatsNew(ctx context.Context, u UpdatesSetup, cl []about.Section) *WhatsNewDTO {
	cur := s.build.Version
	if !about.IsRelease(cur) {
		return nil
	}
	seen, ok, err := u.Store.Setting(ctx, settingSeen)
	if err != nil {
		return nil
	}
	if !ok || !about.IsRelease(seen) {
		_ = u.Store.SetSetting(ctx, settingSeen, cur)
		return nil
	}
	if updates.Compare(seen, cur) >= 0 {
		return nil
	}
	secs := about.Between(cl, seen, cur)
	if len(secs) == 0 {
		return nil
	}
	return &WhatsNewDTO{From: seen, To: cur, Sections: secs}
}

// POST /api/about/check: look for a newer Rackward now, so the Update button
// offers what is newest at this moment (decision 0177). Answers when done.
func (s *server) aboutCheck(w http.ResponseWriter, r *http.Request) {
	if s.updatesSet.Loop == nil {
		writeError(w, http.StatusServiceUnavailable, "online checks aren't available here")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), ownCheckTimeout)
	defer cancel()
	if err := s.updatesSet.Loop.CheckOwn(ctx); err != nil {
		s.log.Warn("api: release check", "err", err)
		writeError(w, http.StatusBadGateway, "GitHub couldn't be asked for the newest release")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ownCheckTimeout: somebody is waiting for the answer.
const ownCheckTimeout = 10 * time.Second

// POST /api/about/dismiss {version}: close the banner for that release.
func (s *server) aboutDismiss(w http.ResponseWriter, r *http.Request) {
	u, ok := s.updatesStore(w)
	if !ok {
		return
	}
	var b struct {
		Version string `json:"version"`
	}
	if !decodeStrict(w, r, &b) {
		return
	}
	if !about.IsRelease(b.Version) || len(b.Version) > 40 {
		writeError(w, http.StatusBadRequest, "version: a release, like v1.2.0")
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	if err := u.Store.SetSetting(ctx, settingDismissed, b.Version); err != nil {
		s.manualError(w, "save", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// POST /api/about/seen: the What's new panel was read.
func (s *server) aboutSeen(w http.ResponseWriter, r *http.Request) {
	u, ok := s.updatesStore(w)
	if !ok {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	if err := u.Store.SetSetting(ctx, settingSeen, s.build.Version); err != nil {
		s.manualError(w, "save", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
