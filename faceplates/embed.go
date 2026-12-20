// Package faceplates embeds the built-in port-layout hint files, vendor layout
// rules, per-model panels and looks and model aliases (plan §9, decision 0003). internal/faceplate reads them.
package faceplates

import "embed"

// FS holds <vendor>/<model>.yaml hint files, _rules.yaml, _panels.yaml, _looks.yaml
// and aliases.yaml.
//
//go:embed _rules.yaml _panels.yaml _looks.yaml aliases.yaml */*.yaml
var FS embed.FS
