package actions

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/config"
)

// qbitApp pauses and resumes one qBittorrent's downloads.
type qbitApp struct {
	c          *client
	user, pass string
}

func newQbit(e config.ActionQBittorrent, log *slog.Logger) (*qbitApp, error) {
	c, err := newClient(clientOptions{target: e.ActionTarget, label: "qbittorrent", log: log, rules: []rule{
		allow(http.MethodPost, `/api/v2/auth/(login|logout)`),
		// stop / start since qBittorrent 5.0, pause / resume before.
		allow(http.MethodPost, `/api/v2/torrents/(stop|start|pause|resume)`),
	}})
	if err != nil {
		return nil, err
	}
	return &qbitApp{c: c, user: e.Username, pass: e.Password}, nil
}

func (r *Runner) offerDownloads(name string, inv Inventory) []Action {
	q := r.qbit[name]
	if q == nil || !slices.Contains(inv.Downloaders, name) {
		return nil
	}
	mk := func(verb, label, detail string) Action {
		return Action{Kind: config.ActionKindDownloadPause, Verb: verb, Label: label, Target: name, Via: "qBittorrent " + name,
			Detail: detail, run: func(ctx context.Context) (Result, error) { return q.all(ctx, verb) }}
	}
	return []Action{
		mk(VerbPause, "Pause all downloads", "Every torrent in qBittorrent is paused, uploads too, until resumed."),
		mk(VerbResume, "Resume all downloads", "Every torrent in qBittorrent is resumed, ones paused before this too."),
	}
}

// all logs in and pauses or resumes every torrent.
func (q *qbitApp) all(ctx context.Context, verb string) (Result, error) {
	c, err := q.c.session()
	if err != nil {
		return Result{}, err
	}
	// qBittorrent's CSRF check wants the request to come from its own pages.
	hdr := map[string]string{"Referer": c.base.String()}
	form := func(path string, v url.Values) ([]byte, error) {
		b, _, err := c.do(ctx, request{method: http.MethodPost, path: path, body: v.Encode(),
			contentType: "application/x-www-form-urlencoded", header: hdr})
		return b, err
	}
	b, err := form("/api/v2/auth/login", url.Values{"username": {q.user}, "password": {q.pass}})
	if err != nil {
		if statusIs(err, http.StatusUnauthorized) || statusIs(err, http.StatusForbidden) {
			return Result{}, errors.New("qBittorrent refused the login (wrong password, or it banned this address after failures)")
		}
		return Result{}, err
	}
	if strings.TrimSpace(string(b)) == "Fails." {
		return Result{}, errors.New("qBittorrent refused the login: check the action's username and password")
	}
	defer func() {
		lctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_, _, _ = c.do(lctx, request{method: http.MethodPost, path: "/api/v2/auth/logout", header: hdr})
	}()
	cmd, older := "stop", "pause"
	if verb == VerbResume {
		cmd, older = "start", "resume"
	}
	all := url.Values{"hashes": {"all"}}
	_, err = form("/api/v2/torrents/"+cmd, all)
	if statusIs(err, http.StatusNotFound) {
		_, err = form("/api/v2/torrents/"+older, all)
	}
	if err != nil {
		return Result{}, err
	}
	done := map[string]string{VerbPause: "paused", VerbResume: "resumed"}[verb]
	return Result{Message: "all torrents " + done}, nil
}
