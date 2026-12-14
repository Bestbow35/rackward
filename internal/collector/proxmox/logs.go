package proxmox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/logs/logparse"
	"github.com/Bestbow35/rackward/internal/model"
)

// Logs (decision 0021): the cluster's task list (PVEAuditor can read it:
// who started, stopped, backed up or opened a console or shell on what) and,
// when the token also has Sys.Syslog, each node's journal (SSH logins, sudo,
// failed web logins, NIC link changes).

// Raw log files.
const (
	FileTasksLog = "logs/cluster-tasks.json"
	fileMissing  = "_missing.txt"
)

// JournalFile is the raw file for a node's journal lines.
func JournalFile(node string) string { return path.Join("logs", "nodes", node, "journal.json") }

// TaskLog is /cluster/tasks.
type TaskLog = envelope[[]wireTaskLog]

type wireTaskLog struct {
	UPID      string `json:"upid" scrub:"label"`
	Node      string `json:"node" scrub:"name"`
	Type      string `json:"type"`
	ID        string `json:"id,omitempty"`
	User      string `json:"user" scrub:"name"`
	Status    string `json:"status,omitempty"`
	StartTime int64  `json:"starttime"`
	EndTime   int64  `json:"endtime,omitempty"`
}

// Journal is /nodes/<node>/journal: plain lines.
type Journal = envelope[[]string]

// journalLines: how far a first read without a start time goes back.
const journalLines = 1000

// FetchLogs implements collector.LogReader.
func (c *Collector) FetchLogs(ctx context.Context, since time.Time) (collector.Raw, error) {
	raw := collector.Raw{}
	b, err := c.get(ctx, "/cluster/tasks")
	if err != nil {
		return nil, err
	}
	raw[FileTasksLog] = b
	nb, err := c.get(ctx, "/nodes")
	if err != nil {
		return nil, err
	}
	raw[FileNodes] = nb
	var nodes Nodes
	if err := json.Unmarshal(nb, &nodes); err != nil {
		return nil, fmt.Errorf("proxmox %s: %w", FileNodes, err)
	}
	var missing []string
	for _, n := range nodes.Data {
		if n.Status != "online" {
			continue
		}
		// The node's timezone: journal times are local and carry no zone.
		if tb, err := c.get(ctx, "/nodes/"+url.PathEscape(n.Node)+"/time"); err == nil {
			raw[TimeFile(n.Node)] = tb
		}
		// since and lastentries together make PVE 9.2 answer with an empty body:
		// a first read takes the last journalLines lines, later ones everything since.
		q := url.Values{}
		if since.IsZero() {
			q.Set("lastentries", strconv.Itoa(journalLines))
		} else {
			q.Set("since", strconv.FormatInt(since.Unix(), 10))
		}
		b, err := c.getSlow(ctx, "/nodes/"+url.PathEscape(n.Node)+"/journal?"+q.Encode())
		var se *httpx.StatusError
		if errors.As(err, &se) && (se.Code == http.StatusForbidden || se.Code == http.StatusUnauthorized) {
			missing = append(missing, "journal of "+n.Node+": the token needs Sys.Syslog on /nodes (SSH logins, sudo, link changes)")
			continue
		}
		if err != nil {
			if ctx.Err() != nil {
				return nil, err
			}
			missing = append(missing, "journal of "+n.Node+": "+err.Error())
			continue
		}
		raw[JournalFile(n.Node)] = b
	}
	if len(missing) > 0 {
		raw[fileMissing] = []byte(strings.Join(missing, "\n") + "\n")
	}
	return raw, nil
}

// ParseLogs implements collector.LogReader.
func (c *Collector) ParseLogs(raw collector.Raw) ([]model.LogEntry, error) {
	return ParseLogs(raw, time.Now())
}

// ParseLogs turns the task list and journals into entries. now dates
// journal lines, which have no year.
func ParseLogs(raw collector.Raw, now time.Time) ([]model.LogEntry, error) {
	var out []model.LogEntry
	if b, ok := raw[FileTasksLog]; ok {
		var tl TaskLog
		if err := json.Unmarshal(b, &tl); err != nil {
			return nil, fmt.Errorf("proxmox %s: %w", FileTasksLog, err)
		}
		for _, t := range tl.Data {
			if t.UPID == "" || t.StartTime == 0 {
				continue
			}
			out = append(out, taskEntry(t))
		}
	}
	for _, f := range raw.Files() {
		node, ok := strings.CutPrefix(f, "logs/nodes/")
		if !ok || !strings.HasSuffix(node, "/journal.json") {
			continue
		}
		node = strings.TrimSuffix(node, "/journal.json")
		if len(strings.TrimSpace(string(raw[f]))) == 0 {
			continue // nothing new
		}
		var j Journal
		if err := json.Unmarshal(raw[f], &j); err != nil {
			return nil, fmt.Errorf("proxmox %s: %w", f, err)
		}
		loc := journalLocation(raw, node, j.Data, now)
		for _, line := range j.Data {
			if e, ok := journalEntry(node, line, now, loc); ok {
				out = append(out, e)
			}
		}
	}
	return out, nil
}

// taskVerbs: what a task type did, and whether it is about a VM (qm*) or a
// container (vz*). Types not listed show as "Task <type>".
var taskVerbs = map[string]string{
	"qmstart": "Started VM", "vzstart": "Started container", "qmstop": "Stopped VM", "vzstop": "Stopped container",
	"qmshutdown": "Shut down VM", "vzshutdown": "Shut down container", "qmreboot": "Rebooted VM", "vzreboot": "Rebooted container",
	"qmreset": "Reset VM", "qmsuspend": "Suspended VM", "vzsuspend": "Suspended container", "qmresume": "Resumed VM",
	"vzresume": "Resumed container", "qmigrate": "Migrated VM", "vzmigrate": "Migrated container", "qmclone": "Cloned VM",
	"vzclone": "Cloned container", "qmcreate": "Created VM", "vzcreate": "Created container", "qmdestroy": "Destroyed VM",
	"vzdestroy": "Destroyed container", "qmsnapshot": "Took a snapshot of VM", "vzsnapshot": "Took a snapshot of container",
	"qmrollback": "Rolled back VM", "vzrollback": "Rolled back container", "qmdelsnapshot": "Deleted a snapshot of VM",
	"vzdelsnapshot": "Deleted a snapshot of container", "qmconfig": "Changed the settings of VM", "vzdump": "Backed up",
	"qmrestore": "Restored VM", "vzrestore": "Restored container", "startall": "Started all guests", "stopall": "Stopped all guests",
	"aptupdate": "Updated the package lists", "srvreload": "Reloaded service", "srvrestart": "Restarted service",
	"srvstart": "Started service", "srvstop": "Stopped service", "download": "Downloaded", "imgcopy": "Copied a disk image",
	"move_volume": "Moved a disk", "qmmove": "Moved a disk of VM", "resize": "Resized a disk", "push_file": "Copied a file into",
	"pull_file": "Copied a file out of", "zfscreate": "Created a ZFS pool", "dircreate": "Created a directory storage",
	"lvmcreate": "Created an LVM storage", "ceph": "Ceph task", "acmerenew": "Renewed the certificate",
}

func taskEntry(t wireTaskLog) model.LogEntry {
	e := model.LogEntry{TS: time.Unix(t.StartTime, 0).UTC(), Category: model.LogTask, Action: "task", Severity: model.SevInfo,
		Host: t.Node, App: "pve", Actor: t.User, Subject: t.ID, Key: t.UPID,
		Attrs: map[string]any{"type": t.Type, "upid": t.UPID}}
	if _, err := strconv.Atoi(t.ID); err == nil {
		e.GuestID = t.ID
	}
	var what string
	switch t.Type {
	case "vncshell", "termproxy", "spiceshell":
		if t.ID == "" || e.GuestID == "" {
			e.Category, e.Action, e.Severity = model.LogAccess, "shell", model.SevNotice
			what = "Opened a shell on " + t.Node + " in the web UI"
			break
		}
		fallthrough
	case "vncproxy", "spiceproxy":
		e.Category, e.Action, e.Severity = model.LogAccess, "console", model.SevNotice
		what = "Opened the console of guest " + t.ID
	default:
		if v, ok := taskVerbs[t.Type]; ok {
			what = v
			if t.ID != "" {
				what += " " + t.ID
			}
		} else {
			what = "Task " + t.Type
			if t.ID != "" {
				what += " (" + t.ID + ")"
			}
		}
		if strings.HasPrefix(t.Type, "srv") || t.Type == "aptupdate" {
			e.Category = model.LogSystem
		}
	}
	switch {
	case t.Status == "":
		what += " (running)"
	case t.Status == "OK":
		e.Outcome = model.OutcomeSuccess
	case strings.HasPrefix(t.Status, "WARNINGS"):
		e.Outcome, e.Severity = model.OutcomeSuccess, model.SevWarning
		what += " — " + strings.ToLower(t.Status)
	default:
		e.Outcome, e.Severity = model.OutcomeFailure, model.SevError
		what += " — failed: " + t.Status
	}
	if t.EndTime >= t.StartTime && t.EndTime > 0 {
		e.Attrs["duration_s"] = t.EndTime - t.StartTime
	}
	e.Message = what
	return e
}

// journalLocation is the node's timezone for its journal times: from
// /nodes/<node>/time when the token could read it, else worked out from the
// read itself (the closing cursor's t= is the last entry's time in UTC
// microseconds; the line before it is the same moment in local time), else
// this host's zone.
func journalLocation(raw collector.Raw, node string, lines []string, now time.Time) *time.Location {
	if _, ok := raw[TimeFile(node)]; ok {
		if loc := nodeLocation(raw, node); loc != time.UTC || strings.Contains(string(raw[TimeFile(node)]), "UTC") {
			return loc
		}
	}
	if len(lines) >= 2 {
		cursor, last := lines[len(lines)-1], lines[len(lines)-2]
		for _, f := range strings.Split(cursor, ";") {
			hex, ok := strings.CutPrefix(f, "t=")
			if !ok {
				continue
			}
			us, err := strconv.ParseInt(hex, 16, 64)
			if err != nil || us <= 0 {
				break
			}
			m := logparse.ParseSyslog(last, now, time.UTC)
			if m.TS.IsZero() {
				break
			}
			utc := time.UnixMicro(us).UTC().Truncate(time.Second)
			off := m.TS.Sub(utc).Round(15 * time.Minute)
			if off.Abs() <= 14*time.Hour {
				return time.FixedZone("node", int(off/time.Second))
			}
		}
	}
	return time.Local
}

// journalEntry reads one journal line ("Nov 22 11:15:14 <host> <app>[pid]: text"
// in the node's timezone; the first and last lines of a read are cursors).
// Only lines the classifier knows are kept: a node logs ~50,000 lines a day,
// nearly all of them routine (pvestatd, cron, timers).
func journalEntry(node, line string, now time.Time, loc *time.Location) (model.LogEntry, bool) {
	if !strings.Contains(line, ": ") || strings.HasPrefix(line, "-- ") {
		return model.LogEntry{}, false
	}
	m := logparse.ParseSyslog(line, now, loc)
	if m.TS.IsZero() || m.Text == "" {
		return model.LogEntry{}, false
	}
	e := model.LogEntry{TS: m.TS.UTC(), Severity: model.SevInfo, Host: first(m.Host, node), App: m.App, Message: m.Text}
	logparse.Classify(m.App, m.Text).Apply(&e)
	switch {
	case e.Severity == model.SevDebug, e.Category == model.LogTask: // tasks come from the task list
		return model.LogEntry{}, false
	case e.Category == model.LogSystem && (e.Action == "" || e.Action == "kernel"):
		return model.LogEntry{}, false // routine
	}
	e.Key = "j:" + strconv.FormatInt(m.TS.UnixMicro(), 36) + ":" + shortHash(line)
	return e, true
}

func first(xs ...string) string {
	for _, x := range xs {
		if x != "" {
			return x
		}
	}
	return ""
}

func shortHash(s string) string {
	var h uint64 = 14695981039346656037 // FNV-1a
	for i := 0; i < len(s); i++ {
		h ^= uint64(s[i])
		h *= 1099511628211
	}
	return strconv.FormatUint(h, 36)
}
