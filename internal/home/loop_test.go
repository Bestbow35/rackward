package home

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/store"
)

type fakeStore struct {
	mu     sync.Mutex
	svcs   []store.Service
	idents map[string]store.WebIdent
}

func (f *fakeStore) Services(context.Context) ([]store.Service, error) { return f.svcs, nil }
func (f *fakeStore) WebIdents(context.Context) (map[string]store.WebIdent, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]store.WebIdent{}
	for k, v := range f.idents {
		out[k] = v
	}
	return out, nil
}
func (f *fakeStore) SaveWebIdent(_ context.Context, w store.WebIdent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if w.KeepIcon {
		old := f.idents[w.Key]
		w.Icon, w.IconType, w.IconHash = old.Icon, old.IconType, old.IconHash
	}
	f.idents[w.Key] = w
	return nil
}
func (f *fakeStore) PruneWebIdents(_ context.Context, keep map[string]bool) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for k := range f.idents {
		if !keep[k] {
			delete(f.idents, k)
			n++
		}
	}
	return n, nil
}

type fakeReader struct {
	mu    sync.Mutex
	reads []string
	fail  bool
}

func (r *fakeReader) Read(_ context.Context, target string, _ bool) (Page, *Icon, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reads = append(r.reads, target)
	if r.fail {
		return Page{}, nil, errors.New("connection refused")
	}
	return Page{Status: 200, Header: http.Header{}, Title: "Grafana", URL: target}, &Icon{Type: "image/png", Data: png}, nil
}

func (r *fakeReader) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.reads)
}

func TestLoopReadsWhatIsDue(t *testing.T) {
	ctx := context.Background()
	st := &fakeStore{idents: map[string]store.WebIdent{"service:99": {Key: "service:99", Target: "http://gone/"}}}
	st.svcs = []store.Service{
		{ID: 1, Check: store.Check{Kind: "http", Target: "http://10.0.0.5:3000/"}},
		{ID: 2, Check: store.Check{Kind: "tcp", Target: "10.0.0.5:22"}},
	}
	rd := &fakeReader{}
	changed := 0
	l := &Loop{Store: st, Reader: rd, Changed: func() { changed++ },
		Sources: func(context.Context) ([]SourceRef, error) {
			return []SourceRef{{Name: "pve", Kind: "proxmox", URL: "https://10.0.0.10:8006"}, {Name: "sw", Kind: "snmp", URL: "10.0.0.2"}}, nil
		}}
	n, err := l.Round(ctx, false)
	if err != nil || n != 2 || rd.count() != 2 || changed == 0 {
		t.Fatalf("first round: changed %d, reads %v, err %v", n, rd.reads, err)
	}
	w := st.idents["service:1"]
	if w.App != "grafana" || w.IconType != "image/png" || w.IconHash == "" || !w.OK {
		t.Errorf("saved %+v", w)
	}
	if _, ok := st.idents["service:99"]; ok {
		t.Error("a read of a removed service should be pruned")
	}
	if _, ok := st.idents["source:pve"]; !ok {
		t.Error("the proxmox source's UI should be read")
	}

	// Nothing due: nothing read.
	if n, _ := l.Round(ctx, false); n != 0 || rd.count() != 2 {
		t.Errorf("second round read again: %v", rd.reads)
	}
	// A new address is due at once.
	st.svcs[0].Check.Target = "http://10.0.0.6:3000/"
	_, _ = l.Round(ctx, false)
	if rd.count() != 3 {
		t.Errorf("address change not read: %v", rd.reads)
	}
	// A failed read keeps the app and the icon.
	rd.fail = true
	old := st.idents["service:1"]
	old.ReadAt = time.Now().Add(-48 * time.Hour)
	st.idents["service:1"] = old
	if n, _ := l.Round(ctx, false); n != 0 {
		t.Errorf("a failed read changed the tile (%d)", n)
	}
	if w := st.idents["service:1"]; w.App != "grafana" || w.IconHash == "" || w.OK || w.Error == "" {
		t.Errorf("after a failed read: %+v", w)
	}
	// Refresh reads everything.
	rd.fail = false
	before := rd.count()
	_, _ = l.Round(ctx, true)
	if rd.count() != before+2 {
		t.Errorf("refresh read %d, want 2", rd.count()-before)
	}
}

// Links added by hand are read with the link reader, never the services' one.
func TestLoopReadsLinks(t *testing.T) {
	ctx := context.Background()
	st := &fakeStore{idents: map[string]store.WebIdent{}}
	svc, lnk := &fakeReader{}, &fakeReader{}
	l := &Loop{Store: st, Reader: svc, LinkReader: lnk,
		Links: func(context.Context) ([]LinkRef, error) {
			return []LinkRef{{Key: "link:1", URL: "http://10.0.0.20:8123"}, {Key: "link:2", URL: "ftp://10.0.0.21/"}}, nil
		}}
	if _, err := l.Round(ctx, false); err != nil {
		t.Fatal(err)
	}
	if svc.count() != 0 || lnk.count() != 1 || st.idents["link:1"].App != "grafana" {
		t.Errorf("service reads %d, link reads %d, read %+v", svc.count(), lnk.count(), st.idents["link:1"])
	}
	l.LinkReader = nil // no link reader: links aren't read, and their reads go
	if _, err := l.Round(ctx, true); err != nil {
		t.Fatal(err)
	}
	if svc.count() != 0 || lnk.count() != 1 {
		t.Errorf("read without a link reader: %d %d", svc.count(), lnk.count())
	}
}
