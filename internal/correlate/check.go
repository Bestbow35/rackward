package correlate

import (
	"fmt"
	"sort"
	"strings"
)

// Duplicates reports devices that still share a strong identifier (serial or
// MAC) after merging — i.e. a merge that was vetoed or missed. Zero is the
// M1 gate's requirement.
func Duplicates(r *Result) []string {
	seen := map[string][]string{}
	for i := range r.Devices {
		d := &r.Devices[i]
		if s := serial(d); s != "" {
			seen["serial "+s] = append(seen["serial "+s], d.ID)
		}
		for _, m := range d.MACs {
			seen["MAC "+m] = append(seen["MAC "+m], d.ID)
		}
	}
	var out []string
	for k, ids := range seen {
		if len(ids) > 1 {
			sort.Strings(ids)
			out = append(out, fmt.Sprintf("%s on %s", k, strings.Join(ids, ", ")))
		}
	}
	sort.Strings(out)
	return out
}
