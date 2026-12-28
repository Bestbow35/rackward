package deploy

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// How long install.sh waits for a new version (decision 0167): 30 tries, and
// the time the app takes to change the database doesn't count. Its own
// functions run here, with stand-ins for the service and the clock.
func TestWaitHealthy(t *testing.T) {
	sh, err := os.ReadFile("install.sh")
	if err != nil {
		t.Fatal(err)
	}
	from, to := strings.Index(string(sh), "\nupdating() {"), strings.Index(string(sh), "\nif [ \"$UPGRADE\" -eq 1 ]; then\n\tsay \"Restarting rackward\"")
	if from < 0 || to < from {
		t.Fatal("install.sh: updating and wait_healthy not found")
	}
	const done, busy = `{"to_schema": 2}`, "{\n  \"unfinished\": true\n}"
	for _, c := range []struct {
		name string
		// Shell, run at every second T: what the app does then.
		app  string
		want string // healthy or not, and after how many seconds
	}{
		{"starts", `[ $T -ge 3 ] && UP=1`, "yes 3"},
		{"never answers", ``, "no 30"},
		{"ended for good", `[ $T -ge 2 ] && FAILED=1`, "no 2"},
		{"a large database", `record "$BUSY"; [ $T -ge 200 ] && record "$DONE"; [ $T -ge 205 ] && UP=1`, "yes 205"},
		{"still copying it", `[ $T -lt 100 ] && copying || record "$DONE"; [ $T -ge 105 ] && UP=1`, "yes 105"},
		{"updated, but doesn't start", `record "$BUSY"; [ $T -ge 200 ] && record "$DONE"`, "no 230"},
		{"never gets done", `record "$BUSY"`, "no 630"},
		{"ends and starts again", `record "$BUSY"; PID=$((100 + T / 6))`, "no 36"},
		{"an upgrade from before", `record "$DONE"`, "no 30"},
		{"a database in a folder of its own", `INFO="storage ./data/rackward.db"; DB="$DATA/data/rackward.db"; record "$BUSY"; [ $T -ge 200 ] && record "$DONE"; [ $T -ge 205 ] && UP=1`, "yes 205"},
		{"a database elsewhere", `INFO="storage $DATA/my lab/r.db"; DB="$DATA/my lab/r.db"; record "$BUSY"; [ $T -ge 200 ] && record "$DONE"; [ $T -ge 205 ] && UP=1`, "yes 205"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			script := `set -euo pipefail
DATA="$1"; DB="$DATA/rackward.db"; INFO="auth password
storage $DB"; T=0; UP=0; FAILED=0; PID=100
unset SECONDS; SECONDS=0 # bash's own keeps counting real time; once unset it is a variable like any other
BUSY='` + busy + `'; DONE='` + done + `'
record() { mkdir -p "$(dirname "$DB")"; : >"$DB.pre-upgrade"; printf '%s\n' "$1" >"$DB.pre-upgrade.json"; }
copying() { : >"$DB.pre-upgrade"; }
app() { ` + c.app + `
:; }
say() { :; }
sleep() { T=$((T + 1)); SECONDS=$T; app; }
healthy() { [ "$UP" = 1 ]; }
systemctl() { case "$1" in is-failed) [ "$FAILED" = 1 ] ;; show) echo "$PID" ;; *) exit 99 ;; esac; }
` + string(sh[from:to]) + `
app
if wait_healthy 30; then echo "yes $T"; else echo "no $T"; fi
`
			file := filepath.Join(dir, "wait.sh")
			if err := os.WriteFile(file, []byte(script), 0o600); err != nil {
				t.Fatal(err)
			}
			out, err := exec.Command("bash", file, dir).CombinedOutput() //nolint:gosec,noctx // G204: the script above
			if got := strings.TrimSpace(string(out)); err != nil || got != c.want {
				t.Errorf("%q (%v), want %q", got, err, c.want)
			}
		})
	}
}
