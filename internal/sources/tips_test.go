package sources

import (
	"slices"
	"strings"
	"testing"
)

// Every source reached at a web address says what a failed Test means, once,
// and listing the kinds twice doesn't pile the same tips up.
func TestAddressTips(t *testing.T) {
	count := func(k KindSpec, part string) int {
		n := 0
		for _, s := range k.Guide.Tips {
			if strings.Contains(s, part) {
				n++
			}
		}
		return n
	}
	Kinds()
	for _, k := range Kinds() {
		has := func(name string) bool {
			return slices.ContainsFunc(k.Fields, func(f Field) bool { return f.Name == name })
		}
		want := func(yes bool) int {
			if yes {
				return 1
			}
			return 0
		}
		if got := count(k, "nothing listens on that port"); got != want(has("url")) {
			t.Errorf("%s: %d \"connection refused\" tips", k.Kind, got)
		}
		if got := count(k, "x509"); got != want(has("url") && has("insecure")) {
			t.Errorf("%s: %d certificate tips", k.Kind, got)
		}
		if got := count(k, "like the example"); got != want(has("url") && k.Kind != "backup_status") {
			t.Errorf("%s: %d address tips", k.Kind, got)
		}
	}
}
