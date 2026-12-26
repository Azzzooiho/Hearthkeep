// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"context"
	"fmt"
	"slices"

	"connectrpc.com/connect"

	"github.com/azzzooiho/hearthkeep/internal/controller/defaults"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
	"github.com/azzzooiho/hearthkeep/internal/say"
)

// memoryReserve is kept free for the system and the panel.
const memoryReserve = 512 << 20

// MemoryError says that a server would not fit into the memory that is
// free. Its text names no other server, because the console shows it to
// people who may not see them.
type MemoryError struct {
	// Need is what the server uses in practice, Free what it could have
	// and Total what the machine has.
	Need, Free, Total int64
	// Stoppable are running servers, the best to stop first.
	Stoppable []Stoppable
}

// Stoppable is a running server and what stopping it frees.
type Stoppable struct {
	ID    string
	Name  string
	Frees int64
	// Enough means that stopping only this server makes room.
	Enough bool
	// Players is how many are online, or nil when unknown.
	Players *int
}

func (e *MemoryError) Error() string {
	msg := fmt.Sprintf("Not enough memory: the server needs about %s, but only %s is free.", gb(e.Need), gb(max(e.Free, 0)))
	if e.Need > e.Total-memoryReserve {
		return msg + fmt.Sprintf(" The whole machine has %s, so it needs more memory to run this server.", gb(e.Total))
	}
	return msg + " Stop another server first."
}

// gb writes bytes the way people talk about memory.
func gb(n int64) string {
	g := float64(n) / (1 << 30)
	if g >= 9.95 {
		return fmt.Sprintf("%.0f GB", g)
	}
	return fmt.Sprintf("%.1f GB", g)
}

// memoryNeed is what a server is expected to use: what the template says
// is typical (or the memory its settings give the game), or more if its
// last run used more, but never more than its limit.
func memoryNeed(t *templates.Template, in store.Instance, lastPeak int64) int64 {
	vals := t.WithDefaults(in.Settings)
	r := t.Runtime.Memory
	need := int64(r.TypicalMiB) << 20
	if need == 0 && r.Setting != "" {
		mib, _ := vals[r.Setting].(int64)
		need = mib << 20
	}
	need = max(need, lastPeak)
	if limit := t.MemoryLimitBytes(vals); limit > 0 {
		need = min(need, limit)
	}
	return need
}

// expectedFree is the memory another server could use: what is free, less
// what running servers are still expected to grow to. The server except
// counts as stopped. total is 0 when the machine cannot be read.
func (m *Manager) expectedFree(ctx context.Context, except string, runs map[string]store.Run) (free, total int64, others []Stoppable, err error) {
	res, err := m.d.Agent.GetHostInfo(ctx, connect.NewRequest(&agentv1.GetHostInfoRequest{}))
	if err != nil {
		m.d.Log.Warn("memory check skipped", "instance", except, "err", err)
		return 0, 0, nil, nil
	}
	total = int64(res.Msg.GetHost().GetMemoryTotalBytes())          //nolint:gosec // fits int64
	available := int64(res.Msg.GetHost().GetMemoryAvailableBytes()) //nolint:gosec // fits int64
	if total == 0 {
		return 0, 0, nil, nil
	}
	all, err := m.d.Store.Instances(ctx)
	if err != nil {
		return 0, 0, nil, err
	}
	free = available - memoryReserve
	for _, o := range all {
		l := m.get(o.ID)
		m.mu.Lock()
		run, usage, players := running(l.rt), l.usage, l.players
		m.mu.Unlock()
		if !run {
			continue
		}
		var used int64
		if usage != nil {
			used = int64(usage.MemoryBytes) //nolint:gosec // fits int64
		}
		if o.ID == except {
			free += used // a restart gives it back first
			continue
		}
		expected := used
		if ot, err := m.Template(o); err == nil {
			expected = max(used, memoryNeed(ot, o, runs[o.ID].PeakMemory))
		}
		free -= expected - used
		s := Stoppable{ID: o.ID, Name: o.Name, Frees: expected}
		if players != nil && players.Sure {
			n := players.Online
			s.Players = &n
		}
		others = append(others, s)
	}
	return free, total, others, nil
}

// CompressedMemory is the machine's compressed memory in bytes: how much
// fits, how much is put away now and the memory that takes.
type CompressedMemory struct{ Size, Stored, Used int64 }

func (m *Manager) compressedMemory(ctx context.Context) CompressedMemory {
	res, err := m.d.Agent.GetHostInfo(ctx, connect.NewRequest(&agentv1.GetHostInfoRequest{}))
	if err != nil {
		m.d.Log.Warn("read compressed memory", "err", err)
		return CompressedMemory{}
	}
	return compressedOf(res.Msg.GetHost())
}

// MachineMemory is the machine's compressed memory and what depends on it.
type MachineMemory struct {
	CompressedMemory
	// LXC is true in a container that shares its host's memory settings.
	LXC bool
	// Running names the running servers that may have memory put away.
	Running []string
}

// MachineMemory reads the machine's compressed memory.
func (m *Manager) MachineMemory(ctx context.Context) (MachineMemory, error) {
	res, err := m.d.Agent.GetHostInfo(ctx, connect.NewRequest(&agentv1.GetHostInfoRequest{}))
	if err != nil {
		return MachineMemory{}, err
	}
	out := MachineMemory{CompressedMemory: compressedOf(res.Msg.GetHost()), LXC: res.Msg.GetHost().GetIsContainer()}
	all, err := m.d.Store.Instances(ctx)
	if err != nil {
		return out, err
	}
	for _, in := range all {
		l := m.get(in.ID)
		m.mu.Lock()
		run := running(l.rt)
		m.mu.Unlock()
		// The game counts, not the server's switch: that may have changed
		// since the server started.
		if t, err := m.Template(in); run && err == nil && t.Runtime.Memory.Compress {
			out.Running = append(out.Running, in.Name)
		}
	}
	return out, nil
}

func compressedOf(h *agentv1.HostInfo) CompressedMemory {
	c := h.GetCompressedMemory()
	return CompressedMemory{Size: int64(c.GetSizeBytes()), Stored: int64(c.GetStoredBytes()), Used: int64(c.GetUsedBytes())} //nolint:gosec // memory sizes fit int64
}

// saves is what compressing can still free, on the careful guess that
// memory shrinks to half.
func (c CompressedMemory) saves() int64 { return max(c.Size-c.Stored, 0) / 2 }

// SetCompressedMemory changes whether the system may compress memory this
// server does not use. It counts from the next start.
func (m *Manager) SetCompressedMemory(ctx context.Context, id string, on bool) error {
	_, t, err := m.getWithTemplate(ctx, id)
	if err != nil {
		return err
	}
	if on && !t.Runtime.Memory.Compress {
		return say.Errorf("%w: compressed memory does not help this game", ErrInvalid)
	}
	return m.d.Store.SetCompressedMemory(ctx, id, on)
}

// SuggestMemory picks the memory for a new server of a game. want is what
// its content needs, or 0. The second result is false when the game has no
// memory setting.
func (m *Manager) SuggestMemory(ctx context.Context, templateID string, want int) (defaults.Memory, bool, error) {
	t, ok := m.d.Templates.Get(templateID)
	if !ok {
		return defaults.Memory{}, false, ErrUnknownTemplate
	}
	runs, err := m.d.Store.Runs(ctx)
	if err != nil {
		return defaults.Memory{}, false, err
	}
	free, total, _, err := m.expectedFree(ctx, "", runs)
	if err != nil {
		return defaults.Memory{}, false, err
	}
	if total == 0 {
		free = -1
	} else {
		free = max(free, 0)
	}
	mem, ok := defaults.PickMemory(t, free, want)
	return mem, ok, nil
}

// checkMemory refuses to start a server that would overload the machine.
// When the machine's memory cannot be read, the server may start.
func (m *Manager) checkMemory(ctx context.Context, in store.Instance, t *templates.Template) error {
	runs, err := m.d.Store.Runs(ctx)
	if err != nil {
		return err
	}
	free, total, others, err := m.expectedFree(ctx, in.ID, runs)
	if err != nil || total == 0 {
		return err
	}
	need := memoryNeed(t, in, runs[in.ID].PeakMemory)
	if in.CompressedMemory && t.Runtime.Memory.Compress {
		free += min(m.compressedMemory(ctx).saves(), need/4)
	}
	if need <= free {
		return nil
	}
	for i := range others {
		others[i].Enough = need <= free+others[i].Frees
	}
	slices.SortStableFunc(others, func(a, b Stoppable) int { return stopOrder(a) - stopOrder(b) })
	return &MemoryError{Need: need, Free: free, Total: total, Stoppable: others}
}

// stopOrder puts servers first that make enough room and have no players.
func stopOrder(s Stoppable) int {
	n := 0
	if !s.Enough {
		n += 2
	}
	if s.Players == nil || *s.Players > 0 {
		n++
	}
	return n
}
