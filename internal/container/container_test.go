package container

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/store"
)

// fake is a stand-in for a Rackward version: a copy of this test program that finds what to do at the end of its own
// file, so that two versions are two different files.
type fake struct {
	Version string
	Knows   int64
	Does    string // "" works | exit | hang | crash (answers, then ends) | works-not-run (as "", but `version` fails)
	Refuses bool   // the config
}

const mark = "\n#fake:"

func TestMain(m *testing.M) {
	exe, err := os.Executable()
	if err != nil {
		panic(err)
	}
	b, err := os.ReadFile(exe)
	if err != nil {
		panic(err)
	}
	if i := bytes.LastIndex(b, []byte(mark)); i > len(b)-400 {
		var f fake
		if err := json.Unmarshal(b[i+len(mark):], &f); err != nil {
			panic(err)
		}
		os.Exit(f.run(os.Args[1:]))
	}
	os.Exit(m.Run())
}

func (f fake) run(args []string) int {
	switch args[0] {
	case "version":
		if f.Does == "works-not-run" {
			return 126
		}
		fmt.Printf("rackward %s (built now, database schema %d)\n", f.Version, f.Knows)
		return 0
	case "check-config":
		if f.Refuses {
			fmt.Println("invalid config")
			return 1
		}
		return 0
	}
	addr, runs := args[1], args[2]
	log, _ := os.OpenFile(runs, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	fmt.Fprintln(log, f.Version)
	_ = log.Close()
	switch f.Does {
	case "exit":
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM)
	defer stop()
	if f.Does == "hang" {
		<-ctx.Done()
		return 0
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return 1
	}
	go func() {
		_ = http.Serve(ln, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, f.Version) }))
	}()
	if f.Does == "crash" {
		time.Sleep(150 * time.Millisecond)
		return 2
	}
	<-ctx.Done()
	return 0
}

func read(p string) string {
	b, _ := os.ReadFile(p)
	return string(b)
}

type bench struct {
	t    *testing.T
	dir  string
	db   string
	addr string
	runs string
	log  bytes.Buffer
	n    int
}

func newBench(t *testing.T) *bench {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	dir := t.TempDir()
	return &bench{t: t, dir: dir, db: filepath.Join(dir, "data", "rackward.db"), addr: addr, runs: filepath.Join(dir, "runs")}
}

// program writes a version's program and returns its path.
func (b *bench) program(f fake) string {
	b.t.Helper()
	exe, _ := os.Executable()
	in, err := os.ReadFile(exe)
	if err != nil {
		b.t.Fatal(err)
	}
	tail, _ := json.Marshal(f)
	b.n++
	p := filepath.Join(b.dir, "image-"+strconv.Itoa(b.n))
	if err := os.WriteFile(p, append(append(in, mark...), tail...), 0o700); err != nil {
		b.t.Fatal(err)
	}
	return p
}

// lockedWriter: the log and the programs' own output arrive from several goroutines.
type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

func (b *bench) supervisor(f fake) *Supervisor {
	b.t.Helper()
	out := &lockedWriter{w: &b.log}
	return &Supervisor{Image: b.program(f), Version: f.Version, Knows: f.Knows, DB: b.db, Listen: b.addr,
		Args: []string{"serve", b.addr, b.runs}, Check: []string{"check-config"},
		KnownBy: func(ctx context.Context, bin string) (int64, bool) {
			o, err := exec.CommandContext(ctx, bin, "version").Output()
			_, n, ok := strings.Cut(strings.TrimSuffix(strings.TrimSpace(string(o)), ")"), "schema ")
			v, perr := strconv.ParseInt(n, 10, 64)
			return v, err == nil && ok && perr == nil
		},
		Log: slog.New(slog.NewTextHandler(out, nil)), Stdout: out, Stderr: out,
		Ready: 3 * time.Second, Settle: 250 * time.Millisecond, Stop: 2 * time.Second, Poll: 20 * time.Millisecond}
}

// start starts the container on this version until ok says so (nil: until it ends by itself), stops it and returns
// the exit code.
func (b *bench) start(s *Supervisor, ok func(State) bool) int {
	b.t.Helper()
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	done := make(chan int, 1)
	go func() { done <- s.Run(ctx) }()
	deadline := time.After(2 * time.Minute) // CI's machine with the race detector is slow; nothing waits for it when all is well
	for {
		select {
		case code := <-done:
			if ok != nil {
				b.t.Fatalf("ended with %d before it got there\n%s", code, b.log.String())
			}
			return code
		case <-deadline:
			stop()
			<-done
			b.t.Fatalf("never got there: %+v\n%s", b.state(), b.log.String())
		case <-time.After(20 * time.Millisecond):
			if ok != nil && ok(b.state()) {
				stop()
				return <-done
			}
		}
	}
}

func (b *bench) state() State {
	st, _ := ReadState(Dir(b.db))
	return st
}

func (b *bench) ran() string { return strings.Join(strings.Fields(read(b.runs)), " ") }

// answering is the version that answers now, "" when none does.
func (b *bench) answering() string {
	resp, err := http.Get("http://" + b.addr + "/healthz")
	if err != nil {
		return ""
	}
	defer func() { _ = resp.Body.Close() }()
	v, _ := io.ReadAll(resp.Body)
	return string(v)
}

func good(v string) func(State) bool {
	return func(st State) bool { return st.Good != nil && st.Good.Version == v && st.Trying == nil && !st.Held }
}

// held: v answers in place of failed.
func (b *bench) held(failed, v string) func(State) bool {
	return func(st State) bool {
		return st.Held && st.Failed != nil && st.Failed.Version == failed && b.answering() == v
	}
}

var v1 = fake{Version: "v1", Knows: 100000}

func TestUpdateThatWorks(t *testing.T) {
	b := newBench(t)
	if code := b.start(b.supervisor(v1), good("v1")); code != 0 {
		t.Errorf("stopped with %d", code)
	}
	b.start(b.supervisor(fake{Version: "v2", Knows: 100000}), good("v2"))
	files, _ := filepath.Glob(filepath.Join(Dir(b.db), "rackward-*"))
	if len(files) != 1 || b.state().Failed != nil || b.ran() != "v1 v2" {
		t.Errorf("kept %v, state %+v, ran %s", files, b.state(), b.ran())
	}
}

func TestFailedUpdateIsUndone(t *testing.T) {
	for _, does := range []string{"exit", "hang", "crash"} {
		t.Run(does, func(t *testing.T) {
			b := newBench(t)
			b.start(b.supervisor(v1), good("v1"))
			bad := b.supervisor(fake{Version: "v2", Knows: 100000, Does: does})
			if does == "hang" {
				bad.Ready = 400 * time.Millisecond
			}
			b.start(bad, b.held("v2", "v1"))
			// The container restarts, or the host does: the failed one isn't tried again.
			bad.Ready = 3 * time.Second
			b.start(bad, b.held("v2", "v1"))
			if b.ran() != "v1 v2 v1 v1" {
				t.Errorf("ran %s", b.ran())
			}
			// Until somebody asks for it.
			if v, err := Retry(b.db); v != "v2" || err != nil {
				t.Errorf("retry: %q %v", v, err)
			}
			if does == "hang" {
				bad.Ready = 400 * time.Millisecond
			}
			b.start(bad, b.held("v2", "v1"))
			// The next version is tried by itself.
			b.start(b.supervisor(fake{Version: "v3", Knows: 100000}), good("v3"))
			if b.ran() != "v1 v2 v1 v1 v2 v1 v3" || b.state().Failed != nil {
				t.Errorf("ran %s, state %+v", b.ran(), b.state())
			}
		})
	}
}

// changed leaves a database as an update does that changed it, and returns its schema: "changed" in place, and "before"
// in the copy.
func (b *bench) changed(from func(schema int64) int64) int64 {
	b.t.Helper()
	ctx := context.Background()
	for _, x := range []struct{ file, word string }{{store.BackupFile(b.db), "before"}, {b.db, "changed"}} {
		tmp := filepath.Join(b.t.TempDir(), "x.db")
		st, err := store.Open(ctx, tmp, slog.New(slog.DiscardHandler))
		if err != nil {
			b.t.Fatal(err)
		}
		if err := st.SetSetting(ctx, "test.word", x.word); err != nil {
			b.t.Fatal(err)
		}
		_ = st.Close()
		if err := os.Rename(tmp, x.file); err != nil {
			b.t.Fatal(err)
		}
	}
	schema := store.LatestSchema()
	meta, _ := json.Marshal(store.Backup{File: store.BackupFile(b.db), From: from(schema), To: schema, At: time.Now(), By: "v2"})
	if err := os.WriteFile(store.BackupMeta(b.db), meta, 0o600); err != nil {
		b.t.Fatal(err)
	}
	return schema
}

func word(t *testing.T, db string) string {
	t.Helper()
	st, err := store.Open(context.Background(), db, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	v, _, err := st.Setting(context.Background(), "test.word")
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func older(n int64) int64 { return n - 1 }

func TestDatabaseGoesBack(t *testing.T) {
	for name, x := range map[string]struct {
		knows int64             // the version before, below the newest schema
		from  func(int64) int64 // the copy's schema
		held  bool
		word  string
	}{
		"changed by the update":        {-1, older, true, "before"},
		"not changed":                  {0, older, true, "changed"}, // the copy is an earlier update's
		"no copy that the version can": {-2, older, false, "changed"},
	} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t)
			b.start(b.supervisor(fake{Version: "v1", Knows: store.LatestSchema() + x.knows}), good("v1"))
			schema := b.changed(x.from)
			bad := b.supervisor(fake{Version: "v2", Knows: schema, Does: "exit"})
			if x.held {
				b.start(bad, b.held("v2", "v1"))
			} else if code := b.start(bad, nil); code == 0 || b.state().Held {
				t.Errorf("code %d, state %+v", code, b.state())
			}
			if got := word(t, b.db); got != x.word {
				t.Errorf("the database is %q, want %q", got, x.word)
			}
			if x.word == "before" && word(t, store.AsideFile(b.db)) != "changed" {
				t.Error("the replaced database isn't kept")
			}
		})
	}
}

// What keeps every version from starting isn't the update's fault.
func TestNotTheVersionsFault(t *testing.T) {
	t.Run("the port is taken", func(t *testing.T) {
		b := newBench(t)
		b.start(b.supervisor(v1), good("v1"))
		ln, err := net.Listen("tcp", b.addr)
		if err != nil {
			t.Fatal(err)
		}
		v2 := b.supervisor(fake{Version: "v2", Knows: 100000})
		if code := b.start(v2, nil); code == 0 || b.state().Held || b.state().Failed != nil || !strings.Contains(b.log.String(), "can't listen") {
			t.Errorf("code %d, state %+v\n%s", code, b.state(), b.log.String())
		}
		_ = ln.Close()
		b.start(v2, good("v2"))
	})
	t.Run("the config is refused by both", func(t *testing.T) {
		b := newBench(t)
		b.start(b.supervisor(fake{Version: "v1", Knows: 100000, Refuses: true}), good("v1"))
		if code := b.start(b.supervisor(fake{Version: "v2", Knows: 100000, Does: "exit"}), nil); code == 0 || b.state().Held {
			t.Errorf("code %d, state %+v", code, b.state())
		}
	})
}

// Stopping the container while a new version starts says nothing about it; the container being killed again and again does.
func TestCutOff(t *testing.T) {
	b := newBench(t)
	b.start(b.supervisor(v1), good("v1"))
	v2 := b.supervisor(fake{Version: "v2", Knows: 100000})
	for range maxStarts + 1 {
		v2.Settle = time.Minute
		b.start(v2, func(st State) bool { return st.Trying != nil && b.answering() == "v2" })
		if st := b.state(); st.Trying != nil || st.Failed != nil {
			t.Fatalf("after a stop: %+v", st)
		}
	}
	st := b.state()
	sum, _ := sumOf(v2.Image)
	st.Trying = &Trying{Sum: sum, Starts: maxStarts}
	if err := writeState(Dir(b.db), st); err != nil {
		t.Fatal(err)
	}
	b.start(v2, b.held("v2", "v1"))
}

func TestFirstStartThatFails(t *testing.T) {
	b := newBench(t)
	if code := b.start(b.supervisor(fake{Version: "v1", Knows: 100000, Does: "exit"}), nil); code != 1 || b.state().Good != nil {
		t.Errorf("code %d, state %+v", code, b.state())
	}
}

// A data folder that doesn't let programs run: Rackward runs, and says that an update can't be undone.
func TestVersionThatCantBeKept(t *testing.T) {
	b := newBench(t)
	b.start(b.supervisor(fake{Version: "v1", Knows: 100000, Does: "works-not-run"}), func(st State) bool { return st.NotKept != "" })
	files, _ := filepath.Glob(filepath.Join(Dir(b.db), "rackward-*"))
	if b.state().Good != nil || len(files) != 0 {
		t.Errorf("%+v, %v", b.state(), files)
	}
}

func TestDamagedCopyIsNotRun(t *testing.T) {
	b := newBench(t)
	b.start(b.supervisor(v1), good("v1"))
	p := filepath.Join(Dir(b.db), b.state().Good.file())
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if code := b.start(b.supervisor(fake{Version: "v2", Knows: 100000, Does: "exit"}), nil); code != 1 || b.ran() != "v1 v2" {
		t.Errorf("code %d, ran %s", code, b.ran())
	}
}

// Going back on purpose: the older version refuses the database, says how, and starts once it was put back.
func TestOlderVersionOnPurpose(t *testing.T) {
	b := newBench(t)
	b.start(b.supervisor(v1), good("v1"))
	schema := b.changed(older)
	old := b.supervisor(fake{Version: "v0", Knows: schema - 1})
	if code := b.start(old, nil); code != 1 || !strings.Contains(b.log.String(), "container restore -yes") || word(t, b.db) != "changed" {
		t.Fatalf("code %d\n%s", code, b.log.String())
	}
	unlock, err := lock(Dir(b.db))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Restore(b.db); err == nil {
		t.Error("restored under a running Rackward")
	}
	if code := b.start(old, nil); code != 1 || !strings.Contains(b.log.String(), "another Rackward container") {
		t.Errorf("a second container on the same data: %d", code)
	}
	unlock()
	if _, err := Restore(b.db); err != nil {
		t.Fatal(err)
	}
	if word(t, b.db) != "before" {
		t.Error("not restored")
	}
}

// Killed while the database was being put back: it isn't left without one.
func TestRestoreCutOff(t *testing.T) {
	b := newBench(t)
	b.start(b.supervisor(v1), good("v1"))
	b.changed(older)
	st := b.state()
	st.Restoring = true
	if err := writeState(Dir(b.db), st); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(b.db, store.AsideFile(b.db)); err != nil {
		t.Fatal(err)
	}
	b.start(b.supervisor(v1), func(st State) bool { return !st.Restoring && b.answering() == "v1" })
	if word(t, b.db) != "changed" {
		t.Error("the database is gone")
	}
}

func TestStatus(t *testing.T) {
	db := filepath.Join(t.TempDir(), "rackward.db")
	if err := os.MkdirAll(Dir(db), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := writeState(Dir(db), State{Held: true, Failed: &Failed{Version: "v2"}, NotKept: "x"}); err != nil {
		t.Fatal(err)
	}
	if s := StatusOf(db); s != nil {
		t.Errorf("outside a container: %+v", s)
	}
	t.Setenv(Env, "1")
	if s := StatusOf(db); s == nil || s.Failed == nil || s.Failed.Version != "v2" || s.NotKept != "x" {
		t.Errorf("%+v", s)
	}
}
