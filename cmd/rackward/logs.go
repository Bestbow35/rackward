package main

import (
	"context"
	"log/slog"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Bestbow35/rackward/internal/api"
	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/logs"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// The log catalog's wiring (decision 0021).

func systemEntry(action, msg string) model.LogEntry {
	return model.LogEntry{TS: time.Now().UTC(), Origin: model.OriginRackward, Category: model.LogSystem, Action: action,
		Severity: model.SevNotice, App: "rackward", Message: msg}
}

func newLogLoop(cfg *config.Config, st *store.Store, w *logs.Writer, log *slog.Logger) *logs.Loop {
	maxEntries := 0
	if cfg.Logs.MaxEntries != nil {
		maxEntries = *cfg.Logs.MaxEntries
	}
	return &logs.Loop{Store: st, Writer: w, Interval: cfg.Logs.Interval, Backfill: cfg.Logs.Backfill,
		Retention: cfg.Logs.Retention, MaxEntries: maxEntries, Timeout: cfg.Schedule.CollectorTimeout, Log: log,
		Quiet: func(ctx context.Context) map[string]bool {
			state, err := st.LoadState(ctx)
			if err != nil {
				return nil // then it is told
			}
			return state.QuietSources()
		}}
}

// syslogState is what the listener reports for the setup panel.
type syslogState struct {
	mu  sync.Mutex
	err string
}

func (s *syslogState) set(err string) {
	s.mu.Lock()
	s.err = err
	s.mu.Unlock()
}

func (s *syslogState) get() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

// startSyslog runs the syslog listener unless it's off (or this is the demo).
func startSyslog(ctx context.Context, cfg *config.Config, demo bool, w *logs.Writer, log *slog.Logger) *syslogState {
	st := &syslogState{}
	if demo || !cfg.Logs.SyslogOn() {
		return st
	}
	var allow []netip.Prefix
	for _, a := range cfg.Logs.SyslogAllow {
		if p, err := config.ParsePrefix(a); err == nil {
			allow = append(allow, p)
		}
	}
	l := &logs.Listener{Addr: cfg.Logs.SyslogListen, Allow: allow, Rate: cfg.Logs.SyslogRate, Handle: w.Record,
		Log: log, KeepDebug: cfg.Logs.KeepDebug, MinLevel: model.Severity(cfg.Logs.SyslogLevel)}
	go func() {
		if err := l.Run(ctx); err != nil {
			log.Warn("syslog: listener not started; devices can't send logs here", "addr", cfg.Logs.SyslogListen, "err", err)
			st.set(err.Error())
		}
	}()
	return st
}

// logSetup answers /api/logs/setup.
func logSetup(cfg *config.Config, demo bool, loop *logs.Loop, sys *syslogState) func(context.Context) api.LogSetup {
	return func(ctx context.Context) api.LogSetup {
		var out api.LogSetup
		out.Syslog.On = cfg.Logs.SyslogOn() && !demo
		if out.Syslog.On {
			out.Syslog.Listen = cfg.Logs.SyslogListen
			if _, p, err := net.SplitHostPort(cfg.Logs.SyslogListen); err == nil {
				out.Syslog.Port, _ = strconv.Atoi(p)
			}
			out.Syslog.Allow = cfg.Logs.SyslogAllow
			out.Syslog.Rate = cfg.Logs.SyslogRate
			out.Syslog.Error = sys.get()
		}
		out.RetentionDays = int(cfg.Logs.Retention / (24 * time.Hour))
		if cfg.Logs.MaxEntries != nil {
			out.MaxEntries = *cfg.Logs.MaxEntries
		}
		if loop.Sources == nil {
			return out
		}
		cs, err := loop.Sources(ctx)
		if err != nil {
			return out
		}
		reads, problems := loop.LastReads(), loop.ReadErrors()
		for _, c := range cs {
			_, ok := c.(collector.LogReader)
			info := api.LogSourceInfo{Name: c.Name(), Kind: c.Kind(), Reads: ok, LastRead: reads[c.Name()]}
			if p := problems[c.Name()]; p != "" {
				info.Problem = strings.TrimPrefix(p, "missing:")
			}
			out.Sources = append(out.Sources, info)
		}
		return out
	}
}
