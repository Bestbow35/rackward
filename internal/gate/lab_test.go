package gate_test

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/Bestbow35/rackward/internal/correlate"
	"github.com/Bestbow35/rackward/internal/gate"
)

// TestLabGate is the real M1 gate: it grades `rackward links -json` output
// from the live lab against the physical answer key. Both files are
// gitignored; the test skips when either is missing. Run with `make gate`.
//
//	RACKWARD_GATE_KEY    answer key   (default ../../lab/expected-topology.yaml)
//	RACKWARD_GATE_LINKS  links -json  (default ../../lab/links.json)
func TestLabGate(t *testing.T) {
	keyPath := envOr("RACKWARD_GATE_KEY", "../../lab/expected-topology.yaml")
	linksPath := envOr("RACKWARD_GATE_LINKS", "../../lab/links.json")
	key, err := gate.Load(keyPath)
	if err != nil {
		t.Skipf("no answer key: %v", err)
	}
	st, err := os.Stat(linksPath)
	if err != nil {
		t.Skipf("no links output (run: rackward links -json > %s): %v", linksPath, err)
	}
	b, err := os.ReadFile(linksPath)
	if err != nil {
		t.Fatal(err)
	}
	var res correlate.Result
	if err := json.Unmarshal(b, &res); err != nil {
		t.Fatalf("%s: %v", linksPath, err)
	}
	t.Logf("grading %s (written %s) against %s", linksPath, st.ModTime().Format("2006-01-02 15:04:05"), keyPath)
	report(t, key, gate.Compare(key, &res))
}

func report(t *testing.T, key *gate.Key, rep *gate.Report) {
	t.Helper()
	for _, l := range rep.Lines {
		t.Log(l)
	}
	t.Log(rep.Summary(key))
	if !rep.Passed(key) {
		t.Fail()
	}
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
