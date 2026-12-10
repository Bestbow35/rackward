package widgets

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/secret"
)

// TestMinecraftPing answers a Server List Ping from a fake server: the
// handshake asks for the status (next state 1) and nothing else is sent.
func TestMinecraftPing(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	got := make(chan []byte, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer func() { _ = c.Close() }()
		_ = c.SetDeadline(time.Now().Add(5 * time.Second))
		buf := make([]byte, 512)
		n, _ := c.Read(buf)
		got <- append([]byte{}, buf[:n]...)
		js := `{"version":{"name":"1.21.4","protocol":769},"players":{"max":20,"online":3},"description":{"text":"Lab world"}}`
		var pkt bytes.Buffer
		pkt.WriteByte(0)
		putVarint(&pkt, int32(len(js)))
		pkt.WriteString(js)
		var out bytes.Buffer
		putVarint(&out, int32(pkt.Len()))
		out.Write(pkt.Bytes())
		_, _ = c.Write(out.Bytes())
	}()
	st, err := gameQuery(context.Background(), "minecraft", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	if st["version"] != "1.21.4" || st["players"] != 3.0 || st["maxplayers"] != 20.0 || st["name"] != "Lab world" {
		t.Errorf("status: %v", st)
	}
	req := <-got
	r := &byteReader{r: bytes.NewReader(req)}
	n, _ := readVarint(r)
	hs := make([]byte, n)
	_, _ = io.ReadFull(r.r, hs)
	if hs[0] != 0 || hs[len(hs)-1] != 1 {
		t.Errorf("the handshake doesn't ask for the status: % x", hs)
	}
	if rest, _ := io.ReadAll(r.r); !bytes.Equal(rest, []byte{1, 0}) {
		t.Errorf("after the handshake: % x, want only the status request", rest)
	}
}

// TestA2SInfo answers A2S_INFO with a challenge first, as current Source
// servers do.
func TestA2SInfo(t *testing.T) {
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = pc.Close() }()
	go func() {
		buf := make([]byte, 1500)
		for i := 0; i < 2; i++ {
			n, addr, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			req := buf[:n]
			if !bytes.HasPrefix(req, a2sRequest) {
				return
			}
			if len(req) == len(a2sRequest) { // no challenge yet
				_, _ = pc.WriteTo([]byte{0xFF, 0xFF, 0xFF, 0xFF, 0x41, 1, 2, 3, 4}, addr)
				continue
			}
			if !bytes.Equal(req[len(a2sRequest):], []byte{1, 2, 3, 4}) {
				return
			}
			var b bytes.Buffer
			b.Write([]byte{0xFF, 0xFF, 0xFF, 0xFF, 0x49, 17})
			for _, s := range []string{"Lab Valheim", "Midgard", "valheim", "Valheim"} {
				b.WriteString(s)
				b.WriteByte(0)
			}
			_ = binary.Write(&b, binary.LittleEndian, uint16(0))
			b.Write([]byte{3, 10, 1, 'd', 'l', 0})
			_, _ = pc.WriteTo(b.Bytes(), addr)
		}
	}()
	st, err := gameQuery(context.Background(), "valve", pc.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	if st["name"] != "Lab Valheim" || st["map"] != "Midgard" || st["players"] != 3.0 || st["maxplayers"] != 10.0 || st["bots"] != 1.0 {
		t.Errorf("info: %v", st)
	}
}

// TestGameQueryTimesOut: a server that never answers costs one deadline.
func TestGameQueryTimesOut(t *testing.T) {
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = pc.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := gameQuery(ctx, "valve", pc.LocalAddr().String()); err == nil {
		t.Fatal("no error from a silent server")
	}
	if time.Since(start) > 3*time.Second {
		t.Errorf("took %s", time.Since(start))
	}
	if _, err := gameQuery(context.Background(), "quake3", "127.0.0.1:1"); err == nil {
		t.Error("an unknown protocol was queried")
	}
}

func icalAt(t *testing.T, s string) []Item {
	t.Helper()
	evs, err := parseICal("BEGIN:VCALENDAR\r\n"+s+"END:VCALENDAR\r\n", time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	from := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	return icalItems(evs, from, from.AddDate(1, 0, 0))
}

func dates(its []Item) string {
	var d []string
	for _, it := range its {
		d = append(d, it.Date[:10])
	}
	return strings.Join(d, " ")
}

// TestICalRules: the repeat rules calendars use.
func TestICalRules(t *testing.T) {
	cases := []struct{ name, ev, want string }{
		{"monthly on the 31st skips short months", "DTSTART:20260131T100000Z\r\nRRULE:FREQ=MONTHLY;COUNT=4\r\n",
			"2026-01-31 2026-03-31 2026-05-31 2026-07-31"},
		{"last Friday", "DTSTART:20260130T100000Z\r\nRRULE:FREQ=MONTHLY;BYDAY=-1FR;COUNT=3\r\n", "2026-01-30 2026-02-27 2026-03-27"},
		{"every other week until", "DTSTART:20260105T100000Z\r\nRRULE:FREQ=WEEKLY;INTERVAL=2;UNTIL=20260202T235959Z\r\n",
			"2026-01-05 2026-01-19 2026-02-02"},
		{"daily with an exdate", "DTSTART;VALUE=DATE:20260301\r\nRRULE:FREQ=DAILY;COUNT=3\r\nEXDATE;VALUE=DATE:20260302\r\n",
			"2026-03-01 2026-03-03"},
		{"yearly", "DTSTART;VALUE=DATE:20200704\r\nRRULE:FREQ=YEARLY\r\n", "2026-07-04"},
		{"an unread rule part shows the first only", "DTSTART:20260105T100000Z\r\nRRULE:FREQ=MONTHLY;BYSETPOS=-1;BYDAY=MO,TU\r\n",
			"2026-01-05"},
		{"folded summary", "DTSTART:20260601T100000Z\r\n", "2026-06-01"},
	}
	for _, c := range cases {
		its := icalAt(t, "BEGIN:VEVENT\r\nUID:x\r\nSUMMARY:Ev\r\n ent\r\n"+c.ev+"END:VEVENT\r\n")
		if got := dates(its); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
		if len(its) > 0 && its[0].Title != "Event" {
			t.Errorf("%s: title %q (folding)", c.name, its[0].Title)
		}
	}
	if _, err := parseICal("<html></html>", time.UTC); err == nil {
		t.Error("a web page was read as a calendar")
	}
}

// TestFeedAtomAndLinks: Atom entries, relative links against the feed's
// site, and only http(s) links.
func TestFeedAtomAndLinks(t *testing.T) {
	its, err := parseFeed(`<?xml version="1.0"?><feed xmlns="http://www.w3.org/2005/Atom"><link rel="alternate" href="https://site.example/"/>
<entry><title>One</title><link rel="alternate" href="/one"/><published>2026-12-01T10:00:00+01:00</published></entry>
<entry><title>Two</title><link href="data:text/html,x"/><updated>2026-12-02T10:00:00Z</updated></entry></feed>`)
	if err != nil {
		t.Fatal(err)
	}
	if len(its) != 2 || its[0].Link != "https://site.example/one" || its[0].Date != "2026-12-01T09:00:00Z" || its[1].Link != "" {
		t.Errorf("items: %+v", its)
	}
	if _, err := parseFeed("<html><body>hi</body></html>"); err == nil {
		t.Error("a web page was read as a feed")
	}
}

// TestFrameOrigin: only an http(s) origin with a plain host goes into the CSP.
func TestFrameOrigin(t *testing.T) {
	ok := map[string]string{"http://10.0.0.40:3000/d/home?x=1": "http://10.0.0.40:3000", "https://Grafana.home.example/": "https://grafana.home.example",
		"http://[fd00::1]:8080/": "http://[fd00::1]:8080"}
	for in, want := range ok {
		if got, err := FrameOrigin(in); err != nil || got != want {
			t.Errorf("%s: %q %v, want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"javascript:alert(1)", "ftp://10.0.0.1/", "http://user:pw@10.0.0.1/", "http://a;b/", "http://a'b/",
		"http://a b/", "data:text/html,x", "http:///x"} {
		if o, err := FrameOrigin(bad); err == nil {
			t.Errorf("%q gave origin %q", bad, o)
		}
	}
}

// TestFrameOriginsFollowWidgets: the CSP's list changes when an iframe widget is added.
func TestFrameOriginsFollowWidgets(t *testing.T) {
	st := &memStore{}
	m := &Manager{Store: st}
	ctx := context.Background()
	if o := m.FrameOrigins(ctx); len(o) != 0 {
		t.Fatalf("origins with no widget: %v", o)
	}
	if _, err := m.Add(ctx, Config{Tile: "service:1", Slug: "iframe", URL: "http://10.0.0.40:3000/d/home"}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Add(ctx, Config{Tile: "service:2", Slug: "iframe", URL: "http://10.0.0.40:3000/other"}); err != nil {
		t.Fatal(err)
	}
	if o := m.FrameOrigins(ctx); len(o) != 1 || o[0] != "http://10.0.0.40:3000" {
		t.Errorf("origins: %v", o)
	}
	if _, err := m.Add(ctx, Config{Tile: "service:3", Slug: "iframe", URL: "javascript:alert(1)"}); err == nil {
		t.Error("an iframe widget with a javascript: address was stored")
	}
}

// TestStreamIsCappedAndCloses: a camera's stream goes through the guard,
// at most MaxStreams at once, and closing it ends the camera's request.
func TestStreamIsCappedAndCloses(t *testing.T) {
	box, err := secret.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	gone := make(chan struct{}, MaxStreams+1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, _ := r.BasicAuth(); u != "viewer" || p != "pw" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "multipart/x-mixed-replace; boundary=frame")
		for {
			if _, err := io.WriteString(w, "--frame\r\nContent-Type: image/jpeg\r\n\r\nJPEG\r\n"); err != nil {
				break
			}
			w.(http.Flusher).Flush()
			select {
			case <-r.Context().Done():
				gone <- struct{}{}
				return
			case <-time.After(20 * time.Millisecond):
			}
		}
	}))
	defer srv.Close()
	m := &Manager{Store: &memStore{}, Box: box}
	ctx := context.Background()
	pw := "pw"
	id, err := m.Add(ctx, Config{Tile: "service:1", Slug: "mjpeg", URL: srv.URL + "/video.mjpg",
		Settings: map[string]string{"username": "viewer"}, Secrets: map[string]*string{"password": &pw}})
	if err != nil {
		t.Fatal(err)
	}
	var open []*Stream
	for i := 0; i < MaxStreams; i++ {
		s, err := m.Stream(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		open = append(open, s)
	}
	if !strings.HasPrefix(open[0].ContentType, "multipart/x-mixed-replace") {
		t.Errorf("type %q", open[0].ContentType)
	}
	buf := make([]byte, 7)
	if _, err := io.ReadFull(open[0].Body, buf); err != nil || string(buf) != "--frame" {
		t.Errorf("read %q %v", buf, err)
	}
	if _, err := m.Stream(ctx, id); !errors.Is(err, ErrTooManyStreams) {
		t.Errorf("stream %d: %v, want too many", MaxStreams+1, err)
	}
	for _, s := range open {
		_ = s.Close()
	}
	select {
	case <-gone:
	case <-time.After(3 * time.Second):
		t.Error("closing the stream didn't end the camera's request")
	}
	s, err := m.Stream(ctx, id)
	if err != nil {
		t.Fatalf("after closing: %v", err)
	}
	_ = s.Close()
	other, err := m.Add(ctx, Config{Tile: "service:2", Slug: "gotify", URL: srv.URL, Secrets: map[string]*string{"key": &pw}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Stream(ctx, other); err == nil {
		t.Error("a widget that isn't a camera was streamed")
	}
}

// TestStreamRefusesAPage: an address that answers HTML isn't streamed.
func TestStreamRefusesAPage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, "<html></html>")
	}))
	defer srv.Close()
	m := &Manager{Store: &memStore{}}
	ctx := context.Background()
	id, err := m.Add(ctx, Config{Tile: "service:1", Slug: "mjpeg", URL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Stream(ctx, id); err == nil || !strings.Contains(err.Error(), "text/html") {
		t.Errorf("a web page was streamed: %v", err)
	}
	res := m.Test(ctx, 0, Config{Slug: "mjpeg", URL: srv.URL})
	if res.OK {
		t.Error("Test passed on a web page")
	}
}

// TestCalendarUsesArrsWithoutKeys: the calendar reads the *arr apps
// Rackward holds (a media app and a Sonarr widget), sending each its own key.
func TestCalendarUsesArrsWithoutKeys(t *testing.T) {
	box, err := secret.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	keys := map[string]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		keys[r.Host+r.URL.Path] = r.Header.Get("X-Api-Key")
		_, _ = io.WriteString(w, `[]`)
	}))
	defer srv.Close()
	widgetSrv := httptest.NewServer(srv.Config.Handler)
	defer widgetSrv.Close()
	st := &memStore{}
	m := &Manager{Store: st, Box: box,
		Lender: lender{"media/films": {Kind: "radarr", URL: srv.URL, Fields: map[string]string{"api_key": "MEDIA-KEY"}}},
		Lendables: func(context.Context) ([]Lendable, error) {
			return []Lendable{{From: "media", Name: "films", Kind: "radarr"}, {From: "media", Name: "plex", Kind: "plex"}}, nil
		}}
	ctx := context.Background()
	k := "WIDGET-KEY"
	if _, err := m.Add(ctx, Config{Tile: "service:1", Slug: "sonarr", URL: widgetSrv.URL, Secrets: map[string]*string{"key": &k}}); err != nil {
		t.Fatal(err)
	}
	res := m.Test(ctx, 0, Config{Slug: "calendar"})
	if !res.OK {
		t.Fatalf("test: %s %v", res.Error, res.Problems)
	}
	if len(keys) != 2 {
		t.Fatalf("calendars read: %v", keys)
	}
	for where, key := range keys {
		if strings.Contains(where, "/api/v3/calendar") && key != "MEDIA-KEY" && key != "WIDGET-KEY" {
			t.Errorf("%s got key %q", where, key)
		}
	}
	res = m.Test(ctx, 0, Config{Slug: "calendar", Settings: map[string]string{"apps": "nothing-by-this-name"}})
	if res.OK {
		t.Error("a calendar with no app left read")
	}
}
