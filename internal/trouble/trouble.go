// SPDX-License-Identifier: AGPL-3.0-or-later

// Package trouble has words for technical errors that people meet.
package trouble

import (
	"context"
	"errors"
	"regexp"
	"strings"

	"github.com/azzzooiho/hearthkeep/internal/say"
)

var (
	// A web address in an error, up to its host. Docker's own socket
	// (http://%2Fvar%2Frun…) is not one.
	site = regexp.MustCompile(`https?://([A-Za-z0-9.-]+)(?::\d+)?(?:[/?":\s]|$)`)
	// What Go says when a website could not be reached.
	unreached = regexp.MustCompile(`dial tcp|no such host|connection refused|connection reset|network is unreachable|no route to host|i/o timeout|TLS handshake|context deadline exceeded|Client\.Timeout|unexpected EOF|: EOF`)
	// What the installers say when a website answered with an error of its own.
	siteTrouble = regexp.MustCompile(`HTTP (?:429|5\d\d)`)
)

// Words gives words for the technical errors that people meet most: a website
// that cannot be reached or has trouble, and a full disk. It is nil for any
// other error. It reads the text, because errors of the agent arrive as text.
func Words(err error) error {
	if err == nil || errors.Is(err, context.Canceled) {
		return nil
	}
	text := err.Error()
	if strings.Contains(text, "no space left on device") {
		return say.New("The disk of this machine is full. Delete old backups or servers you no longer need, then try again")
	}
	if strings.Contains(text, "the disk is almost full") {
		return say.New("The disk of this machine is almost full, so this was stopped before the running worlds are in danger. Delete old backups or servers you no longer need, then try again")
	}
	host := ""
	if m := site.FindStringSubmatch(text); m != nil {
		host = m[1]
	}
	switch {
	case host == "":
		return nil
	case unreached.MatchString(text):
		return say.Errorf("Hearthkeep could not reach %s. Check that this machine is connected to the internet, then try again", host)
	case siteTrouble.MatchString(text):
		return say.Errorf("The website %s has a problem right now. Try again in a few minutes", host)
	}
	return nil
}
