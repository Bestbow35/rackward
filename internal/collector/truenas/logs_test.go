package truenas

import (
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

func TestParseLogs(t *testing.T) {
	raw, err := collector.ReadRaw("../../../testdata/truenas/synthetic-logs")
	if err != nil {
		t.Fatal(err)
	}
	es, err := ParseLogs(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(es) != 9 { // 7 middleware − 1 noisy method + 2 sudo + 1 smb
		t.Fatalf("%d entries, want 9: %+v", len(es), es)
	}
	by := map[string]model.LogEntry{}
	for _, e := range es {
		by[e.Key[len(e.Key)-3:]] = e
	}
	for k, want := range map[string]struct {
		cat     model.LogCategory
		action  string
		outcome string
		msg     string
	}{
		"001": {model.LogLogin, "login", model.OutcomeSuccess, "Signed in to TrueNAS with an API key (dashboard)"},
		"002": {model.LogLogin, "login", model.OutcomeSuccess, "Signed in to TrueNAS with a password"},
		"003": {model.LogLogin, "login_failed", model.OutcomeFailure, "Sign-in to TrueNAS failed: Bad username or password"},
		"004": {model.LogConfig, "config_changed", model.OutcomeSuccess, "Create user svc-backup"},
		"006": {model.LogLogin, "logout", model.OutcomeSuccess, "Signed out of TrueNAS"},
		"007": {model.LogSecurity, "config_changed", model.OutcomeFailure, "Delete dataset tank/media — refused"},
		"101": {model.LogAccess, "sudo", model.OutcomeSuccess, "Ran with sudo: zpool status tank"},
		"102": {model.LogAccess, "sudo_failed", model.OutcomeFailure, "sudo refused: /bin/bash"},
		"201": {model.LogLogin, "login", model.OutcomeSuccess, "Signed in to SMB shares"},
	} {
		e, ok := by[k]
		if !ok {
			t.Errorf("%s: missing", k)
			continue
		}
		if e.Category != want.cat || e.Action != want.action || e.Outcome != want.outcome || e.Message != want.msg {
			t.Errorf("%s: got %s/%s/%s %q, want %+v", k, e.Category, e.Action, e.Outcome, e.Message, want)
		}
	}
	if _, ok := by["005"]; ok {
		t.Error("auth.generate_token is noise and should be left out")
	}
	if e := by["003"]; e.Remote != "10.0.0.66" || e.Actor != "root" || e.Severity != model.SevWarning {
		t.Errorf("failed sign-in: %+v", e)
	}
	if e := by["101"]; e.Actor != "nas_admin" {
		t.Errorf("sudo actor: %+v", e)
	}
}
