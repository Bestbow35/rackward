// Package rackward embeds files from the repository root that the binary
// carries: the changelog, shown under What's new (M19, decision 0034), and the
// licenses, printed by `rackward licenses`.
package rackward

import _ "embed"

// Changelog is CHANGELOG.md.
//
//go:embed CHANGELOG.md
var Changelog string
