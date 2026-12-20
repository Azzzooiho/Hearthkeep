// SPDX-License-Identifier: AGPL-3.0-or-later

// Package version holds build information, set at link time with -ldflags.
package version

var (
	// Version is the release version, e.g. "0.1.0". "dev" for local builds.
	Version = "dev"
	// Commit is the git commit the binary was built from.
	Commit = "unknown"
	// Date is the build date in RFC 3339.
	Date = "unknown"
)

// String returns a one-line description of the build.
func String() string {
	return "hearthkeep " + Version + " (commit " + Commit + ", built " + Date + ")"
}
