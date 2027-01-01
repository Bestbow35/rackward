package health

import (
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

func rules() Rules {
	return config.Health{StorageWarn: 85, StorageDegraded: 95, LifeLeftWarn: 10,
		ScrubMaxAge: 35 * 24 * time.Hour, BackupMaxAge: 8 * 24 * time.Hour}
}

func f(v float64) *float64 { return &v }

func TestGrade(t *testing.T) {
	now := time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)
	old := now.Add(-40 * 24 * time.Hour)
	recent := now.Add(-2 * 24 * time.Hour)
	zero := time.Time{}
	for _, tc := range []struct {
		name string
		in   model.Health
		want model.HealthStatus
		why  string
	}{
		{"ok stays ok", model.Health{Kind: model.HealthStorage, Status: model.HealthOK, UsedPct: f(40)}, model.HealthOK, ""},
		{"nearly full", model.Health{Kind: model.HealthStorage, Status: model.HealthOK, UsedPct: f(88.25)}, model.HealthWarning, "88.2% full"},
		{"full", model.Health{Kind: model.HealthStorage, Status: model.HealthOK, UsedPct: f(97)}, model.HealthDegraded, "97% full"},
		{"source verdict kept", model.Health{Kind: model.HealthPool, Status: model.HealthDegraded, Reasons: []string{"DEGRADED"}, UsedPct: f(10)}, model.HealthDegraded, "DEGRADED"},
		{"worn SSD", model.Health{Kind: model.HealthDisk, Status: model.HealthOK, LifeLeftPct: f(8)}, model.HealthWarning, "8% endurance left"},
		{"scrub overdue", model.Health{Kind: model.HealthPool, Status: model.HealthOK, LastScrub: &old}, model.HealthWarning, "last scrub 40 days ago"},
		{"scrub recent", model.Health{Kind: model.HealthPool, Status: model.HealthOK, LastScrub: &recent}, model.HealthOK, ""},
		{"backup stale", model.Health{Kind: model.HealthBackup, Status: model.HealthOK, LastSuccess: &old}, model.HealthWarning, "last good backup 40 days ago"},
		{"backup never", model.Health{Kind: model.HealthBackup, Status: model.HealthOK, LastSuccess: &zero}, model.HealthWarning, "no successful backup on record"},
		{"no verdict", model.Health{Kind: model.HealthDisk}, model.HealthUnknown, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := tc.in
			Grade([]model.Health{h}, rules(), now) // copies: must not matter
			items := []model.Health{h}
			Grade(items, rules(), now)
			Grade(items, rules(), now) // idempotent
			got := items[0]
			if got.Status != tc.want {
				t.Fatalf("status %s, want %s (reasons %v)", got.Status, tc.want, got.Reasons)
			}
			if tc.why != "" && (len(got.Reasons) == 0 || got.Reasons[len(got.Reasons)-1] != tc.why) {
				t.Fatalf("reasons %q, want last %q", got.Reasons, tc.why)
			}
			if tc.why == "" && len(got.Reasons) != len(tc.in.Reasons) {
				t.Fatalf("unexpected reasons %q", got.Reasons)
			}
		})
	}
}

func TestGradeCerts(t *testing.T) {
	now := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
	r := rules()
	r.CertWarn, r.CertDegraded = 14*24*time.Hour, 3*24*time.Hour
	cert := func(issued, expires time.Duration) model.Health {
		nb, na := now.Add(issued), now.Add(expires)
		return model.Health{Kind: model.HealthCert, Name: "app.example.com", Status: model.HealthOK, NotBefore: &nb, NotAfter: &na}
	}
	day := 24 * time.Hour
	for _, tc := range []struct {
		name string
		in   model.Health
		want model.HealthStatus
		why  string
	}{
		{"90-day cert, 60 days left", cert(-30*day, 60*day), model.HealthOK, ""},
		{"90-day cert, 10 days left", cert(-80*day, 10*day), model.HealthWarning, "certificate expires in 10 days"},
		{"90-day cert, 2 days left", cert(-88*day, 2*day), model.HealthDegraded, "certificate expires in 2 days"},
		{"expired", cert(-91*day, -1*day), model.HealthDegraded, "certificate expired 24 h ago"},
		// A 12-hour local-CA certificate renews with 4 h left: 6 h left is fine,
		// 2 h left means renewal failed (warning), 30 min is degraded.
		{"12 h cert, 6 h left", cert(-6*time.Hour, 6*time.Hour), model.HealthOK, ""},
		{"12 h cert, 2 h left", cert(-10*time.Hour, 2*time.Hour), model.HealthWarning, "certificate expires in 2 h"},
		{"12 h cert, 30 min left", cert(-690*time.Minute, 30*time.Minute), model.HealthDegraded, "certificate expires in 30 min"},
		{"unread", model.Health{Kind: model.HealthCert, Status: model.HealthUnknown}, model.HealthUnknown, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			items := []model.Health{tc.in}
			Grade(items, r, now)
			got := items[0]
			if got.Status != tc.want || (tc.why != "" && (len(got.Reasons) == 0 || got.Reasons[len(got.Reasons)-1] != tc.why)) {
				t.Errorf("got %s %v, want %s %q", got.Status, got.Reasons, tc.want, tc.why)
			}
		})
	}
	if l := Label(&model.Health{Kind: model.HealthCert, Name: "a.example.com"}); l != "certificate a.example.com" {
		t.Error(l)
	}
	if l := Label(&model.Health{Kind: model.HealthPrinter, Name: "printer"}); l != "printer" {
		t.Error(l)
	}
}
