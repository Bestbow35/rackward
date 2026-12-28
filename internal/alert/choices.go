package alert

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// ChoiceStore keeps what was chosen, as one setting.
type ChoiceStore interface {
	Setting(ctx context.Context, key string) (value string, ok bool, err error)
	SetSetting(ctx context.Context, key, value string) error
}

const settingChoices = "alerts.choices"

// choiceCooldown: after a message about something, the next about the same
// thing waits this long.
const choiceCooldown = 10 * time.Minute

// choicePrefix starts the rule name of a chosen topic. A rule made in the app
// can't have a ":" in its name.
const choicePrefix = "topic:"

// Choice is one topic's switch, and where its messages go.
type Choice struct {
	On bool `json:"on"`
	// Notify names the targets; empty = every target, also ones added later.
	Notify []string `json:"notify,omitempty"`
	// RemindS: tell again this often while the problem is open; 0 = never
	// (decision 0173). Only for a topic that Reminds.
	RemindS int `json:"remind_s,omitempty"`
}

// ChosenTopic is the topic a rule name stands for (nil: a rule by hand).
func ChosenTopic(rule string) *Topic {
	id, ok := strings.CutPrefix(rule, choicePrefix)
	if !ok {
		return nil
	}
	t, ok := TopicByID(id)
	if !ok {
		return nil
	}
	return t
}

// Recommended is what the page offers to turn on at first.
func Recommended() map[string]Choice {
	m := map[string]Choice{}
	for _, t := range Topics {
		if !t.Own && t.Level != LevelOptional {
			m[t.ID] = Choice{On: true}
		}
	}
	return m
}

// Choices returns what was chosen, by topic. chosen is false until something
// was: nothing is sent by topic then. A topic that isn't in the map is newer
// than the last look at the list, and off.
func (l *Loop) Choices(ctx context.Context) (m map[string]Choice, chosen bool, err error) {
	l.init()
	if l.ChoiceStore == nil {
		return nil, false, nil
	}
	v, ok, err := l.ChoiceStore.Setting(ctx, settingChoices)
	if err != nil || !ok {
		return nil, false, err
	}
	if err := json.Unmarshal([]byte(v), &m); err != nil {
		return nil, false, fmt.Errorf("alert choices: %w", err)
	}
	return m, true, nil
}

// Choose changes some topics' switches and leaves the others as they are. The
// first time, every topic not named is stored as off.
func (l *Loop) Choose(ctx context.Context, set map[string]Choice) error {
	l.init()
	if l.ChoiceStore == nil {
		return errors.New("choices can't be made in the app here")
	}
	targets := l.allTargets(ctx)
	for id, c := range set {
		t, ok := TopicByID(id)
		if !ok || t.Own {
			return fmt.Errorf("nothing to be told about is called %q", id)
		}
		if err := checkRemind(c.RemindS); err != nil {
			return err
		}
		if !t.Reminds() {
			c.RemindS = 0
		}
		c.Notify = cleanList(c.Notify)
		for _, n := range c.Notify {
			if _, ok := targets[n]; !ok {
				return fmt.Errorf("no target named %q", n)
			}
		}
		set[id] = c
	}
	l.choose.Lock()
	defer l.choose.Unlock()
	m, _, err := l.Choices(ctx)
	if err != nil {
		return err
	}
	if m == nil {
		m = map[string]Choice{}
	}
	for id, c := range set {
		m[id] = c
	}
	if err := l.saveChoices(ctx, m); err != nil {
		return err
	}
	l.loadRules(ctx)
	on := 0
	for _, c := range m {
		if c.On {
			on++
		}
	}
	l.Log.Info("alert choices saved", "changed", len(set), "on", on)
	return nil
}

// saveChoices stores the choices with every topic in them, so that only a
// topic a later version adds counts as new.
func (l *Loop) saveChoices(ctx context.Context, m map[string]Choice) error {
	for _, t := range Topics {
		if _, ok := m[t.ID]; !ok && !t.Own {
			m[t.ID] = Choice{}
		}
	}
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return l.ChoiceStore.SetSetting(ctx, settingChoices, string(b))
}

// choiceRules are the chosen topics as rules.
func (l *Loop) choiceRules(ctx context.Context) ([]Rule, error) {
	if l.ChoiceStore == nil {
		return nil, nil
	}
	m, chosen, err := l.Choices(ctx)
	if err != nil {
		return nil, err
	}
	if !chosen {
		if m, err = l.adoptPresets(ctx); err != nil || m == nil {
			return nil, err
		}
	}
	var all []string
	for n := range l.allTargets(ctx) {
		all = append(all, n)
	}
	slices.Sort(all)
	var out []Rule
	for i := range Topics {
		t := &Topics[i]
		c := m[t.ID]
		if !c.On || t.Own {
			continue
		}
		r := Rule{Name: choicePrefix + t.ID, Notify: c.Notify, Cooldown: choiceCooldown, Remind: time.Duration(c.RemindS) * time.Second, topic: t}
		if len(r.Notify) == 0 {
			r.Notify = all
		}
		for _, k := range t.Kinds {
			r.Kinds = append(r.Kinds, string(k))
		}
		out = append(out, r)
	}
	return out, nil
}

// onlyTo names the topics that are on and set to go to this target by name.
func (l *Loop) onlyTo(ctx context.Context, target string) ([]string, error) {
	m, _, err := l.Choices(ctx)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, t := range Topics {
		if c := m[t.ID]; c.On && slices.Contains(c.Notify, target) {
			out = append(out, "“"+t.Label+"”")
		}
	}
	return out, nil
}

// presets are the rules the Alerts page made before there were topics
// (decision 0027), by name.
var presets = map[string][]string{
	"Services down":     {"service_down"},
	"Devices offline":   {"device_down", "device_gone", "guest_stopped"},
	"Links down":        {"link_down"},
	"Health problems":   {"health_degraded"},
	"Backups":           {"backup_failed", "backup_missing"},
	"Power cuts":        {"ups_on_battery", "ups_low_battery"},
	"Warranties":        {"warranty_ending"},
	"Media problems":    {"media_stage_down", "media_request_stuck"},
	"Health warnings":   {"health_warning"},
	"New devices":       {"device_new"},
	"Internet exposure": {"exposure_new"},
	"Failed logins":     {"login_failures"},
	"IP conflicts":      {"ip_conflict", "ip_conflict_cleared"},
	"Network changes":   {"ip_changed", "link_moved"},
	"Media ready":       {"media_request_available"},
}

// adoptPresets turns the rules that page made into choices, once: the same
// messages go to the same places, and the switches show them. A rule changed
// by hand since (its kinds, devices, cooldown) stays a rule. nil = none.
func (l *Loop) adoptPresets(ctx context.Context) (map[string]Choice, error) {
	if l.RuleStore == nil {
		return nil, nil
	}
	l.choose.Lock()
	defer l.choose.Unlock()
	if m, chosen, err := l.Choices(ctx); err != nil || chosen {
		return m, err // somebody was faster
	}
	rules, err := l.RuleStore.AlertRules(ctx)
	if err != nil {
		return nil, err
	}
	targets := l.allTargets(ctx)
	m := map[string]Choice{}
	var used []string
	for _, r := range rules {
		if !untouched(r) || l.configRule(r.Name) {
			continue
		}
		used = append(used, r.Name)
		notify := slices.Clone(r.Notify)
		if everyTarget(notify, targets) {
			notify = nil
		}
		for _, t := range Topics {
			if len(t.Kinds) == 0 || !t.within(r.Kinds) {
				continue
			}
			m[t.ID] = Choice{On: true, Notify: notify}
		}
	}
	if len(used) == 0 {
		return nil, nil
	}
	if err := l.saveChoices(ctx, m); err != nil {
		return nil, err
	}
	for _, n := range used {
		if err := l.RuleStore.DeleteAlertRule(ctx, n); err != nil {
			// Both send now, to the same places: still one message each.
			l.Log.Warn("alert rule not replaced by its choices", "rule", n, "err", err)
		}
	}
	l.Log.Info("alert rules are now choices on the Alerts page", "rules", strings.Join(used, ", "))
	return m, nil
}

// untouched: the rule is one of the old presets, as it was made.
func untouched(r store.AlertRule) bool {
	want, ok := presets[r.Name]
	if !ok || len(r.Device) > 0 || len(r.Service) > 0 || r.Immediate || r.CooldownS != 600 || len(r.Kinds) != len(want) {
		return false
	}
	for _, k := range r.Kinds {
		if !slices.Contains(want, k) {
			return false
		}
	}
	return true
}

func everyTarget(names []string, targets map[string]string) bool {
	for t := range targets {
		if !slices.Contains(names, t) {
			return false
		}
	}
	return true
}

// within: every kind of the topic was in the rule. A topic of problems and
// early warnings (app_unhealthy) counts by its problems.
func (t *Topic) within(ruleKinds []string) bool {
	for _, k := range t.Kinds {
		if !slices.Contains(ruleKinds, string(k)) && k != model.EventHealthWarning {
			return false
		}
	}
	return slices.Contains(ruleKinds, string(t.Kinds[0]))
}

// OtherRules names the rules by hand (config.yaml's and the app's) that also
// send something of this topic.
func OtherRules(t *Topic, rules []RuleInfo) []string {
	out := []string{}
	for _, r := range rules {
		for _, k := range t.Kinds {
			if slices.Contains(r.Kinds, string(k)) {
				out = append(out, r.Name)
				break
			}
		}
	}
	return out
}

// class is the class of a device in the inventory ("other" when unknown).
func (g *Graph) class(id string) string {
	d := g.dev[id]
	if d == nil {
		return classOther
	}
	return ClassOf(d.Kind, d.IsGuest())
}
