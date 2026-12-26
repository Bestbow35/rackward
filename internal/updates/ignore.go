package updates

import "slices"

// Ignore is an update the user doesn't want to hear about (decision 0135).
// Always: whatever comes. Else what was known when they said so: anything
// newer than that shows again.
type Ignore struct {
	Always bool     `json:"always,omitempty"`
	Latest string   `json:"latest,omitempty"` // Item.offer
	CVEs   []string `json:"cves,omitempty"`
}

// How an item is ignored (Item.Ignored).
const (
	IgnoredAlways  = "always"
	IgnoredVersion = "version" // until something newer is known
)

// offer names what is offered, so that a rebuilt image under the same tag
// counts as something new.
func (it *Item) offer() string {
	if it.Status != Outdated {
		return ""
	}
	return it.Latest + "@" + it.digest
}

// IgnoreNow is an Ignore of everything known about the item now.
func (it *Item) IgnoreNow() Ignore {
	ig := Ignore{Latest: it.offer()}
	for _, c := range it.CVEs {
		ig.CVEs = append(ig.CVEs, c.ID)
	}
	return ig
}

func (ig Ignore) covers(it *Item) string {
	if ig.Always {
		return IgnoredAlways
	}
	if o := it.offer(); o != "" && o != ig.Latest {
		return ""
	}
	for _, c := range it.CVEs {
		if !slices.Contains(ig.CVEs, c.ID) {
			return ""
		}
	}
	if it.Status != Outdated && len(it.CVEs) == 0 {
		return "" // nothing left to ignore
	}
	return IgnoredVersion
}

// MarkIgnored sets Item.Ignored on what the user doesn't want to hear about.
func MarkIgnored(items []Item, ignored map[string]Ignore) []Item {
	for i := range items {
		if ig, ok := ignored[items[i].Key]; ok {
			items[i].Ignored = ig.covers(&items[i])
		}
	}
	return items
}
