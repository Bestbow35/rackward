package store

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
)

func TestLogsSaveQueryAndDedup(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	t0 := time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)
	entries := []model.LogEntry{
		{TS: t0, Origin: "rackward", Category: model.LogLogin, Action: "login_failed", Severity: model.SevWarning,
			Outcome: model.OutcomeFailure, Actor: "admin", Remote: "10.0.0.66", Message: "Sign-in failed: wrong password"},
		{TS: t0.Add(time.Minute), Origin: "syslog", Source: "10.0.0.7", Category: model.LogAccess, Action: "ssh_login",
			Severity: model.SevNotice, Outcome: model.OutcomeSuccess, Actor: "root", Remote: "10.0.0.50", Host: "pve-01",
			DeviceID: "dev_a", Message: "Accepted publickey for root", Attrs: map[string]any{"method": "publickey"}},
		{TS: t0.Add(2 * time.Minute), Origin: "proxmox", Source: "pve", Category: model.LogTask, Action: "task",
			Severity: model.SevInfo, Message: "Started VM 101 (running)", Key: "UPID:1"},
		{TS: t0.Add(3 * time.Minute), Origin: "rackward", Category: model.LogPort, Action: "port_down",
			Severity: model.SevNotice, Message: "Port down: sw 1", EventID: 7, Subject: "port:dev_b/1"},
	}
	saved, err := s.SaveLogs(ctx, entries)
	if err != nil || len(saved) != 4 {
		t.Fatalf("saved %d, err %v", len(saved), err)
	}
	// Same again: the keyed entry is unchanged, the event is stored once; the
	// two without a key are new entries (syslog repeats are real repeats).
	again, err := s.SaveLogs(ctx, entries)
	if err != nil || len(again) != 2 {
		t.Fatalf("resaved %d (want 2), err %v", len(again), err)
	}
	// The task finished: the keyed entry is updated in place.
	done := entries[2]
	done.Message, done.Outcome = "Started VM 101", model.OutcomeSuccess
	upd, err := s.SaveLogs(ctx, []model.LogEntry{done})
	if err != nil || len(upd) != 1 || upd[0].ID != saved[2].ID {
		t.Fatalf("update: %+v err %v", upd, err)
	}
	all, err := s.Logs(ctx, LogQuery{})
	if err != nil || len(all) != 6 {
		t.Fatalf("all: %d %v", len(all), err)
	}
	if all[0].Action != "port_down" || all[len(all)-1].Action != "login_failed" {
		t.Errorf("not newest first: %s … %s", all[0].Action, all[len(all)-1].Action)
	}
	got, _ := s.LogEntry(ctx, saved[2].ID)
	if got.Message != "Started VM 101" || got.Outcome != model.OutcomeSuccess {
		t.Errorf("task not updated: %+v", got)
	}
	if got, _ := s.LogEntry(ctx, saved[1].ID); got.Attrs["method"] != "publickey" || got.DeviceID != "dev_a" || got.Host != "pve-01" {
		t.Errorf("round trip: %+v", got)
	}

	for name, c := range map[string]struct {
		q    LogQuery
		want int
	}{
		"category":         {LogQuery{Categories: []string{"login", "access"}}, 4},
		"min severity":     {LogQuery{MinSeverity: model.SevWarning.Rank()}, 2},
		"failures":         {LogQuery{Outcome: model.OutcomeFailure}, 2},
		"device":           {LogQuery{DeviceID: "dev_a"}, 2},
		"text any field":   {LogQuery{Text: "10.0.0.50"}, 2},
		"text two words":   {LogQuery{Text: "accepted ROOT"}, 2},
		"text no match":    {LogQuery{Text: "accepted nobody"}, 0},
		"text is literal":  {LogQuery{Text: "%"}, 0},
		"time range":       {LogQuery{From: t0.Add(time.Minute), To: t0.Add(3 * time.Minute)}, 3},
		"origin":           {LogQuery{Origins: []string{"proxmox"}}, 1},
		"actor and remote": {LogQuery{Actor: "admin", Remote: "10.0.0.66"}, 2},
	} {
		es, err := s.Logs(ctx, c.q)
		if err != nil || len(es) != c.want {
			t.Errorf("%s: %d entries (want %d), err %v", name, len(es), c.want, err)
		}
	}

	// Paging with a cursor visits every entry once.
	seen := map[int64]bool{}
	q := LogQuery{Limit: 2}
	for range 5 {
		page, err := s.Logs(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range page {
			if seen[e.ID] {
				t.Fatalf("entry %d twice", e.ID)
			}
			seen[e.ID] = true
		}
		if len(page) < 2 {
			break
		}
		last := page[len(page)-1]
		q.Before = &LogCursor{TS: last.TS, ID: last.ID}
	}
	if len(seen) != 6 {
		t.Errorf("paging saw %d of 6", len(seen))
	}

	if n, _ := s.LastMirroredEvent(ctx); n != 7 {
		t.Errorf("last mirrored event = %d", n)
	}
	if ts, _ := s.LatestLog(ctx, "proxmox", "pve"); !ts.Equal(t0.Add(2 * time.Minute)) {
		t.Errorf("latest = %v", ts)
	}
	if n, _ := s.CountLogs(ctx, "port:dev_b/1", []string{"port_down", "port_up"}, t0); n != 1 {
		t.Errorf("count = %d", n)
	}
	snd, err := s.LogSenders(ctx, t0.Add(-time.Hour))
	if err != nil || len(snd) != 1 || snd[0].Addr != "10.0.0.7" || snd[0].Count != 2 || snd[0].DeviceID != "dev_a" {
		t.Errorf("senders: %+v %v", snd, err)
	}
}

func TestLogSummaryAndPrune(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	t0 := time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)
	var es []model.LogEntry
	for i, sev := range []model.Severity{model.SevInfo, model.SevWarning, model.SevError, model.SevInfo, model.SevCritical} {
		e := model.LogEntry{TS: t0.Add(time.Duration(i) * 10 * time.Minute), Origin: "syslog", Category: model.LogAccess,
			Severity: sev, Message: "m"}
		if sev == model.SevWarning || sev == model.SevError {
			e.Outcome, e.Remote = model.OutcomeFailure, "10.0.0.66"
		}
		es = append(es, e)
	}
	es = append(es, model.LogEntry{TS: t0, Origin: "rackward", Category: model.LogConfig, Severity: model.SevInfo, Message: "c"})
	if _, err := s.SaveLogs(ctx, es); err != nil {
		t.Fatal(err)
	}
	sum, err := s.LogSummary(ctx, LogQuery{From: t0, To: t0.Add(time.Hour), Categories: []string{"access"}}, 15*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Total != 5 || sum.Categories["access"] != 5 || sum.Categories["config"] != 1 || sum.Failures != 2 {
		t.Errorf("summary: %+v", sum)
	}
	if len(sum.FailedLogins) != 1 || sum.FailedLogins[0] != (Count{"10.0.0.66", 2}) {
		t.Errorf("failed logins: %+v", sum.FailedLogins)
	}
	if len(sum.Buckets) != 4 || sum.BucketSec != 900 {
		t.Fatalf("buckets: %+v", sum.Buckets)
	}
	// 10:00 info, 10:10 warning | 10:20 error | 10:30 info, 10:40 critical | —
	want := []LogBucket{{t0, 1, 1, 0}, {t0.Add(15 * time.Minute), 0, 0, 1}, {t0.Add(30 * time.Minute), 1, 0, 1}, {t0.Add(45 * time.Minute), 0, 0, 0}}
	for i, b := range sum.Buckets {
		if !b.Start.Equal(want[i].Start) || b.Info != want[i].Info || b.Warning != want[i].Warning || b.Error != want[i].Error {
			t.Errorf("bucket %d: %+v want %+v", i, b, want[i])
		}
	}
	n, err := s.PruneLogs(ctx, t0.Add(5*time.Minute), 2)
	if err != nil {
		t.Fatal(err)
	}
	left, _ := s.Logs(ctx, LogQuery{})
	if n != 4 || len(left) != 2 || left[0].Severity != model.SevCritical {
		t.Errorf("pruned %d, left %+v", n, left)
	}
}

// Rackward's own records and received messages are capped apart: however much
// a sender floods, the sign-ins stay (decision 0131).
func TestPruneLogsKeepsOwnRecords(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	t0 := time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)
	es := []model.LogEntry{{TS: t0, Origin: model.OriginRackward, Category: model.LogLogin, Severity: model.SevWarning, Message: "Sign-in failed"}}
	for i := range 20 {
		es = append(es, model.LogEntry{TS: t0.Add(time.Duration(i+1) * time.Second), Origin: model.OriginSyslog, Category: model.LogSystem,
			Severity: model.SevInfo, Message: "junk"})
	}
	if _, err := s.SaveLogs(ctx, es); err != nil {
		t.Fatal(err)
	}
	n, err := s.PruneLogs(ctx, t0.Add(-time.Hour), 5)
	left, _ := s.Logs(ctx, LogQuery{})
	if err != nil || n != 15 || len(left) != 6 || left[5].Message != "Sign-in failed" {
		t.Errorf("pruned %d (%v), %d left", n, err, len(left))
	}
}

func TestLogSummaryRecurring(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	t0 := time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)
	var es []model.LogEntry
	for i := range 5 {
		for _, dev := range []string{"dev_a", "dev_b"} {
			es = append(es, model.LogEntry{TS: t0.Add(time.Duration(i) * time.Minute), Origin: "syslog", Category: model.LogService,
				Action: "unit_failed", Severity: model.SevWarning, App: "systemd", Subject: "x.service", DeviceID: dev,
				Message: "x.service: Failed with result 'exit-code'."})
		}
	}
	for i := range 4 { // SSH failures from one address: a new port each time, still one group
		es = append(es, model.LogEntry{TS: t0, Origin: "syslog", Category: model.LogAccess, Action: "ssh_failed", Severity: model.SevWarning,
			Actor: "root", Remote: "10.0.0.66", DeviceID: "dev_a", Message: "Failed password for root from 10.0.0.66 port " + strconv.Itoa(40000+i)})
	}
	es = append(es, model.LogEntry{TS: t0, Origin: "syslog", Category: model.LogSystem, Severity: model.SevError, Host: "cam-01",
		Message: "once"}, model.LogEntry{TS: t0, Origin: "syslog", Category: model.LogSystem, Severity: model.SevInfo, Message: "info"})
	if _, err := s.SaveLogs(ctx, es); err != nil {
		t.Fatal(err)
	}
	sum, err := s.LogSummary(ctx, LogQuery{From: t0, To: t0.Add(time.Hour)}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(sum.Recurring) != 2 || sum.Recurring[1].N != 4 || sum.Recurring[1].Action != "ssh_failed" {
		t.Fatalf("recurring: %+v", sum.Recurring)
	}
	r := sum.Recurring[0]
	if r.N != 10 || len(r.DeviceIDs) != 2 || r.Subject != "x.service" || !r.Last.Equal(t0.Add(4*time.Minute)) {
		t.Errorf("recurring: %+v", r)
	}
}
