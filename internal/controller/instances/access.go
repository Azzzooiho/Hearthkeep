// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/azzzooiho/hearthkeep/internal/say"

	"connectrpc.com/connect"

	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
)

// AllowEntry is a player on the allow list. XUID is filled in by the game
// when the player first joins.
type AllowEntry struct {
	Name               string `json:"name"`
	XUID               string `json:"xuid,omitempty"`
	IgnoresPlayerLimit bool   `json:"ignoresPlayerLimit"`
}

// PermissionEntry gives an account a permission level.
type PermissionEntry struct {
	Permission string `json:"permission"`
	XUID       string `json:"xuid"`
}

// AccessLists are a server's allow list and permissions, with the players
// it has seen (to pick names and account IDs from).
type AccessLists struct {
	Allowlist   []AllowEntry
	Permissions []PermissionEntry
	Seen        []store.SeenPlayer
}

var (
	xuidRe       = regexp.MustCompile(`^[0-9]{1,20}$`)
	playerNameRe = regexp.MustCompile(`^[A-Za-z0-9 _#\-]{1,32}$`)
)

func accessOf(t *templates.Template) (*templates.Access, error) {
	if t.Access == nil || t.Access.Format != "" {
		return nil, say.Errorf("%w: this game has no allow list or permissions to edit", ErrInvalid)
	}
	return t.Access, nil
}

// Access reads the allow list and permissions.
func (m *Manager) Access(ctx context.Context, id string) (AccessLists, error) {
	in, err := m.Get(ctx, id)
	if err != nil {
		return AccessLists{}, err
	}
	t, err := m.Template(in)
	if err != nil {
		return AccessLists{}, err
	}
	a, err := accessOf(t)
	if err != nil {
		return AccessLists{}, err
	}
	out := AccessLists{Allowlist: []AllowEntry{}, Permissions: []PermissionEntry{}}
	if a.Allowlist != nil {
		if err := m.readJSONList(ctx, id, a.Allowlist.Path, &out.Allowlist); err != nil {
			return out, err
		}
	}
	if a.Permissions != nil {
		if err := m.readJSONList(ctx, id, a.Permissions.Path, &out.Permissions); err != nil {
			return out, err
		}
	}
	out.Seen, err = m.d.Store.SeenPlayers(ctx, id, 200)
	return out, err
}

func (m *Manager) readJSONList(ctx context.Context, id, p string, v any) error {
	data, _, err := m.readFile(ctx, id, p)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrAgent, err)
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return nil
	}
	if err := json.Unmarshal(data, v); err != nil {
		return say.Errorf("%w: %s is not valid JSON: %w", ErrInvalid, p, err)
	}
	return nil
}

// SetAllowlist replaces the allow list and, when the server runs, tells it
// to read the file again.
func (m *Manager) SetAllowlist(ctx context.Context, id string, entries []AllowEntry) error {
	seen := map[string]bool{}
	for i, e := range entries {
		e.Name = strings.TrimSpace(e.Name)
		if !playerNameRe.MatchString(e.Name) {
			return say.Errorf("%w: %q is not a valid player name", ErrInvalid, e.Name)
		}
		if e.XUID != "" && !xuidRe.MatchString(e.XUID) {
			return say.Errorf("%w: %q is not a valid account ID", ErrInvalid, e.XUID)
		}
		k := strings.ToLower(e.Name)
		if seen[k] {
			return say.Errorf("%w: %s is listed twice", ErrInvalid, e.Name)
		}
		seen[k] = true
		entries[i] = e
	}
	return m.writeAccess(ctx, id, func(a *templates.Access) *templates.AccessFile { return a.Allowlist }, entries)
}

// SetPermissions replaces the permissions file.
func (m *Manager) SetPermissions(ctx context.Context, id string, entries []PermissionEntry) error {
	in, err := m.Get(ctx, id)
	if err != nil {
		return err
	}
	t, err := m.Template(in)
	if err != nil {
		return err
	}
	a, err := accessOf(t)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, e := range entries {
		if !xuidRe.MatchString(e.XUID) {
			return say.Errorf("%w: %q is not a valid account ID; players get one when they first join", ErrInvalid, e.XUID)
		}
		if !slices.Contains(a.Levels, e.Permission) {
			return say.Errorf("%w: permission must be one of %s", ErrInvalid, strings.Join(a.Levels, ", "))
		}
		if seen[e.XUID] {
			return say.Errorf("%w: account %s is listed twice", ErrInvalid, e.XUID)
		}
		seen[e.XUID] = true
	}
	return m.writeAccess(ctx, id, func(a *templates.Access) *templates.AccessFile { return a.Permissions }, entries)
}

func (m *Manager) writeAccess(ctx context.Context, id string, pick func(*templates.Access) *templates.AccessFile, v any) error {
	in, err := m.Get(ctx, id)
	if err != nil {
		return err
	}
	t, err := m.Template(in)
	if err != nil {
		return err
	}
	a, err := accessOf(t)
	if err != nil {
		return err
	}
	f := pick(a)
	if f == nil {
		return say.Errorf("%w: this game has no such list", ErrInvalid)
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := m.writeFile(ctx, id, f.Path, append(data, '\n')); err != nil {
		return fmt.Errorf("%w: %w", ErrAgent, err)
	}
	l := m.get(id)
	m.mu.Lock()
	isRunning := running(l.rt)
	m.mu.Unlock()
	if isRunning && f.Reload != "" {
		m.consoleLines(ctx, id, agentv1.ConsoleStream_CONSOLE_STREAM_STDIN, f.Reload)
		if _, err := m.d.Agent.SendInput(ctx, connect.NewRequest(&agentv1.SendInputRequest{InstanceId: id, Line: f.Reload})); err != nil {
			return say.Errorf("%w: saved, but the running server did not reload it: %w", ErrAgent, err)
		}
	}
	return nil
}
