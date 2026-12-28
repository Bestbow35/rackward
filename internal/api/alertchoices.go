package api

import (
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/Bestbow35/rackward/internal/alert"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/feeds"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// Chooser is an Alerter that keeps what to be told about, by topic (decision 0122).
type Chooser interface {
	Choices(ctx context.Context) (m map[string]alert.Choice, chosen bool, err error)
	Choose(ctx context.Context, set map[string]alert.Choice) error
}

// EventCounter counts past events, for "how often would this have been".
type EventCounter interface {
	EventCounts(ctx context.Context, since time.Time) ([]store.EventCount, error)
}

// choiceDays is how far back "how often" looks.
const choiceDays = 30

// TopicDTO is one switch on the Alerts page.
type TopicDTO struct {
	ID      string   `json:"id"`
	Label   string   `json:"label"`
	Help    string   `json:"help,omitempty"`
	Level   string   `json:"level"` // essential | recommended | optional
	EarlyOf string   `json:"early_of,omitempty"`
	On      bool     `json:"on"`
	Notify  []string `json:"notify"` // empty = every target
	// Reminds: it has problems that stay open, so it can remind of them; RemindS is how often, 0 = never (decision 0173).
	Reminds bool `json:"reminds,omitempty"`
	RemindS int  `json:"remind_s"`
	Often   bool `json:"often,omitempty"`
	Own     bool `json:"own,omitempty"` // Rackward's own releases: always every target
	New     bool `json:"new,omitempty"` // added by an update since the last choice
	// Past: how often it happened in the last Days days.
	Past int `json:"past"`
	// Missing says what is needed before this can happen; "" = it can.
	Missing string `json:"missing,omitempty"`
	// Rules made by hand that send some of this too.
	Rules []string `json:"rules"`
}

// TopicCategoryDTO is a group of switches.
type TopicCategoryDTO struct {
	ID     string     `json:"id"`
	Label  string     `json:"label"`
	Help   string     `json:"help"`
	Topics []TopicDTO `json:"topics"`
}

// ChoicesDTO is GET /api/alerts/choices.
type ChoicesDTO struct {
	// Chosen: somebody chose. Until then nothing is sent by topic, and the
	// page offers the recommended ones.
	Chosen     bool               `json:"chosen"`
	Editable   bool               `json:"editable"`
	Days       int                `json:"days"`
	Targets    []alert.TargetInfo `json:"targets"`
	Categories []TopicCategoryDTO `json:"categories"`
}

func (s *server) chooser(w http.ResponseWriter) (Chooser, bool) {
	c, ok := s.alerter.(Chooser)
	if s.alerter == nil || !ok {
		writeError(w, http.StatusServiceUnavailable, "alerts are not running")
		return nil, false
	}
	return c, true
}

// alertChoices is GET /api/alerts/choices: everything Rackward can tell you
// about, by category, and what is on.
func (s *server) alertChoices(w http.ResponseWriter, r *http.Request) {
	c, ok := s.chooser(w)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	out, err := s.buildChoices(ctx, c)
	if err != nil {
		s.log.Error("api: alert choices", "err", err)
		writeError(w, http.StatusInternalServerError, "could not load what you chose")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) buildChoices(ctx context.Context, c Chooser) (*ChoicesDTO, error) {
	m, chosen, err := c.Choices(ctx)
	if err != nil {
		return nil, err
	}
	st, err := s.data.LoadState(ctx)
	if err != nil {
		return nil, err
	}
	out := &ChoicesDTO{Chosen: chosen, Editable: true, Days: choiceDays, Targets: s.alerter.TargetList(ctx)}
	if out.Targets == nil {
		out.Targets = []alert.TargetInfo{}
	}
	var rules []alert.RuleInfo
	if re, ok := s.alerter.(RuleEditor); ok {
		rules = re.RuleList(ctx)
	}
	class := map[string]string{}
	for i := range st.Devices {
		d := &st.Devices[i]
		class[d.ID] = alert.ClassOf(d.Kind, d.IsGuest())
	}
	var counts []store.EventCount
	if ec, ok := s.data.(EventCounter); ok {
		if counts, err = ec.EventCounts(ctx, time.Now().Add(-choiceDays*24*time.Hour)); err != nil {
			return nil, err
		}
	}
	can := s.canHappen(ctx, st)
	for _, cat := range alert.Categories {
		g := TopicCategoryDTO{ID: cat.ID, Label: cat.Label, Help: cat.Help, Topics: []TopicDTO{}}
		for i := range alert.Topics {
			t := &alert.Topics[i]
			if t.Category != cat.ID {
				continue
			}
			ch, known := m[t.ID]
			d := TopicDTO{ID: t.ID, Label: t.Label, Help: t.Help, Level: t.Level, EarlyOf: t.EarlyOf, On: ch.On,
				Notify: nonNil(ch.Notify), Reminds: t.Reminds(), RemindS: ch.RemindS, Often: t.Often, Own: t.Own, New: chosen && !known && !t.Own,
				Rules: alert.OtherRules(t, rules)}
			if t.Own {
				u := s.updatesSet
				if u.Settings == nil || u.Loop == nil {
					continue // no release check here (the demo)
				}
				d.On = u.Settings.Rackward(ctx) && u.Settings.ReleaseAlerts(ctx)
			}
			for _, n := range counts {
				cl := class[n.DeviceID]
				if cl == "" {
					cl = alert.ClassOf("", false)
				}
				if t.Covers(n.Kind, n.Subject, cl) {
					d.Past += n.N
				}
			}
			if t.Needs != "" && d.Past == 0 && !can(t) {
				d.Missing = t.Needs
			}
			g.Topics = append(g.Topics, d)
		}
		out.Categories = append(out.Categories, g)
	}
	return out, nil
}

// canHappen tells whether anything reports what a topic is about.
func (s *server) canHappen(ctx context.Context, st *diff.State) func(*alert.Topic) bool {
	health := map[model.HealthKind]bool{}
	for i := range st.Health {
		health[st.Health[i].Kind] = true
	}
	guests, wifi := false, false
	for i := range st.Devices {
		guests = guests || st.Devices[i].IsGuest()
		wifi = wifi || st.Devices[i].Kind == model.KindAP
	}
	apps, requests := false, false
	if md, ok := s.data.(interface {
		LoadMedia(ctx context.Context) (*store.MediaState, error)
	}); ok {
		if ms, err := md.LoadMedia(ctx); err == nil && ms != nil {
			apps = len(ms.Apps) > 0
			requests = slices.ContainsFunc(ms.Apps, func(a store.MediaApp) bool { return a.TakesRequests })
		}
	}
	u := s.updatesSet
	online := u.Settings != nil && u.Settings.Online(ctx)
	return func(t *alert.Topic) bool {
		if len(t.Health) > 0 {
			return slices.ContainsFunc(t.Health, func(k model.HealthKind) bool { return health[k] })
		}
		switch t.Category {
		case "guests":
			return guests
		case "backups":
			return len(st.Backups) > 0 || len(st.CheckIns) > 0
		case "power":
			return health[model.HealthUPS]
		}
		switch t.ID {
		case "wifi_roamed":
			return wifi
		case "media_app":
			return apps
		case "media_stuck", "media_ready":
			return requests
		case "security_issue":
			return online && u.CVEs
		}
		return true
	}
}

// putAlertChoices is PUT /api/alerts/choices {"set": {"disk": {"on": true, "notify": []}}}:
// change some switches; the others stay. Answers with the whole list.
func (s *server) putAlertChoices(w http.ResponseWriter, r *http.Request) {
	c, ok := s.chooser(w)
	if !ok {
		return
	}
	var body struct {
		Set map[string]alert.Choice `json:"set"`
	}
	if !decodeStrict(w, r, &body) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	own, ownSet := body.Set[alert.TopicRelease]
	delete(body.Set, alert.TopicRelease)
	if len(body.Set) > 0 {
		if err := c.Choose(ctx, body.Set); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	if ownSet {
		if err := s.chooseReleases(ctx, own.On); err != nil {
			s.log.Error("api: alert choices", "err", err)
			writeError(w, http.StatusInternalServerError, "could not save the setting")
			return
		}
	}
	s.broker.PublishAlerts()
	out, err := s.buildChoices(ctx, c)
	if err != nil {
		s.log.Error("api: alert choices", "err", err)
		writeError(w, http.StatusInternalServerError, "saved, but could not load the list again")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// chooseReleases switches Rackward's own release notice. On needs the release
// check too; off leaves the check as it is (the app still shows new versions).
func (s *server) chooseReleases(ctx context.Context, on bool) error {
	u := s.updatesSet
	if u.Settings == nil || u.Loop == nil {
		return nil
	}
	if on && !u.Settings.Rackward(ctx) {
		if err := u.Settings.Set(ctx, feeds.SettingRackward, true); err != nil {
			return err
		}
		defer u.Loop.Trigger()
	}
	return u.Settings.Set(ctx, feeds.SettingReleaseAlerts, on)
}
