// SPDX-License-Identifier: AGPL-3.0-or-later

// Package web embeds the built React UI (web/dist). Build it with
// `make web` before `go build`; without it the panel serves a notice page.
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// Dist returns the built UI files.
func Dist() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err)
	}
	return sub
}
