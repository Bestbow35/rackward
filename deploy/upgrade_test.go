package deploy

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The root helper's run (install.sh --run-upgrade-request, decision 0042),
// against a scratch copy of the installer: its data directory and binary are
// moved into a temporary directory, and id, systemctl, runuser and curl are
// stand-ins, so nothing on this machine is touched.
func TestUpgradeRequest(t *testing.T) {
	sh, err := os.ReadFile("install.sh")
	if err != nil {
		t.Fatal(err)
	}
	const stubOK = "#!/usr/bin/env bash\necho \"$@\" >\"$STUB_ARGS\"\n"
	const stubFails = stubOK + "printf '\\033[31merror:\\033[0m the new version did not start\\n' >&2\nexit 1\n"

	for _, c := range []struct {
		name, request, stub string
		badSum              bool
		want                string // the answer
		ran, fetched        bool
	}{
		{name: "newer release", request: "v1.10.0\n", stub: stubOK, want: "ok v1.10.0", ran: true, fetched: true},
		{name: "it fails", request: "v1.10.0\n", stub: stubFails, want: "failed v1.10.0 the new version did not start", ran: true, fetched: true},
		{name: "checksum", request: "v1.10.0\n", stub: stubOK, badSum: true, want: "failed v1.10.0 checksum mismatch for install.sh", fetched: true},
		{name: "no such release", request: "v3.0.0\n", want: "failed v3.0.0 the release couldn't be downloaded", fetched: true},
		{name: "older", request: "v1.8.9\n", stub: stubOK, want: "failed v1.8.9 not newer than the installed 1.9.0"},
		{name: "the same", request: "v1.9.0\n", stub: stubOK, want: "failed v1.9.0 not newer than the installed 1.9.0"},
		{name: "a command", request: "v2.0.0; touch /tmp/x\n", stub: stubOK, want: "failed - the request isn't a release version"},
		{name: "two lines", request: "v2.0.0\nv3.0.0\n", stub: stubOK, want: "failed - the request isn't a release version"},
		{name: "a branch", request: "main\n", stub: stubOK, want: "failed - the request isn't a release version"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			path := func(p ...string) string { return filepath.Join(append([]string{dir}, p...)...) }
			write := func(name, content string, mode os.FileMode) {
				t.Helper()
				if err := os.MkdirAll(filepath.Dir(path(name)), 0o750); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path(name), []byte(content), mode); err != nil {
					t.Fatal(err)
				}
			}
			script := string(sh)
			for old, repl := range map[string]string{
				"\nDATA=/var/lib/rackward\n":      "\nDATA=" + path("data") + "\n",
				"\nBIN=/usr/local/bin/rackward\n": "\nBIN=" + path("rackward") + "\n",
			} {
				if strings.Count(script, old) != 1 {
					t.Fatalf("install.sh: %q not found once: not running it", old)
				}
				script = strings.Replace(script, old, repl, 1)
			}
			write("install.sh", script, 0o700)
			write("rackward", "#!/bin/sh\necho 'rackward v1.9.0 (built x, database schema 33)'\n", 0o700)
			write("bin/id", "#!/bin/sh\necho 0\n", 0o700)
			write("bin/systemctl", "#!/bin/sh\necho \"$@\" >>'"+path("systemctl.log")+"'\n", 0o700)
			write("bin/runuser", "#!/bin/sh\n[ \"$1 $2 $3\" = '-u rackward --' ] || exit 99\nshift 3\nexec \"$@\"\n", 0o700)
			write("bin/curl", "#!/usr/bin/env bash\nwhile [ $# -gt 1 ]; do [ \"$1\" = -o ] && dest=\"$2\"; shift; done\n"+
				"echo \"$1\" >>'"+path("curl.log")+"'\ncp '"+path("release")+"'/\"${1#*/download/}\" \"$dest\"\n", 0o700)
			if c.stub != "" {
				sum := sha256.Sum256([]byte(c.stub))
				if c.badSum {
					sum[0]++
				}
				write("release/v1.10.0/install.sh", c.stub, 0o600)
				write("release/v1.10.0/SHA256SUMS", hex.EncodeToString(sum[:])+"  install.sh\n", 0o600)
			}
			write("data/upgrade.request", c.request, 0o600)

			cmd := exec.Command("bash", path("install.sh"), "--run-upgrade-request")
			cmd.Env = []string{"PATH=" + path("bin") + ":/usr/bin:/bin", "STUB_ARGS=" + path("stub.args"), "TMPDIR=" + dir}
			out, _ := cmd.CombinedOutput()

			got, err := os.ReadFile(path("data/upgrade.result"))
			if err != nil || strings.TrimSpace(string(got)) != c.want {
				t.Errorf("answer %q (%v), want %q\n%s", got, err, c.want, out)
			}
			if _, err := os.Stat(path("data/upgrade.request")); !os.IsNotExist(err) {
				t.Error("the request is still there: the path unit would start again")
			}
			args, err := os.ReadFile(path("stub.args"))
			if ran := err == nil; ran != c.ran {
				t.Errorf("release installer ran: %v, want %v\n%s", ran, c.ran, out)
			} else if ran && strings.TrimSpace(string(args)) != "--version v1.10.0 --allow-upgrades" {
				t.Errorf("installer args %q", args)
			}
			urls, err := os.ReadFile(path("curl.log"))
			if fetched := err == nil; fetched != c.fetched {
				t.Errorf("downloaded: %s, want download %v", urls, c.fetched)
			}
			if c.fetched && !strings.HasPrefix(string(urls), "https://github.com/Bestbow35/rackward/releases/download/v") {
				t.Errorf("downloaded from %s", urls)
			}
			if calls, err := os.ReadFile(path("systemctl.log")); err == nil {
				t.Errorf("the request run itself touched services: %s", calls)
			}
		})
	}
}
