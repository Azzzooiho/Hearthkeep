// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"context"
	"fmt"
	"slices"
	"time"

	"connectrpc.com/connect"

	"github.com/azzzooiho/hearthkeep/internal/controller/defaults"
	"github.com/azzzooiho/hearthkeep/internal/controller/shelf"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
	"github.com/azzzooiho/hearthkeep/internal/say"
)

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
	if e.Need > e.Total-shelf.Reserve {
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

// learnedNeed is what recorded use says a server really takes with the
// memory it has now, or 0 when it was not seen long enough: ten hours over
// three days, with someone playing if the panel can see that.
func learnedNeed(peaks []store.MemoryPeak, setup string, limit int64, now time.Time) int64 {
	for _, p := range peaks {
		d := p.Limit - limit
		if p.Setup != setup || max(d, -d) > limit/100 || p.Ready < 10*time.Hour || now.Sub(p.Since) < 3*24*time.Hour || p.SeesPlayers && p.Played == 0 {
			continue
		}
		return min(p.Highest+p.Highest/20, limit)
	}
	return 0
}

// shelf reads the machine's memory and what each installed server takes.
// ok is false when the machine cannot be read.
func (m *Manager) shelf(ctx context.Context) (s shelf.Shelf, ok bool, err error) {
	res, err := m.d.Agent.GetHostInfo(ctx, connect.NewRequest(&agentv1.GetHostInfoRequest{}))
	if err != nil {
		m.d.Log.Warn("read the machine's memory", "err", err)
		return s, false, nil
	}
	h := res.Msg.GetHost()
	if h.GetMemoryTotalBytes() == 0 {
		return s, false, nil
	}
	s.Machine = shelf.Machine{
		Total:     int64(h.GetMemoryTotalBytes()),     //nolint:gosec // fits int64
		Available: int64(h.GetMemoryAvailableBytes()), //nolint:gosec // fits int64
		Saves:     compressedOf(h).saves(),
	}
	all, err := m.d.Store.Instances(ctx)
	if err != nil {
		return s, false, err
	}
	know, err := m.memoryKnown(ctx)
	if err != nil {
		return s, false, err
	}
	for _, in := range all {
		if m.isRunning(in.ID) || in.InstallState == store.InstallInstalled {
			s.Servers = append(s.Servers, m.onShelf(in, know))
		}
	}
	return s, true, nil
}

// memoryKnown is what the database knows about all servers' memory.
type memoryKnown struct {
	runs  map[string]store.Run
	peaks map[string][]store.MemoryPeak
}

func (m *Manager) memoryKnown(ctx context.Context) (k memoryKnown, err error) {
	if k.runs, err = m.d.Store.Runs(ctx); err != nil {
		return k, err
	}
	k.peaks, err = m.d.Store.MemoryPeaks(ctx, time.Now().Add(-28*24*time.Hour))
	return k, err
}

func (m *Manager) onShelf(in store.Instance, know memoryKnown) shelf.Server {
	l := m.get(in.ID)
	m.mu.Lock()
	run, usage := running(l.rt), l.usage
	m.mu.Unlock()
	s := shelf.Server{ID: in.ID, Name: in.Name, Running: run}
	if run && usage != nil {
		s.Used = int64(usage.MemoryBytes) //nolint:gosec // fits int64
	}
	for _, p := range know.peaks[in.ID] {
		s.Played += int64(p.Played / time.Second)
	}
	t, err := m.Template(in)
	if err != nil {
		s.Need = s.Used
		return s
	}
	s.Need = memoryNeed(t, in, know.runs[in.ID].PeakMemory)
	if n := learnedNeed(know.peaks[in.ID], memorySetup(in, t), t.MemoryLimitBytes(t.WithDefaults(in.Settings)), time.Now()); n > 0 {
		s.Need = n
	}
	s.Compress = in.CompressedMemory && t.Runtime.Memory.Compress
	return s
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
	sh, known, err := m.shelf(ctx)
	if err != nil {
		return defaults.Memory{}, false, err
	}
	free := int64(-1)
	if known {
		var on []string
		for _, o := range sh.Servers {
			if o.Running {
				on = append(on, o.ID)
			}
		}
		// Compressed memory is no reason to give a new server more.
		a := sh.Check(on)
		free = max(a.Left-a.Squeezed, 0)
	}
	mem, ok := defaults.PickMemory(t, free, want)
	return mem, ok, nil
}

// checkMemory refuses to start a server that would overload the machine.
// When the machine's memory cannot be read, the server may start.
func (m *Manager) checkMemory(ctx context.Context, in store.Instance) error {
	sh, known, err := m.shelf(ctx)
	if err != nil || !known {
		return err
	}
	at := slices.IndexFunc(sh.Servers, func(s shelf.Server) bool { return s.ID == in.ID })
	if at < 0 {
		know, err := m.memoryKnown(ctx)
		if err != nil {
			return err
		}
		sh.Servers = append(sh.Servers, m.onShelf(in, know))
		at = len(sh.Servers) - 1
	}
	if s := &sh.Servers[at]; s.Running {
		// A restart gives back what it holds and starts over.
		sh.Machine.Available += s.Used
		s.Running, s.Used = false, 0
	}
	on := []string{in.ID}
	for _, s := range sh.Servers {
		if s.Running {
			on = append(on, s.ID)
		}
	}
	a := sh.Check(on)
	if a.Fit != shelf.No {
		return nil
	}
	need := sh.Servers[at].Size()
	e := &MemoryError{Need: need, Free: a.Left + need, Total: sh.Machine.Total}
	for _, s := range sh.Servers {
		if !s.Running {
			continue
		}
		l := m.get(s.ID)
		m.mu.Lock()
		players := l.players
		m.mu.Unlock()
		without := slices.DeleteFunc(slices.Clone(on), func(id string) bool { return id == s.ID })
		o := Stoppable{ID: s.ID, Name: s.Name, Frees: s.Size(), Enough: sh.Check(without).Fit != shelf.No}
		if players != nil && players.Sure {
			n := players.Online
			o.Players = &n
		}
		e.Stoppable = append(e.Stoppable, o)
	}
	slices.SortStableFunc(e.Stoppable, func(a, b Stoppable) int { return stopOrder(a) - stopOrder(b) })
	return e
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
