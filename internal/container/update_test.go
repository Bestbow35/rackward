package container

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/store"
)

// shelf is a stand-in for the page of releases: path under it → what is there.
type shelf struct {
	files map[string][]byte
	slow  chan struct{} // set: programs only arrive once it is closed
	url   string
}

func newShelf(t *testing.T) *shelf {
	t.Helper()
	s := &shelf{files: map[string][]byte{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, ok := s.files[strings.TrimPrefix(r.URL.Path, "/")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		if s.slow != nil && !strings.HasSuffix(r.URL.Path, "SUMS") {
			select {
			case <-s.slow:
			case <-r.Context().Done():
				return
			}
		}
		_, _ = w.Write(b)
	}))
	t.Cleanup(srv.Close)
	s.url = srv.URL
	return s
}

// add puts a release on the shelf, as the release workflow does.
func (s *shelf) add(b *bench, tag string, f fake) {
	b.t.Helper()
	prog := []byte(read(b.program(f)))
	name := "rackward-linux-" + runtime.GOARCH
	sum := sha256.Sum256(prog)
	s.files[tag+"/"+name] = prog
	s.files[tag+"/SHA256SUMS"] = []byte(strings.Repeat("0", 64) + "  install.sh\n" + hex.EncodeToString(sum[:]) + "  " + name + "\n")
}

func (b *bench) updatable(f fake, s *shelf) *Supervisor {
	x := b.supervisor(f)
	x.Updates, x.Releases, x.Ask = true, s.url, 20*time.Millisecond
	x.Ready = time.Minute // a version that works isn't given up on because the machine is slow
	return x
}

func (b *bench) ask(tag string) {
	b.t.Helper()
	if err := os.WriteFile(RequestFile(b.db), []byte(tag+"\n"), 0o600); err != nil {
		b.t.Fatal(err)
	}
}

// took asks for tag once the version before it works, and is there when the answer is, with v answering.
func (b *bench) took(tag, v string, answer *string) func(State) bool {
	asked := false
	*answer = ""
	_ = os.Remove(ResultFile(b.db))
	return func(st State) bool {
		if !asked {
			if st.Good != nil && st.Trying == nil && b.answering() != "" {
				b.ask(tag)
				asked = true
			}
			return false
		}
		*answer = strings.TrimSpace(read(ResultFile(b.db)))
		return *answer != "" && b.answering() == v
	}
}

func rel(v string) fake { return fake{Version: v, Knows: 100000} }

func (b *bench) kept() []string {
	files, _ := filepath.Glob(filepath.Join(Dir(b.db), "rackward-*"))
	return files
}

func TestUpdateFromTheApp(t *testing.T) {
	b, s := newBench(t), newShelf(t)
	s.add(b, "v1.1.0", rel("v1.1.0"))
	s.add(b, "v1.2.0", rel("v1.2.0"))
	image := b.updatable(rel("v1.0.0"), s)
	var answer string
	if code := b.start(image, b.took("v1.1.0", "v1.1.0", &answer)); code != 0 || answer != "ok v1.1.0" {
		t.Fatalf("code %d, answer %q\n%s", code, answer, b.log.String())
	}
	st := b.state()
	if st.Installed == nil || st.Installed.Version != "v1.1.0" || st.Installed.ImageVersion != "v1.0.0" || st.Pending != nil || st.Good.Version != "v1.1.0" || len(b.kept()) != 1 {
		t.Errorf("state %+v, kept %v", st, b.kept())
	}
	t.Setenv(Env, "1")
	if x := StatusOf(b.db); x == nil || x.Image != "v1.0.0" {
		t.Errorf("status %+v", x)
	}
	// The container is made again with the same image: the update stays, and the next one goes over it.
	b.start(image, b.took("v1.2.0", "v1.2.0", &answer))
	if answer != "ok v1.2.0" || b.ran() != "v1.0.0 v1.1.0 v1.1.0 v1.2.0" || len(b.kept()) != 1 {
		t.Errorf("answer %q, ran %s, kept %v", answer, b.ran(), b.kept())
	}
	// Another image takes over.
	b.start(b.updatable(rel("v1.3.0"), s), good("v1.3.0"))
	if st := b.state(); st.Installed != nil || !strings.HasSuffix(b.ran(), "v1.2.0 v1.3.0") {
		t.Errorf("state %+v, ran %s", st, b.ran())
	}
}

func TestUpdateFromTheAppThatFails(t *testing.T) {
	for _, does := range []string{"exit", "hang", "crash"} {
		t.Run(does, func(t *testing.T) {
			// Not side by side: a program one of them is writing can't be run while another starts one ("text file busy").
			b, s := newBench(t), newShelf(t)
			bad := rel("v1.1.0")
			bad.Does = does
			s.add(b, "v1.1.0", bad)
			s.add(b, "v1.2.0", rel("v1.2.0"))
			bad.Version = "v1.3.0"
			s.add(b, "v1.3.0", bad)
			image := b.updatable(rel("v1.0.0"), s)
			if does == "hang" {
				image.Ready = 6 * time.Second
			}
			const undone = " it didn't start, so the version before was put back"
			var answer string
			b.start(image, b.took("v1.1.0", "v1.0.0", &answer))
			if st := b.state(); answer != "failed v1.1.0"+undone || st.Installed != nil || st.Pending != nil || st.Failed != nil || st.Held {
				t.Fatalf("answer %q, state %+v", answer, st)
			}
			// Back to a release that was installed the same way, not to the image's.
			b.start(image, b.took("v1.2.0", "v1.2.0", &answer))
			b.start(image, b.took("v1.3.0", "v1.2.0", &answer))
			if st := b.state(); answer != "failed v1.3.0"+undone || st.Installed == nil || st.Installed.Version != "v1.2.0" {
				t.Errorf("answer %q, state %+v", answer, st)
			}
			if want := "v1.0.0 v1.1.0 v1.0.0 v1.0.0 v1.2.0 v1.2.0 v1.3.0 v1.2.0"; b.ran() != want {
				t.Errorf("ran %s, want %s", b.ran(), want)
			}
		})
	}
}

// The database goes back too, when the update changed it.
func TestUpdateFromTheAppThatFailsPutsTheDatabaseBack(t *testing.T) {
	b, s := newBench(t), newShelf(t)
	s.add(b, "v1.1.0", fake{Version: "v1.1.0", Knows: store.LatestSchema(), Does: "exit"})
	image := b.updatable(fake{Version: "v1.0.0", Knows: store.LatestSchema() - 1}, s)
	var answer string
	took, changed := b.took("v1.1.0", "v1.0.0", &answer), false
	b.start(image, func(st State) bool {
		if !changed && st.Good != nil {
			b.changed(older) // what the new version does before it ends
			// The copy says which schema it has, as a real one does.
			db, err := sql.Open("sqlite", store.BackupFile(b.db))
			if err == nil {
				_, err = db.Exec(`DELETE FROM goose_db_version WHERE version_id = ?`, store.LatestSchema())
				_ = db.Close()
			}
			if err != nil {
				t.Fatal(err)
			}
			changed = true
		}
		return changed && took(st)
	})
	db, err := sql.Open("sqlite", b.db)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	var got string
	if err := db.QueryRow(`SELECT value FROM setting WHERE key = 'test.word'`).Scan(&got); err != nil || got != "before" || !strings.HasPrefix(answer, "failed v1.1.0") {
		t.Errorf("the database is %q, answer %q", got, answer)
	}
}

func TestUpdateRefused(t *testing.T) {
	name := "rackward-linux-" + runtime.GOARCH
	b, s := newBench(t), newShelf(t)
	s.add(b, "v1.1.0", rel("v1.1.0"))
	s.add(b, "v1.4.0", rel("v1.1.0"))
	s.add(b, "v1.5.0", fake{Version: "v1.5.0", Knows: 1, Does: "works-not-run"})
	sup := b.updatable(rel("v1.0.0"), s)
	b.start(sup, good("v1.0.0"))
	st := new(State)
	*st = b.state()
	image := program{path: sup.Image, version: "v1.0.0", sum: st.Good.Sum, knows: 100000}
	for what, x := range map[string]struct {
		tag, want string
		spoil     func(*shelf)
	}{
		"not a version":        {"main", "failed - the request isn't a release version", nil},
		"a command":            {"v1.1.0; reboot", "failed - the request isn't a release version", nil},
		"a path":               {"../v1.1.0", "failed - the request isn't a release version", nil},
		"older":                {"v0.9.0", "failed v0.9.0 not newer than v1.0.0, which runs", nil},
		"the same":             {"v1.0.0", "failed v1.0.0 not newer than v1.0.0, which runs", nil},
		"no such release":      {"v9.0.0", "failed v9.0.0 the release couldn't be downloaded (SHA256SUMS: 404 Not Found)", nil},
		"changed on the way":   {"v1.1.0", "failed v1.1.0 checksum mismatch for " + name, func(s *shelf) { s.files["v1.1.0/"+name] = append(s.files["v1.1.0/"+name], 'x') }},
		"no checksum":          {"v1.1.0", "failed v1.1.0 the release has no checksum for " + name, func(s *shelf) { s.files["v1.1.0/SHA256SUMS"] = []byte("x  install.sh\n") }},
		"another one in there": {"v1.4.0", "failed v1.4.0 it says it is another version", nil},
		"doesn't run here":     {"v1.5.0", "failed v1.5.0 it can't be run from the data folder: exit status 126", nil},
	} {
		t.Run(what, func(t *testing.T) {
			if x.spoil != nil {
				defer func(old map[string][]byte) { s.files = old }(maps.Clone(s.files))
				x.spoil(s)
			}
			b.ask(x.tag)
			tag, found, err := sup.asked(st, image)
			if !found {
				t.Fatal("not taken")
			}
			if err == nil {
				_, err = sup.fetch(context.Background(), tag)
			}
			if err == nil || "failed "+tag+" "+err.Error() != x.want {
				t.Errorf("%s: %v, want %q", tag, err, x.want)
			}
			if _, err := os.Stat(RequestFile(b.db)); err == nil {
				t.Error("the request is still there")
			}
			if len(b.kept()) != 1 {
				t.Errorf("left behind: %v", b.kept())
			}
		})
	}
	// Without a way back, not even a good one.
	for _, g := range []*Kept{nil, {Version: "v0.9.0", Sum: strings.Repeat("a", 64)}} {
		b.ask("v1.1.0")
		if _, found, err := sup.asked(&State{Good: g}, image); !found || err == nil || !strings.Contains(err.Error(), "no way back") {
			t.Errorf("good %+v: %v %v", g, found, err)
		}
	}
	// And the good one, last: nothing above was refused for another reason.
	b.ask("v1.1.0")
	tag, _, err := sup.asked(st, image)
	if err == nil {
		_, err = sup.fetch(context.Background(), tag)
	}
	if err != nil || len(b.kept()) != 2 {
		t.Errorf("%v, kept %v", err, b.kept())
	}
}

// Only the container's owner allows it, not somebody who can write the request.
func TestUpdateNotAllowed(t *testing.T) {
	b, s := newBench(t), newShelf(t)
	s.add(b, "v1.1.0", rel("v1.1.0"))
	image := b.updatable(rel("v1.0.0"), s)
	image.Updates = false
	var since time.Time
	b.start(image, func(st State) bool {
		if since.IsZero() && st.Good != nil {
			b.ask("v1.1.0")
			since = time.Now()
		}
		return !since.IsZero() && time.Since(since) > 500*time.Millisecond
	})
	if b.ran() != "v1.0.0" || read(ResultFile(b.db)) != "" {
		t.Errorf("ran %s, answer %q", b.ran(), read(ResultFile(b.db)))
	}
	on := &Supervisor{Updates: true}
	if (*updater)(nil).says() != "" || on.updater(nil, program{}, program{}).says() != HelperOn || image.updater(nil, program{}, program{}).says() != HelperOff {
		t.Error("Rackward is told something else")
	}
}

// Stopping the container while it downloads: said, and nothing changes.
func TestStoppedWhileDownloading(t *testing.T) {
	b, s := newBench(t), newShelf(t)
	s.slow = make(chan struct{})
	defer close(s.slow)
	s.add(b, "v1.1.0", rel("v1.1.0"))
	asked := false
	b.start(b.updatable(rel("v1.0.0"), s), func(st State) bool {
		if !asked && st.Good != nil {
			b.ask("v1.1.0")
			asked = true
		}
		tmp, _ := filepath.Glob(filepath.Join(Dir(b.db), "rackward-new-*"))
		return asked && len(tmp) > 0
	})
	if got := read(ResultFile(b.db)); !strings.HasPrefix(got, "failed v1.1.0 Rackward was stopped") || b.state().Installed != nil || len(b.kept()) != 1 {
		t.Errorf("answer %q, state %+v, kept %v", got, b.state(), b.kept())
	}
}

func TestInstalledReleaseThatIsDamaged(t *testing.T) {
	b, s := newBench(t), newShelf(t)
	s.add(b, "v1.1.0", rel("v1.1.0"))
	image := b.updatable(rel("v1.0.0"), s)
	var answer string
	b.start(image, b.took("v1.1.0", "v1.1.0", &answer))
	if err := os.Remove(filepath.Join(Dir(b.db), fileOf(b.state().Installed.Sum))); err != nil {
		t.Fatal(err)
	}
	b.start(image, good("v1.0.0"))
	if b.state().Installed != nil || !strings.Contains(b.log.String(), "damaged or gone") {
		t.Errorf("state %+v", b.state())
	}
}

// Back to the image's own version on purpose.
func TestUseImage(t *testing.T) {
	b, s := newBench(t), newShelf(t)
	s.add(b, "v1.1.0", rel("v1.1.0"))
	image := b.updatable(rel("v1.0.0"), s)
	if v, err := UseImage(b.db); v != "" || err != nil {
		t.Errorf("nothing installed: %q %v", v, err)
	}
	var answer string
	b.start(image, b.took("v1.1.0", "v1.1.0", &answer))
	if v, err := UseImage(b.db); v != "v1.1.0" || err != nil {
		t.Errorf("%q %v", v, err)
	}
	b.start(image, good("v1.0.0"))

	// Putting the database back does it too, or the release would change it again.
	b.start(image, b.took("v1.1.0", "v1.1.0", &answer))
	b.changed(older)
	if _, err := Restore(b.db); err != nil {
		t.Fatal(err)
	}
	if b.state().Installed != nil {
		t.Error("the release would run on the database that was put back")
	}
}

func TestDownloadStaysOnHTTPS(t *testing.T) {
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("x")) }))
	defer plain.Close()
	tls := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, plain.URL, http.StatusFound) }))
	defer tls.Close()
	old := releases.Transport
	releases.Transport = tls.Client().Transport
	defer func() { releases.Transport = old }()
	var to strings.Builder
	err := (&Supervisor{Releases: tls.URL}).get(context.Background(), "v1.0.0", "SHA256SUMS", &to, 10)
	if err == nil || !strings.Contains(err.Error(), "without https") {
		t.Errorf("err = %v, read %q", err, to.String())
	}
}
