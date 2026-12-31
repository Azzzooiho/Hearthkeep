// SPDX-License-Identifier: AGPL-3.0-or-later

package tunnels

import (
	"errors"

	"github.com/azzzooiho/hearthkeep/internal/say"
)

var words = map[Problem]error{
	ProblemPaid:       say.New("playit.gg only does this with its paid plan (Premium). The free plan does not carry this kind of game."),
	ProblemLimit:      say.New("Your playit.gg account has no room for another tunnel. Switch one off that you do not need, here or on playit.gg."),
	ProblemUnverified: say.New("playit.gg wants you to confirm your email address first. Open playit.gg, sign in and follow the message there."),
	ProblemKey:        say.New("playit.gg does not know this machine any more, probably because it was removed there. Disconnect the account here and connect it again."),
	ProblemReadOnly:   say.New("playit.gg does not let this machine make addresses. Disconnect the account here and connect it again."),
	ProblemDescribe:   say.New("playit.gg wants to know what this address is for. Open it in your list on playit.gg and write down the name of the game."),
	ProblemDisabled:   say.New("This tunnel is switched off on playit.gg. Switch it on there, or switch it off and on again here."),
	ProblemFlagged:    say.New("playit.gg blocked this. Sign in on playit.gg to see why."),
	ProblemOffline:    say.New("playit.gg cannot be reached right now. Hearthkeep keeps trying. Your internet connection may be down, or playit.gg itself."),
	ProblemProgram:    say.New("The playit.gg program does not run on this machine. Hearthkeep keeps trying."),
	ProblemNotReady:   say.New("playit.gg has not seen this machine yet. That usually takes less than a minute."),
	ProblemFirewall:   say.New("The machine's firewall is not ready, so the tunnel stays off: without the firewall it could reach more than your games."),
	ProblemPortsApart: say.New("This game uses two ports that need the same number to fit in a tunnel. Give both the same number in the server's settings."),
	ProblemOther:      say.New("playit.gg refused this and gave no reason that Hearthkeep knows."),
}

// Text explains a problem, or is empty for none.
func (p Problem) Text() string {
	if p == "" {
		return ""
	}
	if w := words[p]; w != nil {
		return w.Error()
	}
	return words[ProblemOther].Error()
}

// ErrPaid means that a server's tunnels all take the paid plan.
var ErrPaid = errors.New("takes the paid plan")
