// SPDX-License-Identifier: AGPL-3.0-or-later

// Package templates holds the built-in game templates, one directory per
// game with a template.yaml. They are embedded in the binary. See
// docs/templates.md for the format.
package templates

import (
	"embed"
	"io/fs"
)

//go:embed */template.yaml
var files embed.FS

// FS returns the built-in templates.
func FS() fs.FS { return files }
