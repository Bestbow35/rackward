// Package gear embeds the gear library: one file per exact model with its
// ports as they sit on the device, the add-on parts, and the specs the files
// are tested against (decision 0117). internal/gear reads them.
package gear

import "embed"

// FS holds <brand>/<model>.yaml, parts.yaml and specs.yaml.
//
//go:embed parts.yaml specs.yaml */*.yaml
var FS embed.FS
