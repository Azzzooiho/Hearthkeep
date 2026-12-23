// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

// Friends who ask to join: whose names a server takes, checking them, and
// letting someone in.

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"

	"github.com/azzzooiho/hearthkeep/internal/controller/players"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	"github.com/azzzooiho/hearthkeep/internal/say"
)

// JoinRules say how a server decides who can play.
type JoinRules struct {
	// Editions are the kinds of names it takes; none for games without a
	// whitelist, where a name is only for the owner to read.
	Editions []string
	// HasAllowlist, and whether only players on it can join.
	HasAllowlist, AllowlistOn bool
}

// JoinRules returns how a server decides who can play.
func (m *Manager) JoinRules(ctx context.Context, id string) (JoinRules, error) {
	in, t, err := m.getWithTemplate(ctx, id)
	if err != nil {
		return JoinRules{}, err
	}
	return m.joinRules(in, t), nil
}

func (m *Manager) joinRules(in store.Instance, t *templates.Template) JoinRules {
	r := JoinRules{Editions: []string{}}
	a := t.Access
	if a == nil || a.Allowlist == nil {
		return r
	}
	r.HasAllowlist, r.AllowlistOn = true, a.Setting != "" && isOn(t, in, a.Setting)
	if a.Format != templates.AccessFormatJava {
		r.Editions = append(r.Editions, EditionBedrock)
		return r
	}
	r.Editions = append(r.Editions, EditionJava)
	if m.bridgeOn(in, t) {
		r.Editions = append(r.Editions, EditionBedrock)
	}
	return r
}

// checksAccounts reports whether a Java server asks Mojang who a player is.
func checksAccounts(in store.Instance, t *templates.Template) bool {
	return t.Access == nil || t.Access.OnlineSetting == "" || isOn(t, in, t.Access.OnlineSetting)
}

// plainName is a name for the owner to read, in games without a whitelist.
var plainName = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N}\p{M} ._'-]{0,31}$`)

// CheckAsker looks up the name of someone who asks to join.
func (m *Manager) CheckAsker(ctx context.Context, id, edition, name string) (NameCheck, error) {
	in, t, err := m.getWithTemplate(ctx, id)
	if err != nil {
		return NameCheck{}, err
	}
	name = strings.TrimSpace(name)
	rules := m.joinRules(in, t)
	switch {
	case len(rules.Editions) == 0 && edition == "":
		if !plainName.MatchString(name) {
			return NameCheck{Status: "invalid", Name: name}, nil
		}
		return NameCheck{Status: "found", Name: name}, nil
	case !slices.Contains(rules.Editions, edition):
		return NameCheck{}, say.Errorf("%w: this server does not take players of this Minecraft version", ErrInvalid)
	case edition == EditionJava && !checksAccounts(in, t):
		// Names on such a server need not belong to an account.
		if !checkInCommand(name, `^[A-Za-z0-9_]{1,16}$`) {
			return NameCheck{Status: "invalid", Name: name}, nil
		}
		return NameCheck{Status: "found", Name: name, ID: players.OfflineID(name)}, nil
	}
	return m.CheckName(ctx, edition, name), nil
}

// Admit lets someone who asked in: it puts them on the whitelist, also
// while the server sleeps or is stopped. Games without one need nothing.
func (m *Manager) Admit(ctx context.Context, r store.JoinRequest) error {
	rules, err := m.JoinRules(ctx, r.InstanceID)
	if err != nil || !rules.HasAllowlist {
		return err
	}
	_, err = m.PlayerAction(ctx, r.InstanceID, PlayerRequest{
		Action: ActionAllow, Name: r.Name, AccountID: r.AccountID, Edition: r.Edition, Checked: r.AccountID != "",
	})
	return err
}

// GameAccount is the account number the game itself uses for someone who
// asked to join, or "" when it is not known.
func (m *Manager) GameAccount(ctx context.Context, r store.JoinRequest) string {
	_, t, err := m.getWithTemplate(ctx, r.InstanceID)
	if err != nil || r.AccountID == "" {
		return ""
	}
	if r.Edition == EditionBedrock && t.Access != nil && t.Access.Format == templates.AccessFormatJava {
		id, err := players.FloodgateID(r.AccountID)
		if err != nil {
			return ""
		}
		return id
	}
	return r.AccountID
}

// Face returns the picture of a Java player's face, or store.ErrNotFound.
func (m *Manager) Face(ctx context.Context, accountID string) ([]byte, error) {
	b, err := m.d.Accounts.Face(ctx, accountID)
	if errors.Is(err, players.ErrUnknown) {
		return nil, store.ErrNotFound
	}
	return b, err
}
