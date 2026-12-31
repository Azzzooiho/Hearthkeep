// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"context"
	"fmt"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/controller/memlearn"
	"github.com/azzzooiho/hearthkeep/internal/controller/shelf"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	"github.com/azzzooiho/hearthkeep/internal/say"
)

// MemoryAdvice is what the panel learned about a server's memory.
type MemoryAdvice struct {
	memlearn.Advice
	// Waiting means that the memory changed and counts from the next start.
	Waiting bool
	// StopWhenEmpty is set when the server stops when nobody plays.
	StopWhenEmpty bool
}

type cachedAdvice struct {
	key string
	a   memlearn.Advice
}

func memoryKind(t *templates.Template) memlearn.Kind {
	switch t.Runtime.Memory.Kind {
	case templates.MemoryJava:
		return memlearn.Java
	case templates.MemoryFixed:
		return memlearn.Fixed
	}
	return memlearn.Plain
}

// MemoryAdvice works out what to say about a server's memory, or nil when
// the game has no memory setting.
func (m *Manager) MemoryAdvice(ctx context.Context, id string) (*MemoryAdvice, error) {
	in, t, err := m.getWithTemplate(ctx, id)
	if err != nil {
		return nil, err
	}
	sh, _, err := m.shelf(ctx)
	if err != nil {
		return nil, err
	}
	return m.memoryAdvice(ctx, in, t, sh)
}

func (m *Manager) memoryAdvice(ctx context.Context, in store.Instance, t *templates.Template, sh shelf.Shelf) (*MemoryAdvice, error) {
	rule := t.Runtime.Memory
	set := t.SettingByKey(rule.Setting)
	if set == nil {
		return nil, nil
	}
	vals := t.WithDefaults(in.Settings)
	now, _ := vals[rule.Setting].(int64)
	limit := t.MemoryLimitBytes(vals)
	l := m.get(in.ID)
	m.mu.Lock()
	out := &MemoryAdvice{StopWhenEmpty: in.StopWhenEmpty > 0}
	if running(l.rt) && l.usage != nil && l.usage.MemoryLimit > 0 {
		d := int64(l.usage.MemoryLimit) - limit //nolint:gosec // fits int64
		out.Waiting = max(d, -d) > limit/100
	}
	cached := l.advice
	m.mu.Unlock()

	choices, err := m.d.Store.MemoryChoices(ctx, in.ID)
	if err != nil {
		return nil, err
	}
	setup, at := memorySetup(in, t), time.Now()
	// The recorder writes every ten minutes, so more often nothing is new.
	key := fmt.Sprint(setup, now, len(choices), memorySlot(at), sh.Machine.Total)
	if cached != nil && cached.key == key {
		out.Advice = cached.a
		return out, nil
	}
	use, err := m.d.Store.MemoryUse(ctx, in.ID, time.Unix(0, 0))
	if err != nil {
		return nil, err
	}
	ask := memlearn.Input{
		Kind: memoryKind(t), Now: at, Use: use, Setup: setup, Setting: int(now), Min: t.Requirements.MinMemoryMiB, Choices: choices,
		LimitOf: func(mib int) int64 {
			return t.MemoryLimitBytes(templates.Values{rule.Setting: int64(mib)})
		},
	}
	if set.Min != nil {
		ask.Min = max(ask.Min, int(*set.Min))
	}
	if set.Max != nil {
		ask.Max = int(*set.Max)
	}
	if sh.Machine.Total > 0 {
		ask.Machine = sh.Room()
	}
	out.Advice = memlearn.Judge(ask)
	m.mu.Lock()
	l.advice = &cachedAdvice{key, out.Advice}
	m.mu.Unlock()
	return out, nil
}

// errAdviceChanged is said when a page shows an older suggestion.
func errAdviceChanged() error {
	return say.Errorf("%w: the suggestion has changed since you opened this page. Look at it again", ErrState)
}

// FollowMemoryAdvice gives a server the suggested memory. to is what the
// user saw, so nobody agrees to something else.
func (m *Manager) FollowMemoryAdvice(ctx context.Context, id string, to int, by string) error {
	a, err := m.MemoryAdvice(ctx, id)
	if err != nil {
		return err
	}
	if a == nil || a.To != to || a.To == a.From {
		return errAdviceChanged()
	}
	kind := store.MemoryApplied
	if a.State == memlearn.Back {
		kind = store.MemoryUndone
	}
	return m.changeMemory(ctx, id, kind, a.From, a.To, by)
}

// UndoMemoryAdvice goes back to the memory from before the last suggestion
// that was followed.
func (m *Manager) UndoMemoryAdvice(ctx context.Context, id, by string) error {
	a, err := m.MemoryAdvice(ctx, id)
	if err != nil {
		return err
	}
	if a == nil || a.Undo == nil {
		return say.Errorf("%w: there is nothing to undo, because the memory was changed since", ErrState)
	}
	return m.changeMemory(ctx, id, store.MemoryUndone, a.Undo.To, a.Undo.From, by)
}

// KeepMemory says no to a suggestion for a month.
func (m *Manager) KeepMemory(ctx context.Context, id string, to int, by string) error {
	a, err := m.MemoryAdvice(ctx, id)
	if err != nil {
		return err
	}
	if a == nil || a.To != to || a.To == a.From {
		return errAdviceChanged()
	}
	return m.memoryChoice(ctx, id, store.MemoryKept, a.From, a.To, by)
}

func (m *Manager) changeMemory(ctx context.Context, id, kind string, from, to int, by string) error {
	_, t, err := m.getWithTemplate(ctx, id)
	if err != nil {
		return err
	}
	if _, err := m.SaveSettings(ctx, id, map[string]any{t.Runtime.Memory.Setting: int64(to)}); err != nil {
		return err
	}
	return m.memoryChoice(ctx, id, kind, from, to, by)
}

func (m *Manager) memoryChoice(ctx context.Context, id, kind string, from, to int, by string) error {
	return m.d.Store.AddMemoryChoice(ctx, store.MemoryChoice{
		InstanceID: id, At: time.Now(), Kind: kind, From: from, To: to, Setup: m.memorySetupOf(ctx, id), By: by,
	})
}

// Shelf is the machine's memory with all servers on it.
type Shelf struct {
	shelf.Shelf
	// Known is false when the machine could not be read.
	Known bool
	// Smaller is what a server would take with the panel's suggestion.
	Smaller map[string]int64
}

// Shelf shows what fits together.
func (m *Manager) Shelf(ctx context.Context) (Shelf, error) {
	sh, known, err := m.shelf(ctx)
	if err != nil {
		return Shelf{}, err
	}
	out := Shelf{Shelf: sh, Known: known, Smaller: map[string]int64{}}
	advice, err := m.allAdvice(ctx, sh)
	if err != nil {
		return out, err
	}
	for _, s := range sh.Servers {
		if a := advice[s.ID]; a != nil && a.State == memlearn.Lower {
			out.Smaller[s.ID] = max(s.Need-int64(a.From-a.To)<<20, a.Need)
		}
	}
	return out, nil
}

// AllMemoryAdvice is the advice for every server that has some.
func (m *Manager) AllMemoryAdvice(ctx context.Context) (map[string]*MemoryAdvice, error) {
	sh, _, err := m.shelf(ctx)
	if err != nil {
		return nil, err
	}
	return m.allAdvice(ctx, sh)
}

func (m *Manager) allAdvice(ctx context.Context, sh shelf.Shelf) (map[string]*MemoryAdvice, error) {
	all, err := m.d.Store.Instances(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]*MemoryAdvice{}
	for _, in := range all {
		t, err := m.Template(in)
		if err != nil || in.InstallState != store.InstallInstalled {
			continue
		}
		a, err := m.memoryAdvice(ctx, in, t, sh)
		if err != nil {
			return nil, err
		}
		if a != nil {
			out[in.ID] = a
		}
	}
	return out, nil
}
