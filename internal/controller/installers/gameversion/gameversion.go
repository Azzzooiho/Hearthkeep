// SPDX-License-Identifier: AGPL-3.0-or-later

// Package gameversion describes the versions of a game a server can run,
// the way the version picker shows them.
package gameversion

// GameVersion is one entry of the picker.
type GameVersion struct {
	// ID is what the version setting is set to.
	ID string `json:"id"`
	// Label is shown instead of ID when set.
	Label string `json:"label,omitempty"`
	// Group gathers versions of one major release, such as "1.21". Lists
	// too short to need grouping leave it empty.
	Group string `json:"group,omitempty"`
	// Experimental versions (snapshots, betas) are hidden until asked for.
	Experimental bool `json:"experimental,omitempty"`
	// Unsupported says why the chosen server type cannot run this version.
	Unsupported string `json:"unsupported,omitempty"`
	// Popular marks the version most plugins or mods support.
	Popular bool `json:"popular,omitempty"`
}

// VersionList is what a server type offers, newest first.
type VersionList struct {
	// Latest is the version "latest" installs today: the newest one that
	// is stable for the server type.
	Latest   string        `json:"latest"`
	Versions []GameVersion `json:"versions"`
}
