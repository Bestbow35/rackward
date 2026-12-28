package alert

import (
	"path"
	"slices"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

// Rule is a config rule (alerts.rules): which events, and where to send them.
type Rule struct {
	Name     string
	Kinds    []string
	Device   []string // glob patterns, lower case
	Service  []string
	Notify   []string // target names
	Cooldown time.Duration
	// Immediate: send as soon as the event is recorded, skipping the fresh
	// look and the group wait (for critical services). Cooldown still applies.
	Immediate bool
	// Remind: how often to tell again about a problem that is still open and
	// nobody acknowledged (decision 0173). 0 = never.
	Remind time.Duration
	// topic: made from a choice on the Alerts page (decision 0122), which
	// narrows Kinds by health item and device class.
	topic *Topic
}

// RulesFromConfig converts alerts.rules. Recovery kinds are dropped (config
// validation warned about them).
func RulesFromConfig(a config.Alerts) []Rule {
	out := make([]Rule, 0, len(a.Rules))
	for _, r := range a.Rules {
		x := Rule{Name: r.Name, Notify: r.Notify, Cooldown: r.CooldownOrDefault(), Immediate: r.Immediate, Remind: r.Remind}
		for _, k := range r.Match.Kind {
			if IsProblem(model.EventKind(k)) || IsNotice(model.EventKind(k)) {
				x.Kinds = append(x.Kinds, k)
			}
		}
		for _, p := range r.Match.Device {
			x.Device = append(x.Device, strings.ToLower(p))
		}
		for _, p := range r.Match.Service {
			x.Service = append(x.Service, strings.ToLower(p))
		}
		out = append(out, x)
	}
	return out
}

// IsProblem: the kind opens an incident that gets a recovery message.
func IsProblem(k model.EventKind) bool { return slices.Contains(config.AlertProblemKinds, string(k)) }

// IsNotice: the kind is told at once, without looking for a root cause; only a warning (IsWarning) has an end.
func IsNotice(k model.EventKind) bool { return slices.Contains(config.AlertNoticeKinds, string(k)) }

func globAny(pats, names []string) bool {
	for _, p := range pats {
		for _, n := range names {
			if ok, _ := path.Match(p, strings.ToLower(n)); ok {
				return true
			}
		}
	}
	return false
}

// Matches reports whether the rule selects the event.
func (r Rule) Matches(e model.Event, g *Graph) bool {
	if !slices.Contains(r.Kinds, string(e.Kind)) {
		return false
	}
	if r.topic != nil && !r.topic.Covers(e.Kind, SubjectOf(e), g.class(e.DeviceID)) {
		return false
	}
	if len(r.Device) > 0 {
		var names []string
		names = append(names, g.deviceNames(e.DeviceID)...)
		if v := g.svc[serviceOf(SubjectOf(e))]; e.ServiceID != "" && v != nil {
			names = append(names, g.deviceNames(v.DeviceID)...)
		}
		if l := g.links[e.LinkID]; e.LinkID != "" && l != nil {
			names = append(names, g.deviceNames(l.A.DeviceID)...)
			names = append(names, g.deviceNames(l.B.DeviceID)...)
		}
		if !globAny(r.Device, names) {
			return false
		}
	}
	if len(r.Service) > 0 {
		if e.ServiceID == "" {
			return false
		}
		names := []string{e.ServiceID}
		if v := g.svc[serviceOf(SubjectOf(e))]; v != nil {
			names = append(names, v.Name)
		}
		if !globAny(r.Service, names) {
			return false
		}
	}
	return true
}
