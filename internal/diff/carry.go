package diff

// The two ways a source's per-source data (routes, routers, DNS, backups,
// storage, updates) is carried from one cycle to the next. This cycle's items
// are always kept; carry adds the previous cycle's items whose source keep
// says still holds them.
//
//   - failedKeeps (routes, routers, DNS): a source that answered replaced its
//     own; one that failed keeps its last.
//   - unreportedKeeps (backups, storage, updates: read with health, so not
//     every run reports them): a source that reported replaced its own; one
//     that ran without reporting any, or failed, keeps its last; one no longer
//     configured loses them.

// carry appends to out the items of prev whose source keep holds.
func carry[T any](out, prev []T, source func(*T) string, keep func(source string) bool) []T {
	for i := range prev {
		if keep(source(&prev[i])) {
			out = append(out, prev[i])
		}
	}
	return out
}

// failedKeeps holds for a source that failed this cycle.
func (d *differ) failedKeeps(source string) bool { return d.o.Failed[source] }

// unreportedKeeps holds for a source that reported nothing this cycle
// (reported) but ran or failed.
func (d *differ) unreportedKeeps(reported map[string]bool) func(string) bool {
	return func(source string) bool {
		_, ran := d.res.Collectors[source]
		return !reported[source] && (ran || d.o.Failed[source])
	}
}
