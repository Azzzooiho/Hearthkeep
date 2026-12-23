// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

// Who plays on a server, and what can be done about them: kick, ban,
// operator rights and the whitelist.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/say"

	"connectrpc.com/connect"

	"github.com/azzzooiho/hearthkeep/internal/controller/players"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
)

// Player actions besides the template's own.
const (
	ActionAllow    = "allow"
	ActionDisallow = "disallow"
)

// Editions of Minecraft a name can belong to.
const (
	EditionJava    = "java"
	EditionBedrock = "bedrock"
)

// Person is someone who played on the server or is on one of its lists.
type Person struct {
	Name      string
	AccountID string
	Online    bool
	// FirstSeen and LastSeen are zero for someone who never joined.
	FirstSeen, LastSeen         time.Time
	PlayTime                    time.Duration
	Allowed, Operator, IsBanned bool
}

// People is everything the Players page shows.
type People struct {
	Players []Person
	Online  int
	Max     int
	// Names is false for games that only tell how many are online.
	Names bool
	// Actions are what can be done to a player on this server.
	Actions []string
	// HasAllowlist, and whether the server enforces it.
	HasAllowlist, AllowlistOn bool
	// KnowsBans is false when the game has no list of banned players that
	// the panel can read.
	KnowsBans bool
	// Editions are the kinds of names the whitelist takes.
	Editions []string
}

// accessMu serialises changes to the lists.
var accessMu sync.Mutex

// javaPlayer is an entry of whitelist.json, ops.json or
// banned-players.json. Extra fields are kept.
type javaPlayer map[string]any

func (p javaPlayer) str(k string) string { s, _ := p[k].(string); return s }

func isOn(t *templates.Template, in store.Instance, key string) bool {
	b, _ := t.WithDefaults(in.Settings)[key].(bool)
	return b
}

func (m *Manager) isRunning(id string) bool {
	l := m.get(id)
	m.mu.Lock()
	defer m.mu.Unlock()
	return running(l.rt)
}

// People lists the server's players and what is known about them.
func (m *Manager) People(ctx context.Context, id string) (People, error) {
	in, t, err := m.getWithTemplate(ctx, id)
	if err != nil {
		return People{}, err
	}
	out := People{Players: []Person{}, Actions: []string{}, Editions: []string{}}
	seen, err := m.d.Store.SeenPlayers(ctx, id, 500)
	if err != nil {
		return out, err
	}
	at := map[string]int{}
	add := func(name, acct string) *Person {
		k := strings.ToLower(name)
		i, ok := at[k]
		if !ok {
			i = len(out.Players)
			at[k] = i
			out.Players = append(out.Players, Person{Name: name})
		}
		p := &out.Players[i]
		if p.AccountID == "" {
			p.AccountID = acct
		}
		return p
	}
	for _, s := range seen {
		p := add(s.Name, s.AccountID)
		p.FirstSeen, p.LastSeen, p.PlayTime = s.FirstSeen, s.LastSeen, s.PlayTime
	}
	if pl := t.Players; pl != nil {
		out.Names = pl.HTTP == nil && (pl.Log == nil || pl.Log.Join != "")
		for _, a := range templates.PlayerActions {
			if pl.Actions[a] != "" {
				out.Actions = append(out.Actions, a)
			}
		}
	}
	if cur := m.Players(id); cur != nil {
		out.Online, out.Max = cur.Online, cur.Max
		for _, n := range cur.Names {
			add(n, cur.IDs[n]).Online = true
		}
	}
	a := t.Access
	if a == nil {
		return out, nil
	}
	if a.Allowlist != nil {
		out.HasAllowlist = true
		out.AllowlistOn = a.Setting != "" && isOn(t, in, a.Setting)
		out.Actions = append(out.Actions, ActionAllow, ActionDisallow)
	}
	if a.Format != templates.AccessFormatJava {
		l, err := m.Access(ctx, id)
		if err != nil {
			return out, err
		}
		out.Editions = append(out.Editions, EditionBedrock)
		for _, e := range l.Allowlist {
			add(e.Name, e.XUID).Allowed = true
		}
		top := ""
		if len(a.Levels) > 0 {
			top = a.Levels[len(a.Levels)-1]
			out.Actions = append(out.Actions, "op", "deop")
		}
		for _, e := range l.Permissions {
			for i := range out.Players {
				if out.Players[i].AccountID == e.XUID && e.Permission == top {
					out.Players[i].Operator = true
				}
			}
		}
		return out, nil
	}
	out.Editions = append(out.Editions, EditionJava)
	if m.bridgeOn(in, t) {
		out.Editions = append(out.Editions, EditionBedrock)
	}
	out.KnowsBans = a.Bans != nil
	for _, l := range []struct {
		f    *templates.AccessFile
		mark func(*Person)
	}{
		{a.Allowlist, func(p *Person) { p.Allowed = true }},
		{a.Operators, func(p *Person) { p.Operator = true }},
		{a.Bans, func(p *Person) { p.IsBanned = true }},
	} {
		if l.f == nil {
			continue
		}
		var list []javaPlayer
		if err := m.readJSONList(ctx, id, l.f.Path, &list); err != nil {
			return out, err
		}
		for _, e := range list {
			if n := e.str("name"); n != "" {
				l.mark(add(n, e.str("uuid")))
			}
		}
	}
	return out, nil
}

// PlayerRequest is something to do to a player.
type PlayerRequest struct {
	Action string
	Name   string
	// AccountID is the game's ID for the player, where it has one.
	AccountID string
	// Edition says whose name it is when allowing a player.
	Edition string
	// Checked means the name and AccountID (a Java UUID, or an Xbox number
	// for Bedrock) were looked up before, so nobody has to be asked again.
	Checked bool
}

// PlayerAction does something to a player. The answer is what the server
// replied, if anything.
func (m *Manager) PlayerAction(ctx context.Context, id string, r PlayerRequest) (string, error) {
	in, t, err := m.getWithTemplate(ctx, id)
	if err != nil {
		return "", err
	}
	r.Name = strings.TrimSpace(r.Name)
	accessMu.Lock()
	defer accessMu.Unlock()
	a := t.Access
	switch {
	case a != nil && a.Allowlist != nil && (r.Action == ActionAllow || r.Action == ActionDisallow):
		if a.Format == templates.AccessFormatJava {
			return "", m.javaAllow(ctx, in, t, r)
		}
		return "", m.bedrockAllow(ctx, id, r)
	case a != nil && a.Permissions != nil && (r.Action == "op" || r.Action == "deop"):
		return "", m.bedrockOp(ctx, id, a, r)
	case t.Players != nil && t.Players.Actions[r.Action] != "":
		if m.isRunning(id) {
			return m.playerCommand(ctx, in, t, r)
		}
		if a != nil && a.Format == templates.AccessFormatJava && r.Action != "kick" {
			return "", m.javaListEdit(ctx, in, t, r)
		}
		return "", say.Errorf("%w: the server is not running", ErrState)
	}
	return "", say.Errorf("%w: this game cannot do that", ErrInvalid)
}

// unsafeInCommand are characters that could end a quoted name or start
// another command, whatever the template's pattern allows.
const unsafeInCommand = "\"'`\\;|&$<>{}\x7f"

// checkInCommand checks a player name or ID before it goes into a command.
func checkInCommand(v, pattern string) bool {
	if v == "" || len(v) > 64 || strings.HasPrefix(v, "@") || strings.HasPrefix(v, "-") || strings.ContainsAny(v, unsafeInCommand) ||
		strings.ContainsFunc(v, func(r rune) bool { return r < ' ' || r == '\u2028' || r == '\u2029' || r == '\u0085' || r == '\ufffd' }) {
		return false
	}
	re, err := regexp.Compile(pattern)
	return err == nil && pattern != "" && re.MatchString(v)
}

// playerCommandLine makes the console command for an action.
func playerCommandLine(t *templates.Template, r PlayerRequest) (string, error) {
	expr := t.Players.Actions[r.Action]
	info := templates.PlayerInfo{}
	if strings.Contains(expr, ".Player.Name") {
		if !checkInCommand(r.Name, t.Players.NamePattern) {
			return "", say.Errorf("%w: %q is not a valid player name", ErrInvalid, r.Name)
		}
		info.Name = r.Name
	}
	if strings.Contains(expr, ".Player.ID") {
		if !checkInCommand(r.AccountID, t.Players.IDPattern) {
			return "", say.Errorf("%w: the game did not give a usable account ID for this player", ErrInvalid)
		}
		info.ID = r.AccountID
	}
	return templates.Render(expr, &templates.Context{Player: info})
}

// formatCodes are Minecraft's colour codes in replies.
var formatCodes = regexp.MustCompile(`§.`)

func (m *Manager) playerCommand(ctx context.Context, in store.Instance, t *templates.Template, r PlayerRequest) (string, error) {
	cmd, err := playerCommandLine(t, r)
	if err != nil {
		return "", err
	}
	m.consoleLines(ctx, in.ID, agentv1.ConsoleStream_CONSOLE_STREAM_STDIN, cmd)
	if t.RCON == nil {
		if _, err := m.d.Agent.SendInput(ctx, connect.NewRequest(&agentv1.SendInputRequest{InstanceId: in.ID, Line: cmd})); err != nil {
			return "", fmt.Errorf("%w: %w", ErrAgent, err)
		}
		return "", nil
	}
	out, err := m.rcon(ctx, in, t, cmd)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrAgent, err)
	}
	return strings.TrimSpace(formatCodes.ReplaceAllString(out, "")), nil
}

// ---- Bedrock's lists ----

func (m *Manager) bedrockAllow(ctx context.Context, id string, r PlayerRequest) error {
	l, err := m.Access(ctx, id)
	if err != nil {
		return err
	}
	same := func(e AllowEntry) bool {
		return strings.EqualFold(e.Name, r.Name) || (r.AccountID != "" && e.XUID == r.AccountID)
	}
	if r.Action == ActionDisallow {
		return m.SetAllowlist(ctx, id, slices.DeleteFunc(l.Allowlist, same))
	}
	if slices.ContainsFunc(l.Allowlist, same) {
		return nil
	}
	return m.SetAllowlist(ctx, id, append(l.Allowlist, AllowEntry{Name: r.Name, XUID: r.AccountID}))
}

func (m *Manager) bedrockOp(ctx context.Context, id string, a *templates.Access, r PlayerRequest) error {
	if r.AccountID == "" {
		return say.Errorf("%w: the player has to join once first, so the game learns their account number", ErrInvalid)
	}
	l, err := m.Access(ctx, id)
	if err != nil {
		return err
	}
	list := slices.DeleteFunc(l.Permissions, func(e PermissionEntry) bool { return e.XUID == r.AccountID })
	if r.Action == "op" {
		list = append(list, PermissionEntry{Permission: a.Levels[len(a.Levels)-1], XUID: r.AccountID})
	}
	return m.SetPermissions(ctx, id, list)
}

// ---- Java's lists ----

// writeJavaList changes one of Java's lists.
func (m *Manager) writeJavaList(ctx context.Context, id string, f *templates.AccessFile, change func([]javaPlayer) []javaPlayer) error {
	list := []javaPlayer{}
	if err := m.readJSONList(ctx, id, f.Path, &list); err != nil {
		return err
	}
	data, err := json.MarshalIndent(change(list), "", "  ")
	if err != nil {
		return err
	}
	if err := m.writeFile(ctx, id, f.Path, append(data, '\n')); err != nil {
		return fmt.Errorf("%w: %w", ErrAgent, err)
	}
	return nil
}

func without(list []javaPlayer, name, uuid string) []javaPlayer {
	return slices.DeleteFunc(list, func(e javaPlayer) bool {
		return strings.EqualFold(e.str("name"), name) || (uuid != "" && strings.EqualFold(e.str("uuid"), uuid))
	})
}

func (m *Manager) javaAllow(ctx context.Context, in store.Instance, t *templates.Template, r PlayerRequest) error {
	var err error
	if r.Action == ActionDisallow {
		err = m.writeJavaList(ctx, in.ID, t.Access.Allowlist, func(l []javaPlayer) []javaPlayer { return without(l, r.Name, r.AccountID) })
	} else {
		var acc players.Account
		if acc, err = m.javaAccount(ctx, in, t, r); err != nil {
			return err
		}
		err = m.writeJavaList(ctx, in.ID, t.Access.Allowlist, func(l []javaPlayer) []javaPlayer {
			return append(without(l, acc.Name, acc.ID), javaPlayer{"uuid": acc.ID, "name": acc.Name})
		})
	}
	if err != nil || !m.isRunning(in.ID) || t.Access.Allowlist.Reload == "" {
		return err
	}
	reload := t.Access.Allowlist.Reload
	m.consoleLines(ctx, in.ID, agentv1.ConsoleStream_CONSOLE_STREAM_STDIN, reload)
	if _, err := m.d.Agent.SendInput(ctx, connect.NewRequest(&agentv1.SendInputRequest{InstanceId: in.ID, Line: reload})); err != nil {
		return say.Errorf("%w: saved, but the server was not told to read the list again: %w", ErrAgent, err)
	}
	return nil
}

// javaListEdit does op, deop, ban and unban on a stopped server by editing
// its files, in the format the server writes itself.
func (m *Manager) javaListEdit(ctx context.Context, in store.Instance, t *templates.Template, r PlayerRequest) error {
	f := t.Access.Operators
	if r.Action == "ban" || r.Action == "unban" {
		f = t.Access.Bans
	}
	if f == nil {
		return say.Errorf("%w: the server is not running", ErrState)
	}
	if r.Action == "deop" || r.Action == "unban" {
		return m.writeJavaList(ctx, in.ID, f, func(l []javaPlayer) []javaPlayer { return without(l, r.Name, r.AccountID) })
	}
	acc, err := m.javaAccount(ctx, in, t, r)
	if err != nil {
		return err
	}
	e := javaPlayer{"uuid": acc.ID, "name": acc.Name}
	if r.Action == "op" {
		e["level"], e["bypassesPlayerLimit"] = 4, false
	} else {
		e["created"], e["source"] = time.Now().Format("2006-01-02 15:04:05 -0700"), "Server"
		e["expires"], e["reason"] = "forever", "Banned by an operator."
	}
	return m.writeJavaList(ctx, in.ID, f, func(l []javaPlayer) []javaPlayer { return append(without(l, acc.Name, acc.ID), e) })
}

// userCache is the file in which a Java server remembers names and UUIDs.
const userCache = "usercache.json"

// javaAccount finds the UUID to write into Java's lists: from the server's
// own memory of players who joined, or by looking the name up.
func (m *Manager) javaAccount(ctx context.Context, in store.Instance, t *templates.Template, r PlayerRequest) (players.Account, error) {
	bedrock := r.Edition == EditionBedrock || strings.HasPrefix(r.Name, ".")
	name := r.Name
	if bedrock && !strings.HasPrefix(name, ".") {
		name = players.FloodgateName(name)
	}
	var known []javaPlayer
	if err := m.readJSONList(ctx, in.ID, userCache, &known); err == nil {
		for _, k := range known {
			if strings.EqualFold(k.str("name"), name) && k.str("uuid") != "" {
				return players.Account{Name: k.str("name"), ID: k.str("uuid")}, nil
			}
		}
	}
	if r.Checked && r.AccountID != "" && bedrock {
		id, err := players.FloodgateID(r.AccountID)
		return players.Account{Name: name, ID: id}, err
	}
	if bedrock {
		tag := strings.ReplaceAll(strings.TrimPrefix(r.Name, "."), "_", " ")
		acc, err := m.d.Accounts.XboxAccount(ctx, tag)
		if errors.Is(err, players.ErrUnknown) {
			return acc, say.Errorf("%w: no Xbox account called %q was found. Check the spelling. The lookup only knows people who have played on a server like this before; if the name is right, turn the whitelist off, let them join once, then add them here", ErrInvalid, tag)
		}
		if err != nil {
			return acc, lookupErr(err, tag)
		}
		id, err := players.FloodgateID(acc.ID)
		return players.Account{Name: name, ID: id}, err
	}
	if a := t.Access; a != nil && a.OnlineSetting != "" && !isOn(t, in, a.OnlineSetting) {
		if !checkInCommand(name, `^[A-Za-z0-9_]{1,16}$`) {
			return players.Account{}, lookupErr(players.ErrBadName, name)
		}
		return players.Account{Name: name, ID: players.OfflineID(name)}, nil
	}
	if r.Checked && r.AccountID != "" {
		return players.Account{Name: name, ID: r.AccountID}, nil
	}
	acc, err := m.d.Accounts.JavaAccount(ctx, name)
	if errors.Is(err, players.ErrUnknown) {
		return acc, say.Errorf("%w: there is no Minecraft Java account called %q. Check the spelling", ErrInvalid, name)
	}
	if err != nil {
		return acc, lookupErr(err, name)
	}
	return acc, nil
}

func lookupErr(err error, name string) error {
	if errors.Is(err, players.ErrBadName) {
		return say.Errorf("%w: %q is not a possible player name", ErrInvalid, name)
	}
	return say.Errorf("%w: the name could not be checked, because the lookup website did not answer. Try again in a minute", ErrLookup)
}

// ErrLookup means the site that knows player names did not answer.
var ErrLookup = say.New("player lookup failed")

// NameCheck is what is known about a name someone typed.
type NameCheck struct {
	// Status is found, unknown, invalid or unchecked.
	Status string
	Name   string
	ID     string
}

// CheckName looks a player name up before it is added to a list.
func (m *Manager) CheckName(ctx context.Context, edition, name string) NameCheck {
	name = strings.TrimSpace(name)
	ask := m.d.Accounts.JavaAccount
	if edition == EditionBedrock {
		ask = m.d.Accounts.XboxAccount
	}
	acc, err := ask(ctx, name)
	switch {
	case err == nil:
		return NameCheck{Status: "found", Name: acc.Name, ID: acc.ID}
	case errors.Is(err, players.ErrUnknown):
		return NameCheck{Status: "unknown", Name: name}
	case errors.Is(err, players.ErrBadName):
		return NameCheck{Status: "invalid", Name: name}
	}
	m.d.Log.Debug("player lookup", "err", err)
	return NameCheck{Status: "unchecked", Name: name}
}

// ---- play time ----

// trackPlayers adds to the play time of everyone who is online.
func (m *Manager) trackPlayers(ctx context.Context, id string) {
	p := m.Players(id)
	if p == nil || (p.Online > 0 && len(p.Names) == 0) {
		return // unknown, or a game that only counts
	}
	if err := m.d.Store.PlayersOnline(ctx, id, p.Names, p.IDs, time.Now()); err != nil && ctx.Err() == nil {
		m.d.Log.Debug("record players", "instance", id, "err", err)
	}
}
