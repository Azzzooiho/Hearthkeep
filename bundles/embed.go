// SPDX-License-Identifier: AGPL-3.0-or-later

// Package bundles holds the plugin bundles: sets of plugins that were run
// together on real Paper servers. See docs/bundles.md for the format.
package bundles

import (
	"embed"
	"io/fs"
)

//go:embed *.yaml
var files embed.FS

// FS returns the built-in bundles.
func FS() fs.FS { return files }
