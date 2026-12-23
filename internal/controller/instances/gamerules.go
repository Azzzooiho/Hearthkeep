// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

// Minecraft's game rules. The list and the values come from the world's own
// files, so they always fit the server's version. The game saves its world
// only every few minutes: what the panel changed is remembered until the
// files have it.

import (
	"context"
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/controller/gamerules"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	"github.com/azzzooiho/hearthkeep/internal/nbt"
	"github.com/azzzooiho/hearthkeep/internal/say"
)

// Dimensions of a Minecraft world.
const (
	Overworld = "minecraft:overworld"
	Nether    = "minecraft:the_nether"
	End       = "minecraft:the_end"
)

// Gamerule is a rule and its value in one dimension.
type Gamerule struct {
	Name  string
	Group string
	// Words names the rule's description, or is empty.
	Words string
	// Value and Default are a bool or an int64. Default is nil for a rule
	// the panel does not know.
	Value, Default any
	// Waiting means the value is used from the next start on.
	Waiting bool
}

// GameruleSet is the rules of one dimension, or of the whole world when
// Dimension is empty.
type GameruleSet struct {
	Dimension string
	Rules     []Gamerule
}

// Gamerules is a world's rules. Sets is empty before the world exists.
type Gamerules struct {
	World string
	Sets  []GameruleSet
}

// GameruleEdit sets one rule.
type GameruleEdit struct {
	Dimension string
	Rule      string
	Value     any
}

// ErrNoWorldYet means the server has not made its world.
var ErrNoWorldYet = say.New("the world does not exist yet; start the server once, then its rules can be changed")

// gamerulesMu serialises changes, so a start cannot apply a rule while it
// is being changed.
var gamerulesMu sync.Mutex

// HasGamerules says whether a game has game rules the panel can change.
func HasGamerules(t *templates.Template) bool {
	return t.Worlds != nil && t.Worlds.Edition == "java" && t.RCON != nil
}

// ruleFiles are the places a dimension's rules can be, for servers of all
// versions and types.
func ruleFiles(world, dimension string) []string {
	d := strings.TrimPrefix(dimension, "minecraft:")
	switch dimension {
	case Nether: // the old folder has a shorter name than the dimension
		return []string{path.Join(world, "dimensions/minecraft", d, "data/minecraft/game_rules.dat"), path.Join(world+"_nether", "level.dat")}
	case End:
		return []string{path.Join(world, "dimensions/minecraft", d, "data/minecraft/game_rules.dat"), path.Join(world+"_the_end", "level.dat")}
	case Overworld:
		return []string{path.Join(world, "dimensions/minecraft", d, "data/minecraft/game_rules.dat"), path.Join(world, "level.dat")}
	}
	return []string{path.Join(world, "data/minecraft/game_rules.dat"), path.Join(world, "level.dat")}
}

// readRules reads a dimension's rules and when they were saved. A server
// that changed its version or type can have old files too: the newest one
// with rules counts.
func (m *Manager) readRules(ctx context.Context, id, world, dimension string) (rules map[string]any, saved time.Time, err error) {
	for _, p := range ruleFiles(world, dimension) {
		data, info, err := m.readFile(ctx, id, p)
		if err != nil {
			return nil, saved, fileErr(err)
		}
		if info == nil || info.GetIsDir() {
			continue
		}
		at := time.Unix(info.GetModTimeUnix(), 0)
		if rules != nil && !at.After(saved) {
			continue
		}
		r, err := nbt.GameRules(data)
		if err != nil {
			m.d.Log.Warn("cannot read game rules", "instance", id, "file", p, "err", err)
			continue
		}
		if r != nil {
			rules, saved = r, at
		}
	}
	return rules, saved, nil
}

func (m *Manager) gameruleWorld(ctx context.Context, id string) (in store.Instance, t *templates.Template, world string, err error) {
	in, t, err = m.getWithTemplate(ctx, id)
	if err != nil {
		return in, t, "", err
	}
	if !HasGamerules(t) {
		return in, t, "", say.Errorf("%w: this game has no game rules", ErrInvalid)
	}
	view, err := m.Settings(ctx, id)
	if err != nil {
		return in, t, "", err
	}
	return in, t, path.Join(t.Worlds.Dir, templates.Format(view.Values[t.Worlds.Setting])), nil
}

// Gamerules returns the rules of the world in use.
func (m *Manager) Gamerules(ctx context.Context, id string) (Gamerules, error) {
	in, t, world, err := m.gameruleWorld(ctx, id)
	if err != nil {
		return Gamerules{}, err
	}
	out := Gamerules{World: path.Base(world), Sets: []GameruleSet{}}
	changes, err := m.d.Store.GameruleChanges(ctx, id, world)
	if err != nil {
		return out, err
	}
	dims := []string{""}
	if slices.Contains(t.Worlds.DimensionRules, in.Install["flavor"]) {
		dims = []string{Overworld, Nether, End}
	}
	up := m.isReady(id)
	for _, d := range dims {
		rules, saved, err := m.readRules(ctx, id, world, d)
		if err != nil {
			return out, err
		}
		if rules == nil {
			continue
		}
		set := GameruleSet{Dimension: d, Rules: make([]Gamerule, 0, len(rules))}
		for name, v := range rules {
			r := Gamerule{Name: name, Group: gamerules.Other, Value: v}
			if k, ok := gamerules.Lookup(name); ok {
				r.Group, r.Words = k.Group, k.Words
				if sameKind(k.Default, v) {
					r.Default = k.Default
				}
			}
			for _, c := range changes {
				if c.Dimension != d || c.Rule != name || (c.AppliedAt != nil && saved.After(*c.AppliedAt)) {
					continue
				}
				if nv, ok := ruleValue(v, c.Value); ok {
					r.Waiting = nv != v && (!up || c.AppliedAt == nil)
					r.Value = nv
				}
			}
			set.Rules = append(set.Rules, r)
		}
		slices.SortFunc(set.Rules, func(a, b Gamerule) int {
			ka, oka := gamerules.Lookup(a.Name)
			kb, okb := gamerules.Lookup(b.Name)
			switch {
			case oka && okb:
				return ka.Order - kb.Order
			case oka:
				return -1
			case okb:
				return 1
			}
			return strings.Compare(a.Name, b.Name)
		})
		out.Sets = append(out.Sets, set)
	}
	return out, nil
}

func sameKind(a, b any) bool {
	_, x := a.(bool)
	_, y := b.(bool)
	return x == y
}

// ruleValue reads a stored value as the kind of the current one.
func ruleValue(like any, s string) (any, bool) {
	if _, ok := like.(bool); ok {
		return s == "true", s == "true" || s == "false"
	}
	n, err := strconv.ParseInt(s, 10, 64)
	return n, err == nil
}

func (m *Manager) isReady(id string) bool {
	l := m.get(id)
	m.mu.Lock()
	defer m.mu.Unlock()
	return running(l.rt) && l.ready
}

// SetGamerules changes rules. A running server uses them at once; others
// use them from their next start on.
func (m *Manager) SetGamerules(ctx context.Context, id string, edits []GameruleEdit) error {
	gamerulesMu.Lock()
	defer gamerulesMu.Unlock()
	in, t, world, err := m.gameruleWorld(ctx, id)
	if err != nil {
		return err
	}
	cur, err := m.Gamerules(ctx, id)
	if err != nil {
		return err
	}
	if len(cur.Sets) == 0 {
		return fmt.Errorf("%w: %w", ErrState, ErrNoWorldYet)
	}
	changes := make([]store.GameruleChange, 0, len(edits))
	for _, e := range edits {
		var r *Gamerule
		for i := range cur.Sets {
			if cur.Sets[i].Dimension != e.Dimension {
				continue
			}
			if j := slices.IndexFunc(cur.Sets[i].Rules, func(r Gamerule) bool { return r.Name == e.Rule }); j >= 0 {
				r = &cur.Sets[i].Rules[j]
			}
		}
		if r == nil || !ruleNameRe.MatchString(e.Rule) {
			return say.Errorf("%w: this world has no rule named %q", ErrInvalid, e.Rule)
		}
		v, ok := e.Value, false
		switch n := e.Value.(type) {
		case bool:
			_, ok = r.Value.(bool)
		case float64:
			_, isInt := r.Value.(int64)
			ok = isInt && n == float64(int32(n))
			v = int64(n)
		case int64:
			_, isInt := r.Value.(int64)
			ok = isInt && n == int64(int32(n)) //nolint:gosec // checks the range
		}
		if !ok {
			return say.Errorf("%w: that value does not fit the rule %q", ErrInvalid, e.Rule)
		}
		changes = append(changes, store.GameruleChange{InstanceID: id, World: world, Dimension: e.Dimension, Rule: e.Rule, Value: templates.Format(v)})
	}
	up := m.isReady(id)
	for _, c := range changes {
		if up {
			if err := m.applyRule(ctx, in, t, c); err != nil {
				return err
			}
			now := time.Now()
			c.AppliedAt = &now
		}
		if err := m.d.Store.PutGameruleChange(ctx, c); err != nil {
			return err
		}
	}
	return nil
}

var ruleNameRe = regexp.MustCompile(`^[A-Za-z0-9_:./-]{1,100}$`)

// errRuleRefused means the game answered, but did not accept a rule.
var errRuleRefused = say.New("the game did not accept the rule")

// applyRule tells the running game.
func (m *Manager) applyRule(ctx context.Context, in store.Instance, t *templates.Template, c store.GameruleChange) error {
	cmd := "gamerule " + c.Rule + " " + c.Value
	if c.Dimension != "" {
		cmd = "execute in " + c.Dimension + " run " + cmd
	}
	out, err := m.rcon(ctx, in, t, cmd)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrAgent, err)
	}
	// "Gamerule x is now set to: y", "Game rule x is already set to y".
	if !strings.Contains(out, "set to") {
		return fmt.Errorf("%w: %w: %s", ErrInvalid, errRuleRefused, strings.TrimSpace(formatCodes.ReplaceAllString(out, "")))
	}
	return nil
}

// applyWaitingRules runs when a server is ready. It sends the rules that
// waited for the start, and those the last run did not save (after a crash).
func (m *Manager) applyWaitingRules(ctx context.Context, id string) {
	_, t, err := m.getWithTemplate(ctx, id)
	if err != nil || !HasGamerules(t) {
		return
	}
	gamerulesMu.Lock()
	defer gamerulesMu.Unlock()
	in, t, world, err := m.gameruleWorld(ctx, id)
	if err != nil {
		m.d.Log.Warn("cannot apply game rules", "instance", id, "err", err)
		return
	}
	changes, err := m.d.Store.GameruleChanges(ctx, id, world)
	if err != nil {
		m.d.Log.Warn("cannot apply game rules", "instance", id, "err", err)
		return
	}
	started := time.Time{}
	l := m.get(id)
	m.mu.Lock()
	if l.rt != nil {
		started = time.Unix(l.rt.GetStartedAtUnix(), 0)
	}
	m.mu.Unlock()
	done := 0
	for _, c := range changes {
		_, saved, err := m.readRules(ctx, id, world, c.Dimension)
		if err != nil {
			return
		}
		// Saved by an earlier run after it was applied: nothing to do.
		if c.AppliedAt != nil && saved.After(*c.AppliedAt) && saved.Before(started) {
			_ = m.d.Store.DropGameruleChange(ctx, c)
			continue
		}
		for try := 0; ; try++ {
			if err = m.applyRule(ctx, in, t, c); err == nil || try == 3 || !m.isReady(id) || errors.Is(err, errRuleRefused) {
				break
			}
			select { // the game opens RCON a moment after it is ready
			case <-ctx.Done():
				return
			case <-time.After(2 * time.Second):
			}
		}
		switch {
		case err == nil:
			now := time.Now()
			c.AppliedAt = &now
			_ = m.d.Store.PutGameruleChange(ctx, c)
			done++
		case errors.Is(err, errRuleRefused):
			_ = m.d.Store.DropGameruleChange(ctx, c)
			m.panel(ctx, id, fmt.Sprintf("The game rule %s could not be set to %s: %v", c.Rule, c.Value, err))
		default:
			m.d.Log.Warn("cannot apply a game rule", "instance", id, "rule", c.Rule, "err", err)
		}
	}
	if done > 0 {
		m.panel(ctx, id, fmt.Sprintf("Applied %d changed game rules.", done))
	}
}
