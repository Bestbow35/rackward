// Package container starts Rackward in its container image and puts the version before it back when a new one doesn't
// start (decision 0150). On other installs install.sh does that; in a container nothing outside Rackward can.
package container

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"github.com/Bestbow35/rackward/internal/store"
)

// maxStarts: a new version during whose start the container was killed this often (out of memory, say) has failed.
const maxStarts = 3

// Supervisor runs the image's Rackward and watches it start.
type Supervisor struct {
	Image   string   // the image's own program
	Version string   // its version
	Knows   int64    // the newest database schema it knows
	Args    []string // what to run it with
	Check   []string // arguments that make a Rackward check the config
	DB      string   // the database
	Listen  string   // the address it listens on; "" when the config can't be read
	// KnownBy asks another Rackward for the newest schema it knows.
	KnownBy func(ctx context.Context, bin string) (int64, bool)
	Log     *slog.Logger
	Stdout  io.Writer
	Stderr  io.Writer

	Ready  time.Duration // how long a new version may take to answer (5 min: it may have a large database to change)
	Settle time.Duration // how long it has to keep answering before it counts as working (30 s)
	Stop   time.Duration // how long it gets to stop (25 s)
	Poll   time.Duration // how often it is asked (500 ms)

	dir string
}

func (s *Supervisor) defaults() {
	set := func(d *time.Duration, v time.Duration) {
		if *d <= 0 {
			*d = v
		}
	}
	set(&s.Ready, 5*time.Minute)
	set(&s.Settle, 30*time.Second)
	set(&s.Stop, 25*time.Second)
	set(&s.Poll, 500*time.Millisecond)
	s.dir = Dir(s.DB)
}

// Run runs Rackward until it ends or ctx does, and returns the exit code. A container that ends is started again by
// its restart policy.
func (s *Supervisor) Run(ctx context.Context) int {
	s.defaults()
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		s.Log.Error("the data folder can't be written to: it has to belong to the user the container runs as", "err", err, "uid", os.Getuid())
		return 1
	}
	unlock, err := lock(s.dir)
	if errors.Is(err, ErrRunning) {
		s.Log.Error("another Rackward container is running on this data: stop it first", "data", filepath.Dir(s.DB))
		return 1
	}
	if err != nil { // a network share without locks
		s.Log.Warn("can't tell whether another Rackward runs on this data", "err", err)
	} else {
		defer unlock()
	}
	sum, err := sumOf(s.Image)
	if err != nil {
		s.Log.Error("reading this program", "err", err)
		return 1
	}
	st, err := ReadState(s.dir)
	if err != nil {
		s.Log.Warn("what is known of the version before this one can't be read: starting without it", "err", err)
	}
	if st.Restoring {
		if err := store.FinishRestore(s.DB); err != nil {
			s.Log.Error("putting the database back was cut off, and can't be finished", "err", err)
			return 1
		}
		st.Restoring = false
	}
	if schema, err := store.SchemaOf(ctx, s.DB); err == nil && schema > s.Knows {
		s.Log.Error("this version is older than the one that last used this data, and can't read it. Start the newer version again; or, to go back, "+
			"stop Rackward and run the newer image once with the same volume and: container restore -yes",
			"version", s.Version, "schema", schema, "knows", s.Knows)
		return 1
	}
	good := st.Good
	if good != nil && good.Sum != sum {
		if have, err := sumOf(s.path(*good)); err != nil || have != good.Sum {
			s.Log.Warn("the version kept from before is damaged or gone: it can't be put back", "version", good.Version, "err", err)
			good, st.Good = nil, nil
		}
	}
	switch {
	case good == nil || good.Sum == sum:
		st.Held, st.Trying = false, nil
		s.save(st)
		return s.watch(ctx, s.Image, false, func() { s.keep(ctx, &st, sum) }).code
	case st.Failed != nil && st.Failed.Sum == sum:
		return s.hold(ctx, st)
	case st.Trying != nil && st.Trying.Sum == sum && st.Trying.Starts >= maxStarts:
		return s.goBack(ctx, st, sum, fmt.Sprintf("the container was killed %d times while it started", st.Trying.Starts))
	}
	if st.Trying == nil || st.Trying.Sum != sum {
		st.Trying = &Trying{Sum: sum}
	}
	st.Trying.Starts++
	st.Held = false
	s.save(st)
	s.Log.Info("a new version: the one before it is put back if it doesn't start", "version", s.Version, "before", good.Version)
	r := s.watch(ctx, s.Image, true, func() { s.keep(ctx, &st, sum) })
	switch {
	case r.settled:
		return r.code
	case r.stopped: // by whoever stopped the container: that says nothing about the version
		st.Trying = nil
		s.save(st)
		return r.code
	}
	return s.goBack(ctx, st, sum, r.why)
}

// goBack puts the version and database from before the update back and runs that version, unless something else is wrong.
func (s *Supervisor) goBack(ctx context.Context, st State, sum, why string) int {
	good := s.path(*st.Good)
	s.Log.Error("the new version did not start", "version", s.Version, "why", why)
	if other := s.notItsFault(ctx, good); other != "" {
		s.Log.Error("the version before it wouldn't start either, so it isn't put back: " + other)
		st.Trying = nil
		s.save(st)
		return 1
	}
	st.Restoring = true
	s.save(st)
	if err := s.restore(ctx, good); err != nil {
		s.Log.Error("the version before it can't be put back", "version", st.Good.Version, "err", err)
		st.Restoring = false
		s.save(st)
		return 1
	}
	st.Restoring, st.Trying = false, nil
	st.Failed = &Failed{Version: s.Version, Sum: sum, At: time.Now().UTC()}
	return s.hold(ctx, st)
}

// hold runs the version from before the update in place of the image's.
func (s *Supervisor) hold(ctx context.Context, st State) int {
	st.Held = true
	s.save(st)
	s.Log.Error("running the version from before the update", "version", st.Good.Version, "failed", st.Failed.Version,
		"next", "a newer image is tried by itself; to try this one again: `rackward container retry` in the container, then restart it")
	r := s.watch(ctx, s.path(*st.Good), true, nil)
	if !r.settled && !r.stopped { // then it wasn't the version: the image's own gets another chance at the next start
		s.Log.Error("the version from before the update doesn't start either", "version", st.Good.Version, "why", r.why)
		st.Failed, st.Held = nil, false
		s.save(st)
	}
	return r.code
}

// notItsFault looks for a reason that keeps every version from starting. "" = none found.
func (s *Supervisor) notItsFault(ctx context.Context, good string) string {
	if s.Listen != "" {
		var lc net.ListenConfig
		ln, err := lc.Listen(ctx, "tcp", s.Listen)
		if err != nil {
			return fmt.Sprintf("it can't listen on %s: %v", s.Listen, err)
		}
		_ = ln.Close()
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if out, err := exec.CommandContext(ctx, good, s.Check...).CombinedOutput(); err != nil { //nolint:gosec // G204: the version kept, its checksum compared
		return fmt.Sprintf("it refuses the config too: %v: %s", err, out)
	}
	return ""
}

// restore puts the database's copy from before the update back, when the version before can't use it as it is now.
func (s *Supervisor) restore(ctx context.Context, good string) error {
	schema, err := store.SchemaOf(ctx, s.DB)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	knows, ok := s.KnownBy(ctx, good)
	if !ok {
		return errors.New("it doesn't say which database it knows")
	}
	if schema <= knows {
		return nil
	}
	b, err := store.ReadBackup(s.DB)
	if err != nil {
		return fmt.Errorf("no copy of the database from before the update: %w", err)
	}
	if b.From > knows {
		return fmt.Errorf("the copy of the database (schema %d) is newer than it knows (%d)", b.From, knows)
	}
	if _, err := store.Restore(s.DB); err != nil {
		return err
	}
	s.Log.Info("the database is back as it was before the update", "schema", b.From, "kept", store.AsideFile(s.DB))
	return nil
}

// keep records the running image as the version that works, with a copy of its program.
func (s *Supervisor) keep(ctx context.Context, st *State, sum string) {
	old := st.Good
	st.Failed, st.Trying, st.NotKept = nil, nil, ""
	if old == nil || old.Sum != sum {
		k := Kept{Version: s.Version, Sum: sum, At: time.Now().UTC()}
		if err := s.copyProgram(ctx, k); err != nil {
			// The one from before can't take its place: the database has moved on.
			s.Log.Warn("this version can't be kept, so the next update can't be undone by itself", "err", err)
			st.Good, st.NotKept = nil, err.Error()
		} else {
			st.Good = &k
			s.Log.Info("this version works: it is kept, and put back if an update fails", "version", k.Version)
		}
	}
	if !s.save(*st) {
		return // the state still names the old one
	}
	files, _ := filepath.Glob(filepath.Join(s.dir, "rackward-*"))
	for _, f := range files {
		if st.Good == nil || filepath.Base(f) != st.Good.file() {
			_ = os.Remove(f)
		}
	}
}

func (s *Supervisor) copyProgram(ctx context.Context, k Kept) error {
	in, err := os.Open(s.Image)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.CreateTemp(s.dir, "rackward-new-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(out.Name()) }() // gone already once renamed
	_, err = io.Copy(out, in)
	if err = errors.Join(err, out.Chmod(0o500), out.Sync(), out.Close()); err != nil {
		return err
	}
	// A volume can forbid running programs (noexec): better known now than after a failed update.
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := exec.CommandContext(ctx, out.Name(), "version").Run(); err != nil { //nolint:gosec // G204: the copy just made
		return fmt.Errorf("programs can't be run from the data folder: %w", err)
	}
	return os.Rename(out.Name(), s.path(k))
}

func (s *Supervisor) path(k Kept) string { return filepath.Join(s.dir, k.file()) }

func (s *Supervisor) save(st State) bool {
	if err := writeState(s.dir, st); err != nil {
		s.Log.Warn("saving which version works", "err", err)
		return false
	}
	return true
}

type result struct {
	code    int
	settled bool   // it kept answering for Settle
	stopped bool   // the container was stopped
	why     string // it ended or was stopped before it settled
}

// watch runs bin until it ends. settled is called once it has kept answering for Settle; with limit, one that doesn't
// answer within Ready is stopped.
func (s *Supervisor) watch(ctx context.Context, bin string, limit bool, settled func()) result {
	cmd := exec.Command(bin, s.Args...) //nolint:gosec,noctx // G204: this image's program or the one kept; stopped below, with time to close the database
	cmd.Env = append(os.Environ(), Env+"=1")
	cmd.Stdout, cmd.Stderr = s.Stdout, s.Stderr
	if err := cmd.Start(); err != nil {
		return result{code: 1, why: err.Error()}
	}
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait() // how it ended is in ProcessState
		close(done)
	}()
	began := time.Now()
	tick := time.NewTicker(s.Poll)
	defer tick.Stop()
	var r result
	var since time.Time // it answers since then
	for {
		select {
		case <-done:
			r.code = cmd.ProcessState.ExitCode()
			if r.code < 0 { // killed
				r.code = 1
			}
			r.stopped = ctx.Err() != nil
			if !r.settled {
				r.why = "it ended: " + cmd.ProcessState.String()
				if r.code == 0 && !r.stopped {
					r.code = 1 // "restart: on-failure" has to see it
				}
			}
			return r
		case <-ctx.Done():
			s.end(cmd, done)
			return result{code: max(0, cmd.ProcessState.ExitCode()), settled: r.settled, stopped: true}
		case <-tick.C:
		}
		if r.settled {
			continue
		}
		switch {
		case !s.answers(ctx):
			since = time.Time{}
			if limit && time.Since(began) > s.Ready {
				s.end(cmd, done)
				return result{code: 1, why: fmt.Sprintf("it didn't answer within %s", s.Ready)}
			}
		case since.IsZero():
			since = time.Now()
		case time.Since(since) >= s.Settle:
			r.settled = true
			tick.Reset(time.Hour) // nothing left to ask
			if settled != nil {
				settled()
			}
		}
	}
}

// end asks the program to stop, and kills it when it doesn't.
func (s *Supervisor) end(cmd *exec.Cmd, done <-chan struct{}) {
	_ = cmd.Process.Signal(syscall.SIGTERM)
	select {
	case <-done:
	case <-time.After(s.Stop):
		_ = cmd.Process.Kill()
		<-done
	}
}

// answers asks /healthz, as install.sh does.
func (s *Supervisor) answers(ctx context.Context) bool {
	if s.Listen == "" {
		return true // the config can't be read here: it runs, and that has to do
	}
	host, port, err := net.SplitHostPort(s.Listen)
	if err != nil {
		return true
	}
	if ip := net.ParseIP(host); host == "" || (ip != nil && ip.IsUnspecified()) {
		host = "127.0.0.1"
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+net.JoinHostPort(host, port)+"/healthz", nil)
	if err != nil {
		return false
	}
	req.Host = "localhost"
	resp, err := direct.Do(req)
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

// direct never goes through a proxy named in the environment.
var direct = &http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: 3 * time.Second}

func sumOf(file string) (string, error) {
	f, err := os.Open(file) // #nosec G304 -- Rackward's own program
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// ErrRunning: a Rackward runs on this data.
var ErrRunning = errors.New("rackward is running on this data")

// lock keeps two containers off the same data. It ends with the process.
func lock(dir string) (unlock func(), err error) {
	f, err := os.OpenFile(filepath.Join(dir, "lock"), os.O_CREATE|os.O_RDWR, 0o600) // #nosec G304 -- in the data folder
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil { //nolint:gosec // G115: a file descriptor
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, ErrRunning
		}
		return nil, err
	}
	return func() { _ = f.Close() }, nil
}

// Retry forgets that the image's version failed: it is tried again at the next start. It returns that version, "" when
// none had failed.
func Retry(db string) (string, error) {
	dir := Dir(db)
	st, err := ReadState(dir)
	if err != nil || st.Failed == nil {
		return "", err
	}
	v := st.Failed.Version
	st.Failed, st.Trying = nil, nil
	return v, writeState(dir, st)
}

// Restore puts the database back as it was before the last update that changed it, so that the older version can be
// started. Rackward has to be stopped.
func Restore(db string) (*store.Backup, error) {
	if err := os.MkdirAll(Dir(db), 0o700); err != nil {
		return nil, err
	}
	unlock, err := lock(Dir(db))
	if err != nil {
		return nil, err
	}
	defer unlock()
	st, err := ReadState(Dir(db))
	if err != nil {
		return nil, err
	}
	st.Restoring = true
	if err := writeState(Dir(db), st); err != nil {
		return nil, err
	}
	b, err := store.Restore(db)
	st.Restoring = false
	return b, errors.Join(err, writeState(Dir(db), st))
}
