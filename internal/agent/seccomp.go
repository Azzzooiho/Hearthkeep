// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"bytes"
	_ "embed"
	"encoding/json"
)

// steamcmdSeccomp is Docker's default seccomp profile with one more
// system call allowed: socketcall. SteamCMD is a 32-bit program, and
// 32-bit x86 programs reach the network through socketcall. Docker's
// default profile allows only the newer socket call (so that it can
// filter socket families), so SteamCMD believes it is offline: "Steamcmd
// needs to be online to update". Only SteamCMD tasks get this profile.
//
// The file is a copy of
// https://raw.githubusercontent.com/moby/profiles/main/seccomp/default.json
// (Apache-2.0, fetched December 2026) with the socketcall rule appended
// at the end. See docs/decisions.md (D47).
//
//go:embed seccomp_steamcmd.json
var steamcmdSeccompJSON []byte

// steamcmdSeccomp is the profile as Docker's API takes it: compact JSON
// in a "seccomp=" security option.
var steamcmdSeccomp = func() string {
	var b bytes.Buffer
	if err := json.Compact(&b, steamcmdSeccompJSON); err != nil {
		panic("agent: invalid seccomp_steamcmd.json: " + err.Error())
	}
	return b.String()
}()
