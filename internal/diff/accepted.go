package diff

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
)

// AcceptedHealth is the user's word that a health item is fine as it is (decision 0190): how bad it was, and why, then.
type AcceptedHealth struct {
	Status  model.HealthStatus
	Reasons []string
	Note    string
	By      string // the account ("" = none, or no login)
	At      time.Time
}

// CanAccept: backups have an ignore of their own (decision 0135), and a UPS on battery is never meant to be.
func CanAccept(k model.HealthKind) bool {
	return k != model.HealthBackup && k != model.HealthUPS && k != model.HealthBattery
}

var (
	reasonNumber = regexp.MustCompile(`\d+(?:[.,]\d+)?`)
	reasonTime   = regexp.MustCompile(`\b(?:second|minute|hour|day|week|month|year)s?\b`)
)

// sameReason is a reason without what changes from read to read: "87% full" and "88% full" are one.
func sameReason(r string) string {
	return strings.TrimSpace(reasonTime.ReplaceAllString(reasonNumber.ReplaceAllString(strings.ToLower(r), "#"), "time"))
}

// Covers: the item is no worse than what was accepted, and for no other reason.
func (a AcceptedHealth) Covers(status model.HealthStatus, reasons []string) bool {
	if status.Rank() > a.Status.Rank() {
		return false
	}
	return !slices.ContainsFunc(reasons, func(r string) bool {
		return !slices.ContainsFunc(a.Reasons, func(x string) bool { return sameReason(x) == sameReason(r) })
	})
}

// Real is the status its source and the limits give it, whatever the user said about it.
func (h *HealthItem) Real() model.HealthStatus { return cmp.Or(h.Was, h.Status) }

// accept applies the user's word: an item in trouble that it covers counts as ok, and Was keeps what it is.
func (h *HealthItem) accept(words map[string]AcceptedHealth) {
	h.Status, h.Was = h.Real(), ""
	if h.Status != model.HealthWarning && h.Status != model.HealthDegraded {
		return
	}
	if a, ok := words[HealthSubject(h.DeviceID, &h.Health)]; ok && a.Covers(h.Status, h.Reasons) {
		h.Status, h.Was = model.HealthOK, h.Status
	}
}

// AcceptHealth applies the user's words to every item. The store calls it on what it loads, so a word counts at once.
func (s *State) AcceptHealth() {
	for i := range s.Health {
		s.Health[i].accept(s.AcceptedHealth)
	}
}
