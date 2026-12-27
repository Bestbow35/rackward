package backupapps

import (
	"context"
	"crypto/md5" //nolint:gosec // UrBackup's own login hash, not ours to choose
	"crypto/pbkdf2"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strconv"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

// FileUrBackup is UrBackup's raw file.
const FileUrBackup = "status.json"

// MaxUrBackupRounds: UrBackup itself uses 10,000. It is the server's number
// and our processor (decision 0131).
const MaxUrBackupRounds = 1_000_000

// UrBackupStatus is /x?a=status: one entry per computer.
type UrBackupStatus struct {
	Status []struct {
		Name          string `json:"name" scrub:"host"`
		LastBackup    any    `json:"lastbackup"` // Unix seconds, 0 = never; "-" for a computer it turned away
		LastImage     any    `json:"lastbackup_image"`
		FileOK        bool   `json:"file_ok"` // recent enough for UrBackup's own schedule
		ImageOK       bool   `json:"image_ok"`
		Issues        int    `json:"last_filebackup_issues,omitempty"`
		NoPaths       bool   `json:"no_backup_paths,omitempty"`
		FileOff       bool   `json:"file_disabled,omitempty"`
		ImageOff      bool   `json:"image_disabled,omitempty"`
		ImageCant     bool   `json:"image_not_supported,omitempty"`
		DeletePending any    `json:"delete_pending,omitempty"`
		Rejected      bool   `json:"rejected,omitempty"`
	} `json:"status"`
	NoImages bool `json:"no_images,omitempty"`
	NoFiles  bool `json:"no_file_backups,omitempty"`
	Error    int  `json:"error,omitempty"`
}

// NewUrBackup builds a collector for an UrBackup server. Its API names the
// call in the query and takes a form: salt, login and status may leave.
func NewUrBackup(c config.BackupApp, log *slog.Logger) (*Collector, error) {
	x, err := newCollector(KindUrBackup, c, log, httpx.Options{
		AllowForm: []string{"POST /x?a=salt username ses", "POST /x?a=login username password ses", "POST /x?a=status ses"}})
	if err != nil {
		return nil, err
	}
	x.fetch, x.parse = fetchUrBackup, ParseUrBackup
	return x, nil
}

// UrBackupHash is UrBackup's web login answer: md5(rnd + pbkdf2?(md5(salt + password))).
func UrBackupHash(salt, rnd, password string, rounds int) (string, error) {
	sum := md5.Sum([]byte(salt + password)) //nolint:gosec // see above
	pw := hex.EncodeToString(sum[:])
	if rounds > 0 {
		k, err := pbkdf2.Key(sha256.New, string(sum[:]), []byte(salt), rounds, 32)
		if err != nil {
			return "", err
		}
		pw = hex.EncodeToString(k)
	}
	out := md5.Sum([]byte(rnd + pw)) //nolint:gosec // see above
	return hex.EncodeToString(out[:]), nil
}

func fetchUrBackup(ctx context.Context, c *Collector) (collector.Raw, error) {
	ses := ""
	call := func(action string, form url.Values, into any) ([]byte, error) {
		if ses != "" {
			form.Set("ses", ses)
		}
		b, err := c.do(ctx, "POST", "/x?a="+action, "application/x-www-form-urlencoded", form.Encode(), nil)
		if err == nil && into != nil {
			if json.Unmarshal(b, into) != nil {
				err = errors.New("not the answer expected; is this UrBackup's address (port 55414)?")
			}
		}
		return b, err
	}
	var in struct {
		Success bool   `json:"success"`
		Session string `json:"session"`
	}
	form := url.Values{}
	if c.user != "" {
		var s struct {
			Salt   *string `json:"salt"`
			Rnd    string  `json:"rnd"`
			Rounds int     `json:"pbkdf2_rounds"`
			Ses    string  `json:"ses"`
		}
		if _, err := call("salt", url.Values{"username": {c.user}}, &s); err != nil {
			return nil, err
		}
		ses = s.Ses
		if s.Salt == nil {
			return nil, errors.New("UrBackup doesn't know that user")
		}
		if s.Rounds > MaxUrBackupRounds {
			return nil, errors.New("UrBackup asked for an impossible login calculation: is that address really UrBackup?")
		}
		h, err := UrBackupHash(*s.Salt, s.Rnd, c.pass, s.Rounds)
		if err != nil {
			return nil, err
		}
		form = url.Values{"username": {c.user}, "password": {h}}
	}
	if _, err := call("login", form, &in); err != nil {
		return nil, err
	}
	if !in.Success {
		if c.user == "" {
			return nil, errors.New("UrBackup wants a login: set a username and password")
		}
		return nil, errLogin
	}
	if in.Session != "" {
		ses = in.Session
	}
	b, err := call("status", url.Values{}, nil)
	if err != nil {
		return nil, err
	}
	b, err = keep[UrBackupStatus](FileUrBackup, b, nil)
	return collector.Raw{FileUrBackup: b}, err
}

func unixAny(v any) *time.Time {
	var n int64
	switch x := v.(type) {
	case float64:
		n = int64(x)
	case string:
		n, _ = strconv.ParseInt(x, 10, 64)
	}
	if n <= 0 {
		return nil
	}
	return utc(time.Unix(n, 0))
}

// ParseUrBackup turns the computers into a report: one job for a computer's
// files and one for its images.
func ParseUrBackup(name string, raw collector.Raw) (*collector.Snapshot, error) {
	return report(name, KindUrBackup, raw, FileUrBackup, func(info *model.BackupInfo, b []byte) error {
		var in UrBackupStatus
		if err := json.Unmarshal(b, &in); err != nil {
			return err
		}
		if in.Error != 0 {
			return errors.New("the user may not see the status: give it the right for it in UrBackup (Settings, Users)")
		}
		for _, s := range in.Status {
			if s.Rejected || fmt.Sprint(s.DeletePending) == "1" {
				continue
			}
			job := func(what string, last *time.Time, recent, on bool) model.BackupJob {
				j := model.BackupJob{ID: what + "/" + s.Name, Name: s.Name + ": " + what, Type: model.JobBackup, Enabled: on, LastRun: last, LastSuccess: last}
				if last != nil {
					j.LastStatus = model.BackupOK
					if on && !recent {
						j.LastStatus, j.LastError = model.BackupWarning, "older than UrBackup's own schedule allows"
					}
				}
				return j
			}
			if !in.NoFiles {
				j := job("files", unixAny(s.LastBackup), s.FileOK, !s.FileOff)
				switch {
				case !j.Enabled:
				case s.NoPaths:
					j.LastStatus, j.LastError = model.BackupWarning, "no folders to back up are set for it"
				case s.Issues == 1:
					j.LastStatus, j.LastError = model.BackupWarning, "1 file could not be backed up"
				case s.Issues > 1:
					j.LastStatus, j.LastError = model.BackupWarning, fmt.Sprintf("%d files could not be backed up", s.Issues)
				}
				add(info, j, model.BackupCopy{Target: "host/" + s.Name, Name: j.Name}, j.Enabled)
			}
			// Images only where one was made: on many computers nobody wants them.
			if img := unixAny(s.LastImage); img != nil && !in.NoImages && !s.ImageCant {
				j := job("image", img, s.ImageOK, !s.ImageOff)
				add(info, j, model.BackupCopy{Target: "path/" + s.Name + " (image)", Name: j.Name}, j.Enabled)
			}
		}
		return nil
	})
}
