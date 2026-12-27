package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/scheduler"
	"github.com/Bestbow35/rackward/internal/store"
)

// Stream message types on /api/stream.
const (
	msgHello   = "hello"   // on connect
	msgEvents  = "events"  // a batch of saved events; SSE id = the last event's ID
	msgCycle   = "cycle"   // a cycle finished (events or not): clients refetch state
	msgChecks  = "checks"  // a check round ran (M5): the services page refetches
	msgAlerts  = "alerts"  // alert state changed (M6): the alerts page refetches
	msgMedia   = "media"   // a media round finished (M6b): the media page refetches
	msgHome    = "home"    // the start page changed (M10): apps read, tiles edited
	msgLogs    = "logs"    // new log entries (decision 0021); no SSE id: the logs page refetches after a reconnect
	msgUpdates = "updates" // online version lookups finished (M19): the updates page refetches
	msgWidgets = "widgets" // home widgets read anew (M32): their values, never their settings
)

const (
	maxSubscribers = 64
	subscriberBuf  = 32
	pingEvery      = 25 * time.Second
)

type message struct {
	kind string
	id   int64 // SSE id; 0 = none
	data []byte
}

// Broker fans cycle results out to every /api/stream client. A client that
// can't keep up is disconnected (its browser reconnects and replays missed
// events via Last-Event-ID).
type Broker struct {
	mu   sync.Mutex
	subs map[chan message]bool // true: a view-only user, who gets no logs
}

// NewBroker returns an empty broker.
func NewBroker() *Broker { return &Broker{subs: map[chan message]bool{}} }

// CycleInfo is the payload of a "cycle" message.
type CycleInfo struct {
	Started time.Time `json:"started"`
	TookMS  int64     `json:"took_ms"`
	Devices int       `json:"devices"`
	Links   int       `json:"links"`
	Events  int       `json:"events"`
	Failed  []string  `json:"failed,omitempty"`
}

// PublishEvents sends saved events (scheduler.Publish).
func (b *Broker) PublishEvents(evs []model.Event) {
	if len(evs) == 0 {
		return
	}
	data, err := json.Marshal(eventDTOs(evs))
	if err != nil {
		return
	}
	b.send(message{kind: msgEvents, id: evs[len(evs)-1].ID, data: data})
}

// PublishCycle announces a finished cycle (scheduler.Done).
func (b *Broker) PublishCycle(c *scheduler.Cycle) {
	info := CycleInfo{Started: c.Started, TookMS: c.Took.Milliseconds(), Devices: c.Devices, Links: c.Links,
		Events: len(c.Events)}
	for _, r := range c.Runs {
		if !r.OK {
			info.Failed = append(info.Failed, r.Collector)
		}
	}
	data, err := json.Marshal(info)
	if err != nil {
		return
	}
	b.send(message{kind: msgCycle, data: data})
}

// ChecksInfo is the payload of a "checks" message.
type ChecksInfo struct {
	At     time.Time `json:"at"`
	Ran    int       `json:"ran"`
	Up     int       `json:"up"`
	Down   int       `json:"down"`
	Events int       `json:"events"`
}

// PublishChecks announces a finished check round (CheckLoop.Done).
func (b *Broker) PublishChecks(r *scheduler.Round) {
	data, err := json.Marshal(ChecksInfo{At: r.At, Ran: r.Ran, Up: r.Up, Down: r.Down, Events: len(r.Events)})
	if err != nil {
		return
	}
	b.send(message{kind: msgChecks, data: data})
}

// PublishHome announces that the start page changed.
func (b *Broker) PublishHome() {
	b.send(message{kind: msgHome, data: []byte("{}")})
}

// PublishUpdates announces finished online version lookups (M19).
func (b *Broker) PublishUpdates() {
	b.send(message{kind: msgUpdates, data: []byte("{}")})
}

// PublishMedia announces a finished media round (media.Loop.Done).
func (b *Broker) PublishMedia(m *store.MediaState) {
	data, err := json.Marshal(map[string]any{"at": m.At, "apps": len(m.Apps), "requests": len(m.Requests)})
	if err != nil {
		return
	}
	b.send(message{kind: msgMedia, data: data})
}

// maxLogBatch caps the entries one "logs" message carries; a bigger batch
// says how many it left out and the page refetches.
const maxLogBatch = 200

// PublishLogs sends newly saved log entries (logs.Writer.Publish). name
// gives a device's display name.
func (b *Broker) PublishLogs(es []model.LogEntry, name func(string) string) {
	if len(es) == 0 {
		return
	}
	more := 0
	if len(es) > maxLogBatch {
		more, es = len(es)-maxLogBatch, es[len(es)-maxLogBatch:]
	}
	data, err := json.Marshal(map[string]any{"entries": logDTOs(es, name), "more": more})
	if err != nil {
		return
	}
	b.send(message{kind: msgLogs, data: data})
}

// PublishAlerts announces that alerts changed (alert.Loop.Changed).
func (b *Broker) PublishAlerts() {
	b.send(message{kind: msgAlerts, data: []byte(`{}`)})
}

func (b *Broker) send(m message) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for ch, viewer := range b.subs {
		if viewer && m.kind == msgLogs { // whole log entries (decision 0145)
			continue
		}
		select {
		case ch <- m:
		default: // too slow: drop it; the client reconnects and replays
			delete(b.subs, ch)
			close(ch)
		}
	}
}

func (b *Broker) subscribe(viewer bool) (chan message, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.subs) >= maxSubscribers {
		return nil, false
	}
	ch := make(chan message, subscriberBuf)
	b.subs[ch] = viewer
	return ch, true
}

func (b *Broker) unsubscribe(ch chan message) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, ok := b.subs[ch]; ok {
		delete(b.subs, ch)
		close(ch)
	}
}

// writeWait bounds one write to a live connection: a browser that stopped
// reading (a sleeping laptop, a stalled proxy) lets go of it (decision 0131).
var writeWait = 30 * time.Second

func writeSSE(w http.ResponseWriter, m message) error {
	if m.id > 0 {
		if _, err := fmt.Fprintf(w, "id: %d\n", m.id); err != nil {
			return err
		}
	}
	_, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", m.kind, m.data)
	return err
}

// stream serves /api/stream (Server-Sent Events).
func (s *server) stream(w http.ResponseWriter, r *http.Request) {
	rc := http.NewResponseController(w)
	ch, ok := s.broker.subscribe(identityOf(r).viewer())
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "too many live connections")
		return
	}
	defer s.broker.unsubscribe(ch)

	extend := func() { _ = rc.SetWriteDeadline(time.Now().Add(writeWait)) }
	extend()

	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Accel-Buffering", "no") // nginx: don't buffer the stream
	w.WriteHeader(http.StatusOK)

	// ui: the web build served, so a page reconnecting after an update loads it (decision 0061).
	hello, _ := json.Marshal(map[string]any{"ts": time.Now().UTC(), "ui": s.auth.ui})
	if _, err := fmt.Fprint(w, "retry: 3000\n"); err != nil {
		return
	}
	if err := writeSSE(w, message{kind: msgHello, data: hello}); err != nil {
		return
	}
	// Replay what a reconnecting client missed.
	if last, err := strconv.ParseInt(r.Header.Get("Last-Event-ID"), 10, 64); err == nil && last > 0 {
		evs, err := s.data.Events(r.Context(), store.EventQuery{AfterID: last, Limit: 1000})
		if err == nil && len(evs) > 0 {
			reverse(evs) // oldest first
			data, _ := json.Marshal(eventDTOs(evs))
			if err := writeSSE(w, message{kind: msgEvents, id: evs[len(evs)-1].ID, data: data}); err != nil {
				return
			}
		}
	}
	if err := rc.Flush(); err != nil {
		return
	}

	ping := time.NewTicker(pingEvery)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case m, ok := <-ch:
			if !ok {
				return // dropped as too slow
			}
			extend()
			if err := writeSSE(w, m); err != nil {
				return
			}
		case <-ping.C:
			if !s.auth.stillValid(r) {
				return
			}
			extend()
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
		}
		if err := rc.Flush(); err != nil {
			return
		}
	}
}

func reverse[T any](s []T) {
	for i, j := 0, len(s)-1; i < j; i, j = i+1, j-1 {
		s[i], s[j] = s[j], s[i]
	}
}
