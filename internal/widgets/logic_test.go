package widgets

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/secret"
	"github.com/Bestbow35/rackward/internal/store"
)

// TestCustomFieldsRefuseSecrets plants one secret of each kind in an answer:
// a custom field can't reach any of them, nor an object, a list or long text.
func TestCustomFieldsRefuseSecrets(t *testing.T) {
	b, err := os.ReadFile(filepath.Join(fixtures, "customapi", "planted.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc any
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	d, _ := Get("customapi")
	refused := []string{"key", "password", "token", "secret", "apikey", "auth", "settings.sonarr.0.apiKey",
		"settings.Auth_Token", "nested.object", "nested.list", "long", "settings.sonarr"}
	var custom []Custom
	for i, p := range refused {
		custom = append(custom, Custom{Key: "custom" + itoa(i+1), Endpoint: "answer", Path: p, Label: p, Format: FText})
	}
	custom = append(custom, Custom{Key: "customOK", Endpoint: "answer", Path: "nested.name", Label: "ok", Format: FText},
		Custom{Key: "customN", Endpoint: "answer", Path: "count", Label: "n", Format: FNumber})
	vals := evaluate(d, &Conf{}, Docs{"answer": doc}, nil, custom)
	out, _ := json.Marshal(vals)
	if strings.Contains(string(out), "PLANTED") {
		t.Fatalf("a planted secret reached a value: %s", out)
	}
	for _, v := range vals[:len(refused)] {
		if v.Error == "" || v.Value != nil {
			t.Errorf("%s: not refused (%v)", v.Label, v.Value)
		}
	}
	if v := vals[len(refused)]; v.Value != "ok" || v.Error != "" {
		t.Errorf("a plain text field: %+v", v)
	}
	if v := vals[len(refused)+1]; v.Value != 3.0 {
		t.Errorf("a plain number field: %+v", v)
	}
	// The manager refuses them when saved, too.
	for _, p := range []string{"key", "password", "token", "secret", "apikey", "auth", "a.apiKey", "x.Auth_Token"} {
		if CheckCustomPath(p) == nil {
			t.Errorf("CheckCustomPath(%q) accepted", p)
		}
	}
	for _, p := range []string{"count", "data.0.name", "queue[1].size"} {
		if err := CheckCustomPath(p); err != nil {
			t.Errorf("CheckCustomPath(%q): %v", p, err)
		}
	}
}

func TestHighlight(t *testing.T) {
	f := func(x float64) *float64 { return &x }
	h := &Highlight{
		Numeric: []NumRule{{Level: LevelDanger, When: "gte", Value: f(20)}, {Level: LevelWarn, When: "between", Min: f(5), Max: f(19)},
			{Level: LevelGood, When: "eq", Value: f(0)}},
		String: []StrRule{{Level: LevelDanger, When: "regex", Value: "(failed|import) pending"}, {Level: LevelGood, When: "equals", Value: "all good"}},
	}
	if err := h.Check(); err != nil {
		t.Fatal(err)
	}
	for v, want := range map[any]string{25.0: "danger", 20.0: "danger", 7.0: "warn", 0.0: "good", 3.0: "", "12": "warn",
		"Import pending": "danger", "All Good": "good", "fine": "", nil: ""} {
		if got := h.Level(v); got != want {
			t.Errorf("Level(%v) = %q, want %q", v, got, want)
		}
	}
	neg := &Highlight{String: []StrRule{{Level: LevelWarn, When: "equals", Value: "Up", Negate: true}}}
	if neg.Level("Up") != "" || neg.Level("Down") != LevelWarn {
		t.Error("negate")
	}
	for _, bad := range []*Highlight{{Numeric: []NumRule{{Level: "red", When: "gt", Value: f(1)}}},
		{Numeric: []NumRule{{Level: LevelGood, When: "gt"}}}, {String: []StrRule{{Level: LevelGood, When: "regex", Value: "("}}},
		{Numeric: []NumRule{{Level: LevelGood, When: "above", Value: f(1)}}}} {
		if bad.Check() == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
}

func TestRender(t *testing.T) {
	f := func(x float64) *float64 { return &x }
	c := Config{ID: 7, Tile: "service:1", Slug: "sonarr",
		Fields: []FieldChoice{{Key: "queued", Label: "In the queue", Highlight: &Highlight{Numeric: []NumRule{{Level: LevelDanger, When: "gt", Value: f(1)}}}},
			{Key: "wanted", HideZero: true}, {Key: "custom1"}, {Key: "series"}},
		Custom: []Custom{{Key: "custom1", Endpoint: "series", Path: "0.title", Label: "First", Format: FText}}}
	e := &Entry{At: time.Unix(1, 0), Values: []Value{{Key: "queued", Value: 2.0}, {Key: "wanted", Value: 0.0},
		{Key: "series", Value: 4.0}, {Key: "custom1", Value: "Show One", Custom: true}}}
	r := Render(c, e)
	var keys []string
	for _, b := range r.Blocks {
		keys = append(keys, b.Key)
	}
	if strings.Join(keys, ",") != "queued,custom1,series" {
		t.Fatalf("blocks %v: want the chosen order, wanted hidden at zero", keys)
	}
	if r.Blocks[0].Label != "In the queue" || r.Blocks[0].Level != LevelDanger {
		t.Errorf("renamed + threshold: %+v", r.Blocks[0])
	}
	if r.Blocks[1].Label != "First" || r.Blocks[1].Value != "Show One" {
		t.Errorf("custom: %+v", r.Blocks[1])
	}
	e.Values[1].Value = 3.0
	if len(Render(c, e).Blocks) != 4 {
		t.Error("a hidden-at-zero block didn't come back at 3")
	}
	// No choice: the Def's defaults.
	r = Render(Config{Slug: "sonarr"}, nil)
	if !r.Loading || len(r.Blocks) != 3 {
		t.Errorf("defaults: %+v", r)
	}
}

// fakeState is a store with a Proxmox source's guests and a NAS's pools.
type fakeState struct{}

func (fakeState) LoadState(context.Context) (*diff.State, error) {
	dev := func(id, name string, kind model.GuestKind, up bool, source string) diff.Device {
		st := model.StatusDown
		if up {
			st = model.StatusUp
		}
		return diff.Device{Device: model.Device{ID: id, Name: name, GuestKind: kind, Status: st, Source: source,
			Sources: []string{source}, ParentID: "host"}, Present: true}
	}
	used := 42.0
	return &diff.State{
		Devices: []diff.Device{
			{Device: model.Device{ID: "host", Name: "pve-01", Source: "pve"}, Present: true},
			dev("a", "vm-a", model.GuestVM, true, "pve"), dev("b", "vm-b", model.GuestVM, false, "pve"),
			dev("c", "ct-c", model.GuestLXC, true, "pve"), dev("d", "app-d", model.GuestContainer, true, "portainer"),
			dev("e", "app-e", model.GuestContainer, false, "portainer"), dev("f", "vm-other", model.GuestVM, true, "other"),
		},
		Health: []diff.HealthItem{{Health: model.Health{Kind: model.HealthPool, Name: "tank", Status: model.HealthOK, UsedPct: &used, Source: "nas"}},
			{Health: model.Health{Kind: model.HealthPool, Name: "fast", Status: model.HealthDegraded, Source: "nas"}}},
	}, nil
}

// TestStoreFieldsMakeNoCall: with a source borrowed, the values Rackward
// holds are read from the store and nothing is sent.
func TestStoreFieldsMakeNoCall(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		http.Error(w, "no", http.StatusTeapot)
	}))
	defer srv.Close()
	read := func(slug, source string, keys []string) []Value {
		t.Helper()
		d, _ := Get(slug)
		c, err := NewClient(d, &Conf{URL: srv.URL, Inputs: map[string]string{"env": "1"}, Store: fakeState{}, UseStore: true,
			Source: source}, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		vals, err := c.Read(context.Background(), keys, nil)
		if err != nil {
			t.Fatal(err)
		}
		return vals
	}
	got := read("proxmox", "pve", []string{"vms", "lxc"})
	if got[0].Value != "1 / 2" || got[1].Value != "1 / 1" {
		t.Errorf("proxmox from the store: %+v", got)
	}
	got = read("portainer", "portainer", []string{"running", "stopped", "total"})
	if got[0].Value != 1.0 || got[1].Value != 1.0 || got[2].Value != 2.0 {
		t.Errorf("portainer from the store: %+v", got)
	}
	got = read("truenas", "nas", []string{"pools"})
	items, _ := got[0].Value.([]Item)
	if len(items) != 2 || items[1].Title != "tank" || items[1].Progress == nil || *items[1].Progress != 42 {
		t.Errorf("truenas pools from the store: %+v", got)
	}
	if hits.Load() != 0 {
		t.Errorf("%d calls made for values the store holds", hits.Load())
	}
	// CPU still needs the call.
	d, _ := Get("proxmox")
	c, _ := NewClient(d, &Conf{URL: srv.URL, Inputs: map[string]string{}, Store: fakeState{}, UseStore: true, Source: "pve"}, nil, nil)
	if _, err := c.Read(context.Background(), []string{"cpu"}, nil); err == nil || hits.Load() != 1 {
		t.Errorf("cpu: err %v, %d calls", err, hits.Load())
	}
}

// TestPiholeKeepsItsSession: one login, then the session is reused; a
// 401 logs in once more.
func TestPiholeKeepsItsSession(t *testing.T) {
	var logins, reads atomic.Int32
	expired := atomic.Bool{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/auth":
			n := logins.Add(1)
			_, _ = w.Write([]byte(`{"session":{"valid":true,"sid":"S` + itoa(int(n)) + `","validity":1800}}`))
		case "/api/stats/summary":
			reads.Add(1)
			if r.Header.Get("X-FTL-SID") == "" || (expired.Load() && r.Header.Get("X-FTL-SID") == "S1") {
				http.Error(w, "{}", http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`{"queries":{"total":1,"blocked":0,"percent_blocked":0},"gravity":{"domains_being_blocked":5}}`))
		}
	}))
	defer srv.Close()
	d, _ := Get("pihole")
	c, err := NewClient(d, &Conf{URL: srv.URL, Inputs: map[string]string{"key": "pw", "version": "6"}}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if _, err := c.Read(context.Background(), nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	if logins.Load() != 1 {
		t.Errorf("%d logins for 3 reads, want 1", logins.Load())
	}
	expired.Store(true)
	if _, err := c.Read(context.Background(), nil, nil); err != nil {
		t.Fatal(err)
	}
	if logins.Load() != 2 {
		t.Errorf("an expired session: %d logins, want 2", logins.Load())
	}
}

// memStore is the manager's store in memory.
type memStore struct {
	ws   map[int64]store.HomeWidget
	next int64
}

func (m *memStore) HomeWidgets(context.Context) ([]store.HomeWidget, error) {
	var out []store.HomeWidget
	for i := int64(1); i <= m.next; i++ {
		if w, ok := m.ws[i]; ok {
			out = append(out, w)
		}
	}
	return out, nil
}
func (m *memStore) HomeWidget(_ context.Context, id int64) (store.HomeWidget, error) {
	w, ok := m.ws[id]
	if !ok {
		return w, store.ErrNotFound
	}
	return w, nil
}
func (m *memStore) AddHomeWidget(_ context.Context, w store.HomeWidget, seal func(int64, map[string]string) (map[string]string, error)) (int64, error) {
	if m.ws == nil {
		m.ws = map[int64]store.HomeWidget{}
	}
	m.next++
	w.ID = m.next
	s, err := seal(w.ID, w.Secrets)
	if err != nil {
		return 0, err
	}
	w.Secrets = s
	m.ws[w.ID] = w
	return w.ID, nil
}
func (m *memStore) UpdateHomeWidget(_ context.Context, w store.HomeWidget) error {
	cur, ok := m.ws[w.ID]
	if !ok {
		return store.ErrNotFound
	}
	w.TileKey, w.Position = cur.TileKey, cur.Position
	m.ws[w.ID] = w
	return nil
}
func (m *memStore) DeleteHomeWidget(_ context.Context, id int64) error { delete(m.ws, id); return nil }
func (m *memStore) MoveHomeWidget(context.Context, int64, int) error   { return nil }

type lender map[string]Lent

func (l lender) Lend(_ context.Context, from, name string) (Lent, error) {
	x, ok := l[from+"/"+name]
	if !ok {
		return Lent{}, errors.New("no such source")
	}
	return x, nil
}

// A stored key is only ever sent to the server it was entered for (decision
// 0131): a new address needs the key again, for saving and for testing.
func TestStoredSecretStaysWithItsServer(t *testing.T) {
	box, err := secret.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	var seen []string
	other := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Header.Get("X-Api-Key"))
	}))
	defer other.Close()
	m := &Manager{Store: &memStore{}, Box: box,
		Lender: lender{"media/prowlarr": {Kind: "prowlarr", URL: other.URL, Fields: map[string]string{"api_key": "LENT-KEY"}}}}
	ctx := context.Background()
	key, typed := "TYPED-KEY-123", "NEW-KEY"
	c := Config{Tile: "service:4", Slug: "prowlarr", URL: "http://10.0.0.20:9696", Secrets: map[string]*string{"key": &key}}
	id, err := m.Add(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	c.ID, c.Secrets = id, nil
	c.URL = "http://10.0.0.20:9696/prowlarr" // the same server
	if err := m.Update(ctx, id, c); err != nil {
		t.Errorf("another path: %v", err)
	}
	c.URL = other.URL
	var inv *ErrInvalid
	if err := m.Update(ctx, id, c); !errors.As(err, &inv) || !strings.Contains(err.Error(), "enter it again") {
		t.Errorf("saved with a new address: %v", err)
	}
	if r := m.Test(ctx, id, c); r.OK || len(r.Problems) != 1 || len(seen) > 0 {
		t.Errorf("tested with a new address: %+v, the other server saw %q", r, seen)
	}
	c.URL = "http://bob:hunter2@10.0.0.20:9696"
	if err := m.Update(ctx, id, c); err == nil || strings.Contains(err.Error(), "hunter2") {
		t.Errorf("a login in the address: %v", err)
	}
	c.URL, c.Secrets = other.URL, map[string]*string{"key": &typed}
	if err := m.Update(ctx, id, c); err != nil {
		t.Errorf("a new address with its key: %v", err)
	}
	// Borrowing drops the stored key; it doesn't come back with an address.
	c.URL, c.Secrets, c.Borrow = "", nil, &BorrowRef{From: "media", Name: "prowlarr"}
	if err := m.Update(ctx, id, c); err != nil {
		t.Fatal(err)
	}
	if got, _ := m.Config(ctx, id); got.SecretsSet["key"] {
		t.Error("the stored key stayed with a borrowed one")
	}
}

func TestManagerSecretsAndBorrowing(t *testing.T) {
	box, err := secret.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Header.Get("X-Api-Key"))
		_, _ = w.Write([]byte(`{"indexers":[{"numberOfGrabs":2,"numberOfQueries":3,"numberOfFailedGrabs":0,"numberOfFailedQueries":1}]}`))
	}))
	defer srv.Close()
	st := &memStore{}
	m := &Manager{Store: st, Box: box, Lender: lender{"media/prowlarr": {Kind: "prowlarr", URL: srv.URL, Fields: map[string]string{"api_key": "LENT-KEY"}}}}
	ctx := context.Background()
	key := "TYPED-KEY-123"
	id, err := m.Add(ctx, Config{Tile: "service:4", Slug: "prowlarr", URL: srv.URL, Secrets: map[string]*string{"key": &key}})
	if err != nil {
		t.Fatal(err)
	}
	stored := st.ws[id]
	if stored.Secrets["key"] == "" || strings.Contains(stored.Secrets["key"], key) {
		t.Fatalf("the key isn't sealed: %q", stored.Secrets["key"])
	}
	cfgs, _ := m.List(ctx)
	out, _ := json.Marshal(cfgs)
	if strings.Contains(string(out), key) || strings.Contains(string(out), stored.Secrets["key"]) {
		t.Fatalf("List leaks the key: %s", out)
	}
	if !cfgs[0].SecretsSet["key"] || cfgs[0].Interval != DefaultInterval {
		t.Errorf("config: %+v", cfgs[0])
	}
	if _, err := m.Read(ctx, stored); err != nil {
		t.Fatal(err)
	}
	// Borrowed: no key typed, the media app's is used and not copied.
	id2, err := m.Add(ctx, Config{Tile: "service:4", Slug: "prowlarr", Borrow: &BorrowRef{From: "media", Name: "prowlarr"}})
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := json.Marshal(st.ws[id2]); strings.Contains(string(b), "LENT-KEY") || strings.Contains(string(b), srv.URL) {
		t.Errorf("the borrowed key or address was copied: %s", b)
	}
	vals, err := m.Read(ctx, st.ws[id2])
	if err != nil || len(vals) != 4 || vals[0].Value != 2.0 {
		t.Fatalf("borrowed read: %v %+v", err, vals)
	}
	if strings.Join(seen, ",") != key+",LENT-KEY" {
		t.Errorf("keys sent: %v", seen)
	}
	// Test lists every field with Homepage's defaults.
	res := m.Test(ctx, 0, Config{Slug: "prowlarr", Borrow: &BorrowRef{From: "media", Name: "prowlarr"}})
	if !res.OK || len(res.Values) != 4 || len(res.Defaults) != 4 {
		t.Errorf("test: %+v", res)
	}
	// Refusals.
	if _, err := m.Add(ctx, Config{Tile: "t", Slug: "prowlarr", URL: srv.URL}); err == nil {
		t.Error("added without its required key")
	}
	if _, err := m.Add(ctx, Config{Tile: "t", Slug: "nope"}); !errors.Is(err, ErrUnknown) {
		t.Errorf("unknown slug: %v", err)
	}
	if _, err := m.Add(ctx, Config{Tile: "t", Slug: "cloudflared", Secrets: map[string]*string{"key": &key},
		Settings: map[string]string{"accountid": "a", "tunnelid": "b"}}); !errors.Is(err, ErrInternet) {
		t.Errorf("an internet widget without the switch: %v", err)
	}
	_, err = m.Add(ctx, Config{Tile: "t", Slug: "prowlarr", Borrow: &BorrowRef{From: "media", Name: "prowlarr"},
		Custom: []Custom{{Endpoint: "indexerstats", Path: "indexers.0.apiKey", Label: "k", Format: FText}}})
	var inv *ErrInvalid
	if !errors.As(err, &inv) {
		t.Errorf("a secret-looking custom path was accepted: %v", err)
	}
	// Update keeps the stored key when none is sent.
	if err := m.Update(ctx, id, Config{Slug: "prowlarr", URL: srv.URL, Interval: 30}); err != nil {
		t.Fatal(err)
	}
	if p, err := box.Open(st.ws[id].Secrets["key"], sealCtx(id, "key")); err != nil || p != key {
		t.Errorf("the key after an edit: %q %v", p, err)
	}
}

// fixedReader answers the loop: an error while failing is set.
type fixedReader struct {
	failing atomic.Bool
	reads   atomic.Int32
}

func (f *fixedReader) Read(_ context.Context, w store.HomeWidget) ([]Value, error) {
	f.reads.Add(1)
	if f.failing.Load() {
		return nil, errors.New("connection refused")
	}
	return []Value{{Key: "queued", Value: float64(w.ID)}}, nil
}

func TestLoopStaleAndPacing(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	st := &memStore{ws: map[int64]store.HomeWidget{1: {ID: 1, Slug: "sonarr", Interval: 60}}, next: 1}
	r := &fixedReader{}
	var published []Rendered
	l := &Loop{Store: st, Reader: r, Now: func() time.Time { return now },
		Config:  func(w store.HomeWidget) Config { return Config{ID: w.ID, Slug: w.Slug} },
		Publish: func(rs []Rendered) { published = append(published, rs...) }}
	ctx := context.Background()
	l.Watching()
	l.Round(ctx)
	if v := l.Values()[1]; v.Stale || len(v.Values) != 1 || len(published) != 1 {
		t.Fatalf("first read: %+v, %d published", v, len(published))
	}
	now = now.Add(30 * time.Second)
	l.Round(ctx)
	if r.reads.Load() != 1 {
		t.Errorf("read again before its interval")
	}
	// The app stops: the next read fails, the values stay, marked stale.
	r.failing.Store(true)
	now = now.Add(31 * time.Second)
	l.Round(ctx)
	v := l.Values()[1]
	if !v.Stale || v.Error == "" || len(v.Values) != 1 || len(published) != 2 || !published[1].Stale {
		t.Errorf("after a failure: %+v (%d published)", v, len(published))
	}
	// Nobody watching: every 5 minutes only.
	now = now.Add(3 * time.Minute)
	before := r.reads.Load()
	l.Round(ctx)
	if r.reads.Load() != before {
		t.Error("read every minute with Home closed")
	}
	now = now.Add(3 * time.Minute)
	l.Round(ctx)
	if r.reads.Load() != before+1 {
		t.Error("not read after 5 minutes with Home closed")
	}
	// Opening Home again reads now.
	r.failing.Store(false)
	l.Watching()
	l.Round(ctx)
	if v := l.Values()[1]; v.Stale || r.reads.Load() != before+2 {
		t.Errorf("after Home opened: %+v", v)
	}
	// A removed widget's values go.
	delete(st.ws, 1)
	l.Round(ctx)
	if len(l.Values()) != 0 {
		t.Error("a removed widget's values stayed")
	}
}

// TestNoActionsImport: widgets never import the opt-in actions (decision 0065).
func TestNoActionsImport(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", ".").Output()
	if err != nil {
		t.Skipf("go list: %v", err)
	}
	if strings.Contains(string(out), "/internal/actions\n") {
		t.Error("internal/widgets imports internal/actions")
	}
}

// A custom field may hold list rows: a JSON array of {title, sub} renders
// as one table with the queue widgets' renderer and the list_len cap.
func TestCustomAPIList(t *testing.T) {
	d := &Def{Custom: true}
	custom := []Custom{{Key: "custom1", Label: "host", Path: "rows", Format: FList, Endpoint: "answer"}}
	rows := []any{
		map[string]any{"title": "CPU", "sub": "44% · load 8.6"},
		map[string]any{"title": "Memory", "sub": "25.7 GB / 32.0 GB"},
		map[string]any{"title": "", "sub": "no title is no row"},
	}
	docs := Docs{"answer": map[string]any{"rows": rows}}
	vs := evaluate(d, &Conf{}, docs, nil, custom)
	if len(vs) != 1 {
		t.Fatalf("one value: %+v", vs)
	}
	its, ok := vs[0].Value.([]Item)
	if !ok || len(its) != 2 || its[0].Title != "CPU" || its[0].Sub != "44% · load 8.6" {
		t.Errorf("rows became items: %+v", vs[0].Value)
	}
}

// Devices: a table field answers every device in its own column; a row is
// one statistic, a missing value shows a dash, and one block carries it.
func TestCustomAPITable(t *testing.T) {
	d := &Def{Custom: true}
	custom := []Custom{{Key: "custom1", Label: "systems", Path: "rows", Format: FTable, Endpoint: "answer"}}
	docs := Docs{
		"answer@NAS": map[string]any{"rows": []any{
			map[string]any{"title": "CPU", "sub": "3%"},
			map[string]any{"title": "Memory", "sub": "7.1 / 30.2 GB"},
		}},
		"answer@minini": map[string]any{"rows": []any{
			map[string]any{"title": "CPU", "sub": "6%"},
		}},
		"answer@nimimi": errDoc("dial tcp: connection refused"),
	}
	vs := evaluate(d, &Conf{}, docs, nil, custom)
	if len(vs) != 1 {
		t.Fatalf("one block for the whole table: %+v", vs)
	}
	tb, ok := vs[0].Value.(Table)
	if !ok {
		t.Fatalf("a table field carries a Table: %#v", vs[0].Value)
	}
	if len(tb.Cols) != 3 || tb.Cols[0] != "NAS" || tb.Cols[1] != "minini" || tb.Cols[2] != "nimimi" {
		t.Errorf("one column per device, in order: %v", tb.Cols)
	}
	if len(tb.Rows) != 2 || tb.Rows[0].Title != "CPU" || tb.Rows[1].Title != "Memory" {
		t.Fatalf("one row per title, in the order they were answered: %+v", tb.Rows)
	}
	want := [][]string{{"3%", "6%", "–"}, {"7.1 / 30.2 GB", "–", "–"}}
	for i, r := range tb.Rows {
		if len(r.Cells) != 3 || r.Cells[0] != want[i][0] || r.Cells[1] != want[i][1] || r.Cells[2] != want[i][2] {
			t.Errorf("a device that misses a title (or the answer) shows a dash: row %d: %v", i, r.Cells)
		}
	}
	capped := evaluate(d, &Conf{ListLen: 1}, docs, nil, custom)
	if tb, _ := capped[0].Value.(Table); len(tb.Rows) != 1 {
		t.Errorf("list_len caps the rows: %+v", tb.Rows)
	}
	dead := evaluate(d, &Conf{}, Docs{"answer@NAS": errDoc("no route to host")}, nil, custom)
	if len(dead) != 1 || dead[0].Error == "" {
		t.Errorf("when nobody answers, the block carries the failure: %+v", dead)
	}
}

// Devices: a field reads the answer from every source too; each device's
// value carries its name, an unreachable device shows its own failure, and
// a widget without sources behaves exactly as before.
func TestCustomAPIDevices(t *testing.T) {
	d := &Def{Custom: true}
	custom := []Custom{{Key: "custom1", Label: "host", Path: "rows", Format: FList, Endpoint: "answer"}}
	docs := Docs{
		"answer":      map[string]any{"rows": []any{map[string]any{"title": "CPU", "sub": "44%"}}},
		"answer@nas":  map[string]any{"rows": []any{map[string]any{"title": "CPU", "sub": "3%"}}},
		"answer@mini": errDoc("dial tcp: connection refused"),
	}
	vs := evaluate(d, &Conf{}, docs, nil, custom)
	if len(vs) != 2 {
		t.Fatalf("a list field merges the devices into one table, failures stay apart: %+v", vs)
	}
	if vs[0].Key != "custom1@mini" || vs[0].Error == "" {
		t.Errorf("the unreachable device shows its failure: %+v", vs[0])
	}
	merged := vs[1]
	if merged.Key != "custom1" || merged.Label != "host" || merged.Error != "" {
		t.Errorf("the merged table keeps the field's key and label: %+v", merged)
	}
	its, _ := merged.Value.([]Item)
	if len(its) != 2 || its[0].Label != "" || its[1].Label != "nas" {
		t.Errorf("every row keeps its source: main rows plain, device rows chipped: %+v", its)
	}
	one := evaluate(d, &Conf{}, Docs{"answer": docs["answer"]}, nil, custom)
	if len(one) != 1 || one[0].Key != "custom1" {
		t.Errorf("without devices nothing changes: %+v", one)
	}
	two := evaluate(d, &Conf{}, Docs{"answer@nas": docs["answer@nas"], "answer@mini": docs["answer@mini"]}, nil, custom)
	if len(two) != 2 || two[0].Key != "custom1@mini" || two[1].Key != "custom1" {
		t.Errorf("devices without the widget's own answer: no phantom main value: %+v", two)
	}
	if its, _ := two[1].Value.([]Item); len(its) != 1 || its[0].Label != "nas" {
		t.Errorf("the merged table holds the device rows: %+v", its)
	}
	capped := evaluate(d, &Conf{ListLen: 1}, docs, nil, custom)
	if its, _ := capped[len(capped)-1].Value.([]Item); len(its) != 2 {
		t.Errorf("list_len caps rows per device, not the merged table: %+v", its)
	}
}

// A table value holds slices: comparing two of them with == panics (the crash
// that killed the loop). sameAny must DeepEqual it like Weather.
func TestSameAnyTable(t *testing.T) {
	a := Table{Cols: []string{"nas", "mini"}, Rows: []TableRow{{Title: "cpu", Cells: []string{"1%", "2%"}}}}
	b := Table{Cols: []string{"nas", "mini"}, Rows: []TableRow{{Title: "cpu", Cells: []string{"1%", "2%"}}}}
	if !sameAny(a, b) {
		t.Error("equal tables report as changed")
	}
	b.Rows[0].Cells[1] = "9%"
	if sameAny(a, b) {
		t.Error("a changed cell reads as the same")
	}
}

// A stored key must not follow the widget onto a device it was never
// handed to: a new or moved Devices address needs the key again, the way
// TestStoredSecretStaysWithItsServer holds for the widget's own address.
func TestStoredSecretStaysWithItsDevices(t *testing.T) {
	same := Config{Slug: "customapi", URL: "http://10.0.0.5/api",
		Settings:   map[string]string{"sources": `[{"name":"NAS","url":"http://10.0.0.6/api"}]`},
		SecretsSet: map[string]bool{"key": true}}
	if moved, again := SecretsAgain(same, same); moved || again != nil {
		t.Errorf("the same devices move nothing: %v %v", moved, again)
	}
	grown := same
	grown.Settings = map[string]string{"sources": `[{"name":"NAS","url":"http://10.0.0.6/api"},{"name":"mini","url":"http://10.0.0.9/api"}]`}
	if moved, again := SecretsAgain(same, grown); !moved || len(again) != 1 || again[0] != "Key" {
		t.Errorf("a new device must not get the stored key for free: %v %v", moved, again)
	}
	movedOn := same
	movedOn.Settings = map[string]string{"sources": `[{"name":"NAS","url":"http://10.0.0.77/api"}]`}
	if moved, again := SecretsAgain(same, movedOn); !moved || len(again) != 1 {
		t.Errorf("a device on a new address must not get the stored key for free: %v %v", moved, again)
	}
	dropped := same
	dropped.Settings = map[string]string{"sources": `[]`}
	if moved, _ := SecretsAgain(same, dropped); moved {
		t.Error("dropping a device keeps the stored key: the devices that stay still answer")
	}
}

// Device addresses are checked like the widget's own: no login inside the
// address, and a name tells the answers apart — so twice is once too often.
func TestCustomAPIDevicesAreChecked(t *testing.T) {
	box, err := secret.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	m := &Manager{Store: &memStore{}, Box: box}
	key := "KEY"
	bad := Config{Tile: "service:9", Slug: "customapi", URL: "http://10.0.0.5/api",
		Secrets: map[string]*string{"key": &key},
		Custom:  []Custom{{Key: "custom1", Label: "cpu", Path: "rows", Format: FList, Endpoint: "answer"}},
		Settings: map[string]string{"sources": `[{"name":"NAS","url":"http://bob:***@10.0.0.6/api"},` +
			`{"name":"NAS","url":"10.0.0.7"},{"name":"","url":"http://10.0.0.8/api"}]`}}
	_, err = m.Add(context.Background(), bad)
	if err == nil || !strings.Contains(err.Error(), "unencrypted") ||
		!strings.Contains(err.Error(), "twice") || !strings.Contains(err.Error(), "needs a name") {
		t.Errorf("bad device rows: %v", err)
	}
	good := bad
	good.Tile = "service:10"
	good.Settings = map[string]string{"sources": `[{"name":"NAS","url":"http://10.0.0.6/api"}]`}
	if _, err := m.Add(context.Background(), good); err != nil {
		t.Errorf("a sound device row: %v", err)
	}
}

// Several devices: one that is down neither takes the others down nor the
// widget's own answer; a sub written as a number is kept; columns follow
// the order set under Devices, not the alphabet; and when nobody answers
// the card says why.
func TestCustomAPIDeviceReads(t *testing.T) {
	live := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(200 * time.Millisecond) // both devices at once: one pause, not two
		_, _ = w.Write([]byte(`{"rows":[{"title":"CPU","sub":3}]}`))
	}))
	defer live.Close()
	deadSrv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	dead := deadSrv.URL
	deadSrv.Close()
	d, _ := Get("customapi")
	custom := []Custom{{Key: "custom1", Label: "systems", Path: "rows", Format: FTable, Endpoint: "answer"}}
	read := func(sources string) ([]Value, error) {
		c, err := NewClient(d, &Conf{URL: dead, Inputs: map[string]string{"sources": sources}}, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		return c.Read(context.Background(), nil, custom)
	}
	since := time.Now()
	vals, err := read(`[{"name":"zeta","url":"` + live.URL + `"},{"name":"mini","url":"` + live.URL + `/slow"}]`)
	if err != nil {
		t.Fatalf("the widget's own address is down, the devices are not: %v", err)
	}
	if spent := time.Since(since); spent > 350*time.Millisecond {
		t.Errorf("the addresses were read one after another: %v", spent)
	}
	tb, _ := vals[0].Value.(Table)
	if len(tb.Cols) != 3 || tb.Cols[0] != "this" || tb.Cols[1] != "zeta" || tb.Cols[2] != "mini" {
		t.Errorf("the dead own address keeps its place, devices keep their set order, not the alphabet's: %v", tb.Cols)
	}
	if len(tb.Rows) != 1 || tb.Rows[0].Cells[0] != "–" || tb.Rows[0].Cells[1] != "3" || tb.Rows[0].Cells[2] != "3" {
		t.Errorf("a number sub reaches the table: %+v", tb.Rows)
	}
	if _, err := read(`[{"name":"NAS","url":"` + dead + `/a"},{"name":"mini","url":"` + dead + `/b"}]`); err == nil ||
		!strings.Contains(err.Error(), "NAS:") || !strings.Contains(err.Error(), "mini:") {
		t.Errorf("nobody answered: %v", err)
	}
}

// A list field whose path leads to something that isn't a list says so —
// "none" would hide the mistake.
func TestCustomAPIListRefusesNonLists(t *testing.T) {
	d := &Def{Custom: true}
	custom := []Custom{{Key: "custom1", Label: "host", Path: "rows", Format: FList, Endpoint: "answer"}}
	docs := Docs{"answer": map[string]any{"rows": map[string]any{"cpu": "hot"}}}
	vs := evaluate(d, &Conf{}, docs, nil, custom)
	if len(vs) != 1 || !strings.Contains(vs[0].Error, "not a list") {
		t.Errorf("an object where a list field reads: %+v", vs)
	}
	docs["answer@NAS"] = map[string]any{"rows": "hot"}
	vs = evaluate(d, &Conf{}, docs, nil, append([]Custom{}, custom...))
	found := false
	for _, v := range vs {
		if v.Key == "custom1@NAS" && strings.Contains(v.Error, "not a list in NAS's answer") {
			found = true
		}
	}
	if !found {
		t.Errorf("a device's non-list: %+v", vs)
	}
}
