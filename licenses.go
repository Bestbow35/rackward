package rackward

import _ "embed"

// License is LICENSE, the license Rackward is distributed under.
//
//go:embed LICENSE
var License string

// ThirdPartyNotices is THIRD_PARTY_NOTICES.txt: the licenses of the software
// built into the binary, written by `make notices`.
//
//go:embed THIRD_PARTY_NOTICES.txt
var ThirdPartyNotices string
