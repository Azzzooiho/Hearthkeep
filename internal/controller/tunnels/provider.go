// SPDX-License-Identifier: AGPL-3.0-or-later

// Package tunnels lets players join through another company's address, so
// that the home's own stays hidden and no port has to be opened. The company
// is behind an interface; playit.gg is the only one so far.
//
// What a tunnel may reach is decided twice: here, where only a template's
// public game ports can be asked for, and in the machine's firewall, which
// lets the tunnel's program reach the switched-on ports and nothing else.
package tunnels

import (
	"context"
	"errors"
	"fmt"
	"slices"
)

// Provider is a company that carries players to game servers.
type Provider interface {
	// Name is also the name of its program in the agent.
	Name() string

	// NewCode makes a code for one try to connect an account. Whoever knows
	// it can fetch the key, so it is as secret as the key.
	NewCode() (string, error)
	// ApprovalURL is the provider's page where the owner approves the code.
	ApprovalURL(code string) string
	// Poll tells how far it is, and the key once it is approved.
	Poll(ctx context.Context, code string) (LinkState, string, error)

	// Account reads the account and every tunnel this key's program carries.
	Account(ctx context.Context, key string) (Account, error)
	Create(ctx context.Context, key string, w Want) (id string, err error)
	// Point changes where a tunnel leads and whether it passes on players'
	// real addresses.
	Point(ctx context.Context, key, id string, t Target) error
	Delete(ctx context.Context, key, id string) error

	// NeedsPaid reports whether a tunnel takes the paid plan.
	NeedsPaid(k Kind) bool
}

// LinkState is how far connecting an account is.
type LinkState string

// The states of a link.
const (
	LinkWaiting  LinkState = "waiting"  // nobody opened the page
	LinkOpened   LinkState = "opened"   // the page is open, not approved yet
	LinkApproved LinkState = "approved" // the key was handed out
	LinkRejected LinkState = "rejected"
	LinkExpired  LinkState = "expired"
)

// Kind is what a tunnel carries.
type Kind struct {
	// Game is one of the templates' names for games that providers treat in
	// a special way, or empty.
	Game string
	// Protocol is tcp, udp or both. Count ports in a row.
	Protocol string
	Count    int
}

// Target is where a tunnel leads.
type Target struct {
	Host string
	Port int
	// RealAddresses puts the player's address in front of each connection
	// (PROXY protocol, version 2).
	RealAddresses bool
}

// Want is a tunnel to create.
type Want struct {
	Name string
	// Software is the game, for providers that ask what a tunnel is for.
	Software string
	Kind     Kind
	To       Target
}

// Account is what the provider says about the account.
type Account struct {
	// Paid is true on the paid plan.
	Paid bool
	// Verified is false until the owner confirmed their email address.
	Verified bool
	// Guest is an account without an email address at all.
	Guest   bool
	Notices []Notice
	Tunnels []Remote
}

// Notice is a message of the provider for the owner.
type Notice struct {
	Text   string `json:"text"`
	Link   string `json:"link,omitempty"`
	Urgent bool   `json:"urgent"`
}

// Remote is a tunnel as the provider has it.
type Remote struct {
	ID   string
	Name string
	To   Target
	// Address is what players type; the port is left out when the game finds
	// it. Host and Port are the parts.
	Address string
	Host    string
	Port    int
	// Token belongs to a "nethernet" tunnel: the game server signs in with
	// it to be found.
	Token, TokenEndpoint string
	// Pending is true while the provider still sets it up.
	Pending bool
	// Problem is why it does not work, or empty.
	Problem Problem
	// Detail is the provider's own wording, when the panel has none.
	Detail string
}

// Problem is a reason why a tunnel does not work.
type Problem string

// Problems, each of which the panel explains in plain words.
const (
	ProblemPaid       Problem = "paid"       // takes the paid plan
	ProblemLimit      Problem = "limit"      // no free ports left in the account
	ProblemUnverified Problem = "unverified" // the email address is not confirmed
	ProblemKey        Problem = "key"        // the computer was removed at the provider
	ProblemReadOnly   Problem = "read_only"  // this key may carry tunnels, but not make them
	ProblemDescribe   Problem = "describe"   // the provider wants to know what it is for
	ProblemDisabled   Problem = "disabled"   // switched off on the provider's site
	ProblemFlagged    Problem = "flagged"    // the provider blocked something in the account
	ProblemOffline    Problem = "offline"    // the provider cannot be reached
	ProblemProgram    Problem = "program"    // the provider's program does not run
	ProblemNotReady   Problem = "not_ready"  // the program was not seen by the provider yet
	ProblemFirewall   Problem = "firewall"   // the machine's firewall does not follow
	ProblemOther      Problem = "other"
)

// Refusal is a "no" from a provider.
type Refusal struct {
	Problem Problem
	// Code is the provider's own word for it.
	Code string
}

func (r *Refusal) Error() string { return fmt.Sprintf("refused: %s (%s)", r.Problem, r.Code) }

// ErrGone means the provider does not know this tunnel.
var ErrGone = errors.New("the tunnel does not exist")

// problemOf turns an error into a problem.
func problemOf(err error) (Problem, string) {
	var r *Refusal
	if errors.As(err, &r) {
		return r.Problem, r.Code
	}
	return ProblemOffline, ""
}

// own finds a tunnel by its ID, or by the mark in its name when the panel
// was stopped between creating it and writing down its ID.
func own(list []Remote, id, mark string) (Remote, bool) {
	for _, by := range []func(Remote) bool{
		func(r Remote) bool { return id != "" && r.ID == id },
		func(r Remote) bool { return marked(r.Name, mark) },
	} {
		if i := slices.IndexFunc(list, by); i >= 0 {
			return list[i], true
		}
	}
	return Remote{}, false
}
