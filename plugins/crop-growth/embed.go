// SPDX-License-Identifier: AGPL-3.0-or-later

// Package cropgrowth embeds the built crop growth plugin
// (plugins/crop-growth/dist). Build it with `make plugin` before
// `go build`; without it the panel says that the plugin is missing.
package cropgrowth

import "embed"

//go:embed all:dist
var dist embed.FS

// File is the plugin's file name on a game server.
const File = "hearthkeep-crops.jar"

// Jar returns the plugin, or nil when this build has none.
func Jar() []byte {
	b, err := dist.ReadFile("dist/" + File)
	if err != nil {
		return nil
	}
	return b
}
