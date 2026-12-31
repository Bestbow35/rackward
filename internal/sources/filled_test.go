package sources

import (
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/config"
)

// Every source's form, filled in the way its examples show, is accepted. A
// kind nobody can add is otherwise only found by the person trying to.
func TestFilledFormsAreAccepted(t *testing.T) {
	check := func(t *testing.T, kind string, m map[string]any) {
		t.Helper()
		_, problems, _, err := config.OneCollector(kind, m)
		if err != nil || len(problems) > 0 {
			t.Errorf("%s %v: %v %v", kind, m["url"], err, problems)
		}
	}
	for _, k := range Kinds() {
		m := map[string]any{"name": k.Kind, "enabled": true}
		for _, f := range k.Fields {
			example, _, _ := strings.Cut(f.Placeholder, " ")
			switch {
			case f.Type == "bool", f.Name == "cert_sha256": // filled in by the certificate check, if at all
			case f.Default != nil:
				m[f.Name] = f.Default
			case f.Secret:
				m[f.Name] = "a-long-secret"
			case example != "":
				m[f.Name] = example
			case f.Type == "select":
			default:
				m[f.Name] = "rackward"
			}
		}
		check(t, collectorKind(k.Kind), m) // a preset is read by its collector (decision 0060)
		// A status file can also be a path on this host.
		if k.Kind == "backup_status" {
			delete(m, "username")
			delete(m, "password")
			check(t, k.Kind, m)
			m["url"] = "file:///var/lib/backup/status.json"
			check(t, k.Kind, m)
		}
	}
}
