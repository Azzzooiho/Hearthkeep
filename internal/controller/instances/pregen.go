// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

// Making the world in advance with Chunky, so that exploring does not make
// the server lag later. Chunky does the work inside the server; the panel
// says when: it waits while people play, goes on when they left or the
// server started again, and keeps the server awake meanwhile.

import (
	"context"
	"errors"
	"fmt"
	"math"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/say"
)

// States of a job.
const (
	PregenMeasuring = "measuring" // the first seconds, to see how fast this machine is
	PregenMeasured  = "measured"  // waits for the owner to say yes
	PregenRunning   = "running"
	PregenPaused    = "paused" // by the owner, or because of a problem
	PregenDone      = "done"
	PregenCancelled = "cancelled"
)

// PregenDiskFull is the problem of a job that stopped to keep the disk from
// filling up.
const PregenDiskFull = "disk"

// Dimensions that can be made in advance. Chunky knows them by these names
// on every server type.
var Dimensions = []string{"overworld", "the_nether", "the_end"}

const (
	// MaxPregenRadius is in blocks. It is already 400 GB.
	MaxPregenRadius = 50000
	// typicalChunk and typicalRate are what a chunk takes on disk and how
	// many a machine makes per second, before measuring: 16,129 chunks of
	// Paper 26.4.1 took 173 MB and 6 minutes on 4 processors, 2026-12-23.
	typicalChunk = 11 << 10
	typicalRate  = 40.0
	// pregenMinSample is how many chunks a measurement needs to count.
	pregenMinSample = 100
)

// Tests make these shorter.
var (
	pregenInterval = 5 * time.Second
	pregenSample   = 25 * time.Second
	pregenSettle   = 3 * time.Second
	// pregenRateAfter is how long to watch before the speed counts.
	pregenRateAfter = 8 * time.Second
)

// PregenArea is what to make.
type PregenArea struct {
	Dimension string
	X, Z      int
	Radius    int
	Shape     string // square or circle
}

// PregenStatus is a server's job and what it takes.
type PregenStatus struct {
	Tool ToolStatus
	// Job is the last job, or nil.
	Job *store.Pregen
	// Waiting means the job is on hold because people play or the server
	// is off.
	Waiting bool
	// FreeBytes is what the disk has left, without the reserve.
	FreeBytes int64
}

// pregenRun is what the panel knows about Chunky in the server's current
// run.
type pregenRun struct {
	on    bool // it was told to work
	saved time.Time
	// since and from are when it went on and how far it was then. Chunky's
	// own speed is far too high after a pause.
	since time.Time
	from  int64
	// asked is when the panel last sent a command Chunky may ask about.
	asked time.Time
	// measuring is true until measurePregen is done; folder is the size of
	// the dimension before.
	measuring bool
	folder    int64
}

// ChunksFor is how many chunks an area has. For a circle it is close.
func ChunksFor(radius int, shape string) int64 {
	side := int64(2*((radius+15)/16) + 1)
	if shape == "circle" {
		return int64(math.Round(float64(side*side) * math.Pi / 4))
	}
	return side * side
}

// PregenBytes and PregenTime tell what a job still needs.
func PregenBytes(j store.Pregen) int64 {
	per := j.BytesPerChunk
	if per <= 0 {
		per = typicalChunk
	}
	return max(j.Total-j.Chunks, 0) * per
}

// PregenTime is how long a job still takes at its speed so far.
func PregenTime(j store.Pregen) time.Duration {
	rate := j.Rate
	if rate <= 0 {
		rate = typicalRate
	}
	return time.Duration(float64(max(j.Total-j.Chunks, 0)) / rate * float64(time.Second))
}

// Pregen returns a server's job.
func (m *Manager) Pregen(ctx context.Context, id string) (PregenStatus, error) {
	in, _, err := m.getWithTemplate(ctx, id)
	if err != nil {
		return PregenStatus{}, err
	}
	var st PregenStatus
	if st.Tool, err = m.toolStatus(ctx, in, toolChunky); err != nil {
		return st, err
	}
	st.FreeBytes = m.freeDisk(ctx)
	j, err := m.d.Store.Pregen(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return st, nil
	}
	if err != nil {
		return st, err
	}
	st.Job = &j
	st.Waiting = j.State == PregenRunning && (!m.pregenOn(id) || !m.isReady(id))
	return st, nil
}

// freeDisk is the space jobs may fill.
func (m *Manager) freeDisk(ctx context.Context) int64 {
	free := int64(m.hostInfo(ctx).GetDataDiskFreeBytes()) //nolint:gosec // disk sizes fit int64
	return max(free-diskReserve, 0)
}

func (m *Manager) pregenOn(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.pregenOnLocked(id)
}

func (m *Manager) pregenOnLocked(id string) bool {
	r := m.pregens[id]
	return r != nil && r.on
}

func (a PregenArea) check() error {
	switch {
	case !slices.Contains(Dimensions, a.Dimension):
		return say.Errorf("%w: unknown dimension", ErrInvalid)
	case a.Shape != "square" && a.Shape != "circle":
		return say.Errorf("%w: the shape is square or circle", ErrInvalid)
	case a.Radius < 100 || a.Radius > MaxPregenRadius:
		return say.Errorf("%w: the radius must be between 100 and %d blocks", ErrInvalid, MaxPregenRadius)
	case max(a.X, -a.X, a.Z, -a.Z) > 29_000_000:
		return say.Errorf("%w: that is outside the world", ErrInvalid)
	}
	return nil
}

// MeasurePregen starts a job for a few seconds to see how long it takes and
// how much disk space it needs on this machine. The chunks made meanwhile
// are kept.
func (m *Manager) MeasurePregen(ctx context.Context, id string, a PregenArea) error {
	if err := a.check(); err != nil {
		return err
	}
	m.pregenMu.Lock()
	defer m.pregenMu.Unlock()
	in, t, err := m.getWithTemplate(ctx, id)
	if err != nil {
		return err
	}
	tool, err := m.toolStatus(ctx, in, toolChunky)
	switch {
	case err != nil:
		return err
	case !tool.Supported:
		return errNoTool(tool)
	case !tool.Installed:
		return say.Errorf("%w: add Chunky first", ErrState)
	case tool.Restart:
		return errToolRestart(toolChunky)
	case !m.isReady(id):
		return say.Errorf("%w: start the server first. The world can only be made while it runs", ErrState)
	case m.playing(id):
		return say.Errorf("%w: people are playing. Try again when nobody is on, so that they do not notice", ErrState)
	}
	if j, err := m.d.Store.Pregen(ctx, id); err == nil && (j.State == PregenRunning || j.State == PregenMeasuring || j.State == PregenPaused) {
		return say.Errorf("%w: cancel the job that is not finished first", ErrState)
	} else if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	world, err := m.activeWorld(ctx, id, t)
	if err != nil {
		return err
	}
	j := store.Pregen{
		InstanceID: id, World: world, Dimension: a.Dimension, X: a.X, Z: a.Z, Radius: a.Radius, Shape: a.Shape,
		State: PregenMeasuring, Total: ChunksFor(a.Radius, a.Shape),
	}
	// A guess that cannot fit does not need measuring.
	if need, free := PregenBytes(j), m.freeDisk(ctx); need > free {
		return errDisk(need, free)
	}
	size, err := m.size(ctx, id, regionDirs(world, a.Dimension)...)
	if err != nil {
		return err
	}
	m.mu.Lock()
	m.pregens[id] = &pregenRun{on: true, measuring: true, folder: size, asked: time.Now()}
	bg := m.ctx
	m.mu.Unlock()
	if err := m.d.Store.SavePregen(ctx, j); err != nil {
		m.mu.Lock()
		delete(m.pregens, id)
		m.mu.Unlock()
		return err
	}
	m.mapPause(ctx, id, true)
	name := "minecraft:" + a.Dimension
	for _, c := range []string{
		"chunky world " + name, "chunky shape " + a.Shape,
		fmt.Sprintf("chunky center %d %d", a.X, a.Z), fmt.Sprintf("chunky radius %d", a.Radius),
		"chunky start",
	} {
		if err := m.SendCommand(ctx, id, c); err != nil {
			_, _ = m.d.Store.PregenState(context.WithoutCancel(ctx), id, PregenCancelled, "", PregenMeasuring)
			return err
		}
	}
	go m.measurePregen(bg, j)
	return nil
}

func errDisk(need, free int64) error {
	return say.Errorf("%w: this needs about %s, and only %s can be used. Choose a smaller area or free some space", ErrInvalid, gb(need), gb(free))
}

func (m *Manager) measurePregen(ctx context.Context, j store.Pregen) {
	id := j.InstanceID
	m.mu.Lock()
	r := m.pregens[id]
	m.mu.Unlock()
	if r == nil {
		return
	}
	defer func() {
		m.mu.Lock()
		r.measuring = false
		m.mu.Unlock()
	}()
	sleepFor(ctx, pregenSample)
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
	defer cancel()
	m.pregenMu.Lock()
	now, err := m.d.Store.Pregen(ctx, id)
	ours := err == nil && now.State == PregenMeasuring
	if ours {
		m.pregenWork(ctx, now, false)
	}
	m.pregenMu.Unlock()
	if !ours {
		return // finished or cancelled meanwhile
	}
	if err := m.SendCommand(ctx, id, "save-all flush"); err != nil {
		m.d.Log.Debug("save after measuring", "instance", id, "err", err)
	}
	sleepFor(ctx, pregenSettle)
	m.pregenMu.Lock()
	defer m.pregenMu.Unlock()
	now, err = m.d.Store.Pregen(ctx, id)
	if err != nil || now.State != PregenMeasuring {
		return
	}
	size, err := m.size(ctx, id, regionDirs(j.World, j.Dimension)...)
	if err == nil && now.Chunks >= pregenMinSample && size > r.folder {
		now.BytesPerChunk = (size - r.folder) / now.Chunks
		// Chunks that were there before cost nothing and are skipped at
		// once, so a tiny number says that this place is known already.
		now.Measured = now.BytesPerChunk > 2<<10
	}
	if !now.Measured {
		now.BytesPerChunk = typicalChunk
	}
	now.State = PregenMeasured
	if err := m.d.Store.SavePregen(ctx, now); err != nil {
		m.d.Log.Warn("save measurement", "instance", id, "err", err)
	}
}

// StartPregen says yes to a measured job, or goes on with a paused one.
func (m *Manager) StartPregen(ctx context.Context, id string) error {
	j, err := m.d.Store.Pregen(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return say.Errorf("%w: choose an area first", ErrState)
	}
	if err != nil {
		return err
	}
	if need, free := PregenBytes(j), m.freeDisk(ctx); need > free {
		return errDisk(need, free)
	}
	ok, err := m.d.Store.PregenState(ctx, id, PregenRunning, "", PregenMeasured, PregenPaused)
	if err != nil {
		return err
	}
	if !ok {
		return say.Errorf("%w: there is no job to go on with", ErrState)
	}
	m.syncPregen(ctx, id)
	return nil
}

// PausePregen stops a job until StartPregen.
func (m *Manager) PausePregen(ctx context.Context, id string) error {
	ok, err := m.d.Store.PregenState(ctx, id, PregenPaused, "", PregenRunning)
	if err != nil {
		return err
	}
	if !ok {
		return say.Errorf("%w: no job is running", ErrState)
	}
	m.syncPregen(ctx, id)
	return nil
}

// CancelPregen ends a job. What was made stays.
func (m *Manager) CancelPregen(ctx context.Context, id string) error {
	m.pregenMu.Lock()
	defer m.pregenMu.Unlock()
	j, err := m.d.Store.Pregen(ctx, id)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	ok, err := m.d.Store.PregenState(ctx, id, PregenCancelled, "", PregenMeasuring, PregenMeasured, PregenRunning, PregenPaused)
	if err != nil {
		return err
	}
	if !ok {
		return say.Errorf("%w: there is no job to cancel", ErrState)
	}
	m.mu.Lock()
	if r := m.pregens[id]; r != nil {
		r.on = false
	} else {
		m.pregens[id] = &pregenRun{}
	}
	m.pregens[id].asked = time.Now()
	m.mu.Unlock()
	if m.isReady(id) {
		// Chunky forgets it. After a restart without this it only waits,
		// and the next job replaces it.
		if err := m.SendCommand(ctx, id, "chunky cancel minecraft:"+j.Dimension); err != nil {
			return err
		}
		m.mapPause(ctx, id, false)
	}
	return nil
}

// regionDirs are where a dimension's chunks are: 26.1 and newer keep all
// dimensions in the world's folder, older Paper has a folder for each.
func regionDirs(world, dimension string) []string {
	dirs := []string{path.Join(world, "dimensions", "minecraft", dimension, "region")}
	switch dimension {
	case "overworld":
		dirs = append(dirs, path.Join(world, "region"))
	case "the_nether":
		dirs = append(dirs, path.Join(world, "DIM-1", "region"), path.Join(world+"_nether", "DIM-1", "region"))
	case "the_end":
		dirs = append(dirs, path.Join(world, "DIM1", "region"), path.Join(world+"_the_end", "DIM1", "region"))
	}
	return dirs
}

func (m *Manager) playing(id string) bool {
	p := m.Players(id)
	return p != nil && p.Online > 0
}

func (m *Manager) pregenLoop(ctx context.Context) {
	t := time.NewTicker(pregenInterval)
	defer t.Stop()
	for {
		jobs, err := m.d.Store.Pregens(ctx)
		if err != nil && ctx.Err() == nil {
			m.d.Log.Warn("pre-generation", "err", err)
		}
		for _, j := range jobs {
			switch j.State {
			case PregenRunning:
				m.syncPregen(ctx, j.InstanceID)
			case PregenMeasuring:
				// The panel or the server restarted while measuring.
				m.mu.Lock()
				r := m.pregens[j.InstanceID]
				lost := r == nil || !r.measuring
				m.mu.Unlock()
				if lost {
					_, _ = m.d.Store.PregenState(ctx, j.InstanceID, PregenMeasured, "", PregenMeasuring)
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// syncPregen makes Chunky do what the job says: work while nobody plays,
// wait otherwise.
func (m *Manager) syncPregen(ctx context.Context, id string) {
	m.pregenMu.Lock()
	defer m.pregenMu.Unlock()
	if !m.isReady(id) {
		return
	}
	j, err := m.d.Store.Pregen(ctx, id)
	if err != nil {
		return
	}
	if j.State == PregenRunning && m.freeDisk(ctx) <= 0 {
		if ok, err := m.d.Store.PregenState(ctx, id, PregenPaused, PregenDiskFull, PregenRunning); err != nil || !ok {
			return
		}
		j.State = PregenPaused
		m.panel(ctx, id, "The disk is almost full, so making the world in advance was paused.")
	}
	p := m.Players(id)
	m.pregenWork(ctx, j, j.State == PregenRunning && p != nil && p.Online == 0)
}

// pregenWork tells Chunky to go on or to wait, unless it does already.
func (m *Manager) pregenWork(ctx context.Context, j store.Pregen, on bool) {
	id := j.InstanceID
	m.mu.Lock()
	r := m.pregens[id]
	if r == nil {
		r = &pregenRun{}
		m.pregens[id] = r
	}
	if r.on == on {
		m.mu.Unlock()
		return
	}
	r.on, r.since = on, time.Time{}
	m.mu.Unlock()
	cmd := "chunky pause minecraft:" + j.Dimension
	if on {
		m.mapPause(ctx, id, true)
		cmd = "chunky continue minecraft:" + j.Dimension
	}
	if err := m.SendCommand(ctx, id, cmd); err != nil {
		m.d.Log.Warn("pre-generation", "instance", id, "err", err)
		m.mu.Lock()
		r.on = !on
		m.mu.Unlock()
		return
	}
	if !on {
		m.mapPause(ctx, id, false)
	}
}

// The start is part of the pattern, so that nobody can fake it in the chat.
//
// Chunky 1.5: "Task running for minecraft:overworld. Processed: 105 chunks
// (23.81%), ETA: 0:00:06, Rate: 49.6 cps, Current: -9, -5" and "Task
// finished for minecraft:overworld. Processed: 441 chunks (100.00%)...".
var (
	pregenLine = regexp.MustCompile(`\]: (?:System chat: )?\[Chunky\] Task (running|finished) for (?:minecraft:)?([a-z_]+)\. Processed: (\d+) chunks \(([\d.,]+)%\)`)
	// Chunky asks before it cancels a job or starts one over an unfinished
	// one. Only the answers to the panel's own commands are given: a blind
	// "confirm" could agree to deleting chunks somebody typed.
	pregenAsks = regexp.MustCompile(`\]: (?:System chat: )?\[Chunky\] (?:Cancelled tasks cannot be continued|A task was already started)`)
	joinedLine = regexp.MustCompile(`: \S+ joined the game$`)
)

// notePregen follows Chunky's messages in the console.
func (m *Manager) notePregen(ctx context.Context, id, line string) {
	if strings.Contains(line, " joined the game") && joinedLine.MatchString(line) && m.pregenOn(id) {
		// Do not wait for the next look at the player list.
		go func() {
			m.refreshPlayers(ctx, id)
			m.syncPregen(ctx, id)
		}()
		return
	}
	if pregenAsks.MatchString(line) {
		m.mu.Lock()
		r := m.pregens[id]
		ours := r != nil && time.Since(r.asked) < 15*time.Second
		if ours {
			r.asked = time.Time{}
		}
		m.mu.Unlock()
		if ours {
			if err := m.SendCommand(ctx, id, "chunky confirm"); err != nil {
				m.d.Log.Warn("pre-generation", "instance", id, "err", err)
			}
		}
		return
	}
	if !strings.Contains(line, "Processed: ") {
		return
	}
	g := pregenLine.FindStringSubmatch(line)
	if g == nil {
		return
	}
	chunks, _ := strconv.ParseInt(g[3], 10, 64)
	m.mu.Lock()
	r := m.pregens[id]
	if r == nil {
		// The panel restarted while Chunky was working.
		r = &pregenRun{on: true}
		m.pregens[id] = r
	}
	now := time.Now()
	if r.since.IsZero() || chunks < r.from {
		r.since, r.from = now, chunks
	}
	rate := 0.0 // keeps the old one
	if d := now.Sub(r.since); d >= pregenRateAfter {
		rate = float64(chunks-r.from) / d.Seconds()
	}
	due := time.Since(r.saved) >= 2*time.Second || g[1] == "finished"
	if due {
		r.saved = time.Now()
	}
	if g[1] == "finished" {
		r.on = false
	}
	m.mu.Unlock()
	if !due {
		return
	}
	j, err := m.d.Store.Pregen(ctx, id)
	if err != nil || j.Dimension != g[2] {
		return // somebody's own job
	}
	if err := m.d.Store.PregenProgress(ctx, id, min(chunks, j.Total), rate); err != nil {
		m.d.Log.Debug("pre-generation progress", "instance", id, "err", err)
	}
	if g[1] == "finished" {
		if ok, err := m.d.Store.PregenState(ctx, id, PregenDone, "", PregenMeasuring, PregenRunning, PregenPaused); err == nil && ok {
			m.auditSystem(ctx, "pregen.done", id, map[string]any{"dimension": j.Dimension, "radius": j.Radius})
		}
		m.mapPause(ctx, id, false)
	}
}
