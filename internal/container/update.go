package container

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/safe"
	"github.com/Bestbow35/rackward/internal/updates"
)

// Updating from the app (decision 0168): Rackward writes the release it wants, as it does for install.sh's helper
// (0164), and the Supervisor downloads it into the data folder and runs it in place of the image's own version.

// HelperEnv tells Rackward whether its Supervisor installs what it asks for: HelperOn, HelperOff (it could, but the
// container's owner hasn't allowed it), or "" (not now).
const HelperEnv = "RACKWARD_CONTAINER_HELPER"

// What HelperEnv can say.
const (
	HelperOn  = "on"
	HelperOff = "off"
)

// Releases is where the official releases are.
const Releases = "https://github.com/Bestbow35/rackward/releases/download"

const (
	fetchTimeout = 10 * time.Minute
	maxProgram   = 500 << 20
	maxSums      = 1 << 20
)

var releaseTag = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+$`)

// RequestFile is where Rackward writes the release it wants, for a database at db; ResultFile is what came of it:
// "ok <tag>" or "failed <tag> <reason>".
func RequestFile(db string) string { return filepath.Join(Dir(db), "update.request") }

// ResultFile is the answer to RequestFile.
func ResultFile(db string) string { return filepath.Join(Dir(db), "update.result") }

// program is a Rackward that can be run: the image's own or an installed release.
type program struct {
	path, version, sum string
	knows              int64 // the newest database schema
	installed          bool
}

// choose is what to run: the release installed from the app, as long as it is whole and the image is the one it was
// installed over; else the image's own version.
func (s *Supervisor) choose(ctx context.Context, st *State, image program) program {
	for st.Installed != nil {
		in := *st.Installed
		why := ""
		if in.Image != image.sum {
			why = "the container has another image now, so that one's own version runs"
		} else if sum, err := sumOf(s.file(in.Sum)); err != nil || sum != in.Sum {
			why = "it is damaged or gone"
		} else if knows, ok := s.KnownBy(ctx, s.file(in.Sum)); !ok {
			why = "it can't be run from the data folder"
		} else {
			return program{path: s.file(in.Sum), version: in.Version, sum: in.Sum, knows: knows, installed: true}
		}
		s.Log.Warn("the release installed from the app isn't used: "+why, "version", in.Version, "image", image.version)
		st.Installed = nil
		if p := st.Pending; p != nil {
			st.Pending = nil
			if in.Image == image.sum {
				st.Installed = p.Before
			}
			s.answer("failed", in.Version, why)
		}
		s.save(*st)
	}
	return image
}

// asked takes the request, if there is one: the release wanted, or why it isn't installed.
func (s *Supervisor) asked(st *State, p program) (tag string, found bool, err error) {
	name := RequestFile(s.DB)
	fi, err := os.Lstat(name)
	if err != nil {
		return "", false, nil //nolint:nilerr // none
	}
	var b []byte
	if fi.Mode().IsRegular() && fi.Size() <= 64 {
		b, _ = os.ReadFile(name) // #nosec G304 -- Rackward's own file in its data folder
	}
	if err := os.Remove(name); err != nil { // first, or it would be asked for without end
		return "", false, nil //nolint:nilerr // it can't be taken: Rackward gives up on it
	}
	tag = strings.TrimSpace(string(b))
	switch {
	case !releaseTag.MatchString(tag):
		return "-", true, errors.New("the request isn't a release version")
	case updates.Compare(p.version, tag) >= 0:
		return tag, true, fmt.Errorf("not newer than %s, which runs", p.version)
	case st.Good == nil || st.Good.Sum != p.sum:
		return tag, true, errors.New("the version that runs couldn't be kept, so there would be no way back")
	}
	if sum, err := sumOf(s.path(*st.Good)); err != nil || sum != st.Good.Sum {
		return tag, true, errors.New("the copy kept of the version that runs is damaged, so there would be no way back")
	}
	return tag, true, nil
}

// fetch downloads a release's program into the data folder and checks it: its checksum, that it runs here, and that it
// is the version asked for.
func (s *Supervisor) fetch(ctx context.Context, tag string) (sum string, err error) {
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	name := "rackward-linux-" + runtime.GOARCH
	var sums strings.Builder
	if err := s.get(ctx, tag, "SHA256SUMS", &sums, maxSums); err != nil {
		return "", err
	}
	want := ""
	for l := bufio.NewScanner(strings.NewReader(sums.String())); l.Scan(); {
		if f := strings.Fields(l.Text()); len(f) == 2 && strings.TrimPrefix(f[1], "*") == name {
			want = f[0]
		}
	}
	if len(want) != 64 {
		return "", fmt.Errorf("the release has no checksum for %s", name)
	}
	out, err := os.CreateTemp(s.dir, "rackward-new-*")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.Remove(out.Name()) }() // gone already once renamed
	h := sha256.New()
	err = s.get(ctx, tag, name, io.MultiWriter(out, h), maxProgram)
	if err = errors.Join(err, out.Chmod(0o500), out.Sync(), out.Close()); err != nil {
		return "", err
	}
	sum = hex.EncodeToString(h.Sum(nil))
	if sum != want {
		return "", fmt.Errorf("checksum mismatch for %s", name)
	}
	vctx, vcancel := context.WithTimeout(ctx, 30*time.Second)
	defer vcancel()
	says, err := exec.CommandContext(vctx, out.Name(), "version").Output() //nolint:gosec // G204: the release just checked
	if err != nil {
		return "", fmt.Errorf("it can't be run from the data folder: %w", err)
	}
	if f := strings.Fields(string(says)); len(f) < 2 || f[1] != tag {
		return "", errors.New("it says it is another version")
	}
	if err := os.Rename(out.Name(), s.file(sum)); err != nil {
		return "", err
	}
	return sum, nil
}

// get reads one file of a release.
func (s *Supervisor) get(ctx context.Context, tag, name string, to io.Writer, limit int64) error {
	fail := func(why any) error { return fmt.Errorf("the release couldn't be downloaded (%s: %v)", name, why) }
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.Releases+"/"+tag+"/"+name, nil)
	if err != nil {
		return fail(err)
	}
	req.Header.Set("User-Agent", "rackward")
	resp, err := releases.Do(req)
	if err != nil {
		var u *url.Error // it repeats the address
		if errors.As(err, &u) {
			err = u.Err
		}
		return fail(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fail(resp.Status)
	}
	n, err := io.Copy(to, io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return fail(err)
	}
	if n > limit {
		return fail("too large")
	}
	return nil
}

// releases downloads. An address that is https stays it; how long all of it may take is fetchTimeout.
var releases = &http.Client{Timeout: fetchTimeout, CheckRedirect: func(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("too many redirects")
	}
	if via[0].URL.Scheme == "https" && req.URL.Scheme != "https" {
		return errors.New("led to an address without https")
	}
	return nil
}}

// install makes a release that was fetched the one to run at the next start.
func (s *Supervisor) install(st *State, image program, tag, sum string) error {
	before := *st
	st.Pending = &Pending{Before: st.Installed}
	st.Installed = &Installed{Version: tag, Sum: sum, Image: image.sum, ImageVersion: image.version, At: time.Now().UTC()}
	st.Trying = nil
	if !s.save(*st) {
		*st = before
		return errors.New("the data folder can't be written to")
	}
	return nil
}

// answer tells Rackward what came of its request.
func (s *Supervisor) answer(state, tag, why string) {
	line := strings.Join(strings.Fields(state+" "+tag+" "+why), " ")
	if state == "failed" {
		s.Log.Error("the update asked for in the app didn't work", "version", tag, "why", why)
	} else {
		s.Log.Info("the update asked for in the app is installed", "version", tag)
	}
	f, err := os.CreateTemp(s.dir, "result-*")
	if err == nil {
		defer func() { _ = os.Remove(f.Name()) }() // gone already once renamed
		_, err = f.WriteString(line + "\n")
		if err = errors.Join(err, f.Close()); err == nil {
			err = os.Rename(f.Name(), ResultFile(s.DB))
		}
	}
	if err != nil {
		s.Log.Warn("telling Rackward about it", "err", err)
	}
}

// UseImage makes the image's own version run again at the next start, in place of a release installed from the app. It
// returns that release, "" when there is none.
func UseImage(db string) (string, error) {
	st, err := ReadState(Dir(db))
	if err != nil || st.Installed == nil {
		return "", err
	}
	v := st.Installed.Version
	st.Installed, st.Pending = nil, nil
	return v, writeState(Dir(db), st)
}

// updater does the updates one running version asks for. A nil one does nothing.
type updater struct {
	s        *Supervisor
	st       *State
	p, image program

	got    chan fetched // a download is under way
	tag    string
	cancel context.CancelFunc
}

type fetched struct {
	sum string
	err error
}

func (s *Supervisor) updater(st *State, p, image program) *updater {
	return &updater{s: s, st: st, p: p, image: image}
}

// says is HelperEnv for the version that runs.
func (u *updater) says() string {
	switch {
	case u == nil:
		return ""
	case u.s.Updates:
		return HelperOn
	}
	return HelperOff
}

func (u *updater) fetched() <-chan fetched {
	if u == nil {
		return nil
	}
	return u.got
}

// look takes a request and starts the download, while the version that asked runs on.
func (u *updater) look(ctx context.Context) {
	if u == nil || !u.s.Updates || u.got != nil {
		return
	}
	tag, found, err := u.s.asked(u.st, u.p)
	if !found {
		return
	}
	if err != nil {
		u.s.answer("failed", tag, err.Error())
		return
	}
	u.s.Log.Info("downloading the release asked for in the app", "version", tag)
	ctx, cancel := context.WithCancel(ctx)
	got := make(chan fetched, 1)
	u.tag, u.got, u.cancel = tag, got, cancel
	go func() {
		var f fetched
		if err := safe.Do(u.s.Log, "update download", func() error {
			var err error
			f.sum, err = u.s.fetch(ctx, tag)
			return err
		}); err != nil {
			f.err = err
		}
		got <- f
	}()
}

// finish installs what was downloaded. True: it is to be run now.
func (u *updater) finish(f fetched) bool {
	u.cancel()
	u.got = nil
	err := f.err
	if err == nil {
		err = u.s.install(u.st, u.image, u.tag, f.sum)
	}
	if err != nil {
		u.s.answer("failed", u.tag, err.Error())
		return false
	}
	return true
}

// stop ends a download when the version that asked for it is gone.
func (u *updater) stop() {
	if u == nil || u.got == nil {
		return
	}
	u.cancel()
	<-u.got
	u.got = nil
	u.s.answer("failed", u.tag, "Rackward was stopped before it was downloaded")
}
