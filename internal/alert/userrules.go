package alert

import (
	"context"
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// RuleStore keeps the alert rules added in the app (decision 0027). Rules in
// config.yaml stay in Loop.Rules; a stored rule with a config rule's name is
// ignored (config wins, as for targets).
type RuleStore interface {
	AlertRules(ctx context.Context) ([]store.AlertRule, error)
	SaveAlertRule(ctx context.Context, r store.AlertRule) error
	DeleteAlertRule(ctx context.Context, name string) error
}

// RuleInfo is a rule as the UI sees it.
type RuleInfo struct {
	Name      string   `json:"name"`
	Kinds     []string `json:"kinds"`
	Device    []string `json:"device,omitempty"`
	Service   []string `json:"service,omitempty"`
	Notify    []string `json:"notify"`
	CooldownS int      `json:"cooldown_s"`
	Immediate bool     `json:"immediate,omitempty"`
	RemindS   int      `json:"remind_s,omitempty"` // 0 = no reminders (decision 0173)
	From      string   `json:"from"`               // config | ui
}

// ErrRuleFromConfig: the rule is in config.yaml.
var ErrRuleFromConfig = errors.New("this rule is defined in config.yaml: edit it there")

var reRule = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 _.-]{0,63}$`)

// MaxCooldown bounds a rule's cooldown set in the app.
const MaxCooldown = 24 * time.Hour

func ruleFromStore(x store.AlertRule) Rule {
	r := Rule{Name: x.Name, Notify: slices.Clone(x.Notify), Cooldown: time.Duration(x.CooldownS) * time.Second,
		Immediate: x.Immediate, Remind: time.Duration(x.RemindS) * time.Second}
	for _, k := range x.Kinds {
		if IsProblem(model.EventKind(k)) || IsNotice(model.EventKind(k)) {
			r.Kinds = append(r.Kinds, k)
		}
	}
	for _, p := range x.Device {
		r.Device = append(r.Device, strings.ToLower(p))
	}
	for _, p := range x.Service {
		r.Service = append(r.Service, strings.ToLower(p))
	}
	return r
}

func (l *Loop) configRule(name string) bool {
	for _, r := range l.Rules {
		if strings.EqualFold(r.Name, name) {
			return true
		}
	}
	return false
}

// loadRules refreshes the rules in use: config.yaml's plus the app's.
func (l *Loop) loadRules(ctx context.Context) []Rule {
	out := slices.Clone(l.Rules)
	chosen, err := l.choiceRules(ctx)
	if err != nil {
		l.Log.Warn("alert choices", "err", err)
		l.mu.Lock()
		defer l.mu.Unlock()
		return l.active // keep the last good set
	}
	out = append(out, chosen...)
	if l.RuleStore != nil {
		xs, err := l.RuleStore.AlertRules(ctx)
		if err != nil {
			l.Log.Warn("alert rules", "err", err)
			l.mu.Lock()
			defer l.mu.Unlock()
			return l.active // keep the last good set
		}
		for _, x := range xs {
			if !l.configRule(x.Name) {
				out = append(out, ruleFromStore(x))
			}
		}
	}
	l.mu.Lock()
	l.active = out
	l.mu.Unlock()
	return out
}

// activeRules is the rule set as of the last load.
func (l *Loop) activeRules() []Rule {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.active == nil {
		return l.Rules
	}
	return l.active
}

// RuleList describes every rule: config.yaml's first, then the app's. What
// was chosen by topic isn't a rule here: Choices has it.
func (l *Loop) RuleList(ctx context.Context) []RuleInfo {
	l.init()
	rules := l.loadRules(ctx)
	out := []RuleInfo{}
	for _, r := range rules {
		if r.topic != nil {
			continue
		}
		from := FromUI
		if l.configRule(r.Name) {
			from = FromConfig
		}
		out = append(out, RuleInfo{Name: r.Name, Kinds: nonNilStrs(r.Kinds), Device: r.Device, Service: r.Service,
			Notify: nonNilStrs(r.Notify), CooldownS: int(r.Cooldown.Seconds()), Immediate: r.Immediate,
			RemindS: int(r.Remind.Seconds()), From: from})
	}
	return out
}

func nonNilStrs(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

func cleanList(v []string) []string {
	var out []string
	for _, s := range v {
		if s = strings.TrimSpace(s); s != "" && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// SaveRule adds or replaces a rule made in the app. Its targets must exist.
func (l *Loop) SaveRule(ctx context.Context, in RuleInfo) error {
	l.init()
	in.Name = strings.TrimSpace(in.Name)
	switch {
	case l.RuleStore == nil:
		return errors.New("rules can't be added in the app here")
	case !reRule.MatchString(in.Name):
		return errors.New("name: letters, digits, spaces and . _ - (up to 64)")
	case l.configRule(in.Name):
		return ErrRuleFromConfig
	}
	in.Kinds, in.Notify = cleanList(in.Kinds), cleanList(in.Notify)
	in.Device, in.Service = cleanList(in.Device), cleanList(in.Service)
	if len(in.Kinds) == 0 {
		return errors.New("pick at least one thing to be told about")
	}
	for _, k := range in.Kinds {
		if !IsProblem(model.EventKind(k)) && !IsNotice(model.EventKind(k)) {
			return fmt.Errorf("unknown event kind %q", k)
		}
	}
	if len(in.Notify) == 0 {
		return errors.New("pick at least one place to send it (add a target first)")
	}
	targets := l.allTargets(ctx)
	for _, t := range in.Notify {
		if _, ok := targets[t]; !ok {
			return fmt.Errorf("no target named %q: add it under Targets first", t)
		}
	}
	for _, p := range append(slices.Clone(in.Device), in.Service...) {
		if _, err := path.Match(strings.ToLower(p), ""); err != nil {
			return fmt.Errorf("not a valid pattern: %q", p)
		}
	}
	if in.CooldownS < 0 || time.Duration(in.CooldownS)*time.Second > MaxCooldown {
		return errors.New("cooldown: between 0 and 24 hours")
	}
	if err := checkRemind(in.RemindS); err != nil {
		return err
	}
	x := store.AlertRule{Name: in.Name, Kinds: in.Kinds, Device: in.Device, Service: in.Service, Notify: in.Notify,
		CooldownS: in.CooldownS, Immediate: in.Immediate, RemindS: in.RemindS}
	if err := l.RuleStore.SaveAlertRule(ctx, x); err != nil {
		return err
	}
	l.loadRules(ctx)
	l.Log.Info("alert rule saved", "rule", in.Name, "kinds", strings.Join(in.Kinds, ","), "notify", strings.Join(in.Notify, ","))
	return nil
}

// RemoveRule deletes a rule made in the app.
func (l *Loop) RemoveRule(ctx context.Context, name string) error {
	l.init()
	if l.configRule(name) {
		return ErrRuleFromConfig
	}
	if l.RuleStore == nil {
		return store.ErrNotFound
	}
	if err := l.RuleStore.DeleteAlertRule(ctx, name); err != nil {
		return err
	}
	l.loadRules(ctx)
	l.Log.Info("alert rule removed", "rule", name)
	return nil
}
