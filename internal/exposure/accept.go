package exposure

import (
	"strconv"
	"time"
)

// Accepted is the user's word that an exposure is meant to be there (decision 0141).
type Accepted struct {
	Level  string // as graded then: danger | warning
	Target string // Item.Target then
	Note   string
	By     string // the account ("" = none, or no login)
	At     time.Time
}

// Target is where an item leads: an address and port, or a backend.
func (it Item) Target() string {
	if it.TargetIP == "" {
		return it.Backend
	}
	return it.TargetIP + ":" + strconv.Itoa(it.TargetPort)
}

// Covers says whether the word still holds: the item leads where it did and is graded no worse.
func (a Accepted) Covers(it Item, level string) bool {
	return it.Target() == a.Target && Rank(level) <= Rank(a.Level)
}
