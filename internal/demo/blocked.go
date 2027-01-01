package demo

import (
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// buildBlocked is a CrowdSec on web-01 (decision 0211): strangers it keeps
// out, and a phone that typed a wrong password too often.
func buildBlocked(s *collector.Snapshot, st state, _ bool) {
	s.Devices = append(s.Devices, model.Device{Key: "server", Kind: model.KindOther, Name: "crowdsec", MgmtIP: "10.10.1.56", Observed: true,
		Status: model.StatusUp})
	at := st.at.UTC()
	in := func(d time.Duration) time.Time { return at.Add(d).Truncate(time.Minute) }
	s.Blockers = []model.Blocker{{DeviceKey: "server", Kind: Kind, Source: s.Collector, Read: at, Total: 6,
		Blocked: []model.Blocked{
			{ID: 121, Scope: model.BlockIP, Value: "198.51.100.23", Type: "ban", Scenario: "crowdsecurity/http-probing", Until: in(3*time.Hour + 52*time.Minute)},
			{ID: 120, Scope: model.BlockIP, Value: "203.0.113.77", Type: "ban", Scenario: "crowdsecurity/ssh-bf", Until: in(3*time.Hour + 31*time.Minute)},
			{ID: 119, Scope: model.BlockIP, Value: "2001:db8:bad::5", Type: "captcha", Scenario: "crowdsecurity/http-crawl-non_statics", Until: in(3*time.Hour + 20*time.Minute)},
			{ID: 117, Scope: model.BlockIP, Value: "198.51.100.140", Type: "ban", Scenario: "crowdsecurity/ssh-bf", Until: in(2*time.Hour + 5*time.Minute)},
			{ID: 104, Scope: model.BlockRange, Value: "192.0.2.0/24", Type: "ban", ByHand: true, Until: in(19 * 24 * time.Hour)},
			{ID: 98, Scope: model.BlockIP, Value: "203.0.113.201", Type: "ban", Scenario: "crowdsecurity/http-cve-2021-41773", Until: in(40 * time.Minute)},
		},
		Causes: []model.BlockCount{{Scenario: "crowdsecurity/ssh-bf", Count: 2}, {Scenario: "", Count: 1}, {Scenario: "crowdsecurity/http-crawl-non_statics", Count: 1},
			{Scenario: "crowdsecurity/http-cve-2021-41773", Count: 1}, {Scenario: "crowdsecurity/http-probing", Count: 1}},
		Lists: &model.BlockLists{Read: at, Total: 15240, From: []model.BlockCount{{Scenario: "CAPI", Count: 15000}, {Scenario: "firehol_cruzit_web_attacks", Count: 240}}},
	}}
	if st.phoneBlocked {
		b := &s.Blockers[0]
		b.Total++
		b.Blocked = append([]model.Blocked{{ID: 118, Scope: model.BlockIP, Value: "10.10.20.71", Type: "ban", Scenario: "crowdsecurity/http-generic-bf", Until: in(3*time.Hour + 10*time.Minute)}}, b.Blocked...)
		b.Causes = append(b.Causes, model.BlockCount{Scenario: "crowdsecurity/http-generic-bf", Count: 1})
	}
}
