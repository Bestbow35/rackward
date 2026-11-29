// Package web embeds the built frontend (web/dist) into the binary.
//
// M0 ships a placeholder page (copied from web/placeholder by `make web`);
// from M3 the Vite build writes web/dist.
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// Dist returns the built frontend rooted at dist/.
func Dist() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err) // "dist" is a compile-time constant embedded above
	}
	return sub
}
