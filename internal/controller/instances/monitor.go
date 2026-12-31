// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/say"

	"connectrpc.com/connect"

	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
)

// Intervals of the background loops.
const (
	statsInterval = time.Second
	// historyEvery is how many readings pass between two points of the graphs.
	historyEvery = 5
	// usageFresh is how old a reading may be and still count as live.
	usageFresh      = 10 * time.Second
	playersInterval = 30 * time.Second
	rollupInterval  = time.Hour
	// recentPoints is how many live samples are kept (10 minutes at 5 s).
	recentPoints = 120
)

// Run starts background work and blocks until ctx is cancelled. Game
// servers keep running when the panel stops.
func (m *Manager) Run(ctx context.Context) {
	m.mu.Lock()
	m.ctx = ctx
	m.mu.Unlock()
	if n, err := m.d.Store.ResetInterruptedInstalls(ctx); err != nil {
		m.d.Log.Error("reset interrupted installs", "err", err)
	} else if n > 0 {
		m.d.Log.Warn("installs were interrupted by a panel restart", "count", n)
		m.undoAllUnfinished(ctx)
	}
	m.tidyPacks(0) // half-finished uploads and downloads
	m.cleanInterruptedBackups(ctx)
	m.resumeSeasons(ctx)
	m.loadProblems(ctx)
	go m.watchLoop(ctx)
	go m.statsLoop(ctx)
	go m.playersLoop(ctx)
	go m.rollupLoop(ctx)
	go m.doorLoop(ctx)
	go m.countLoop(ctx)
	go m.raceLoop(ctx)
	go m.memoryLoop(ctx)
	go m.pregenLoop(ctx)
	go m.mapLoop(ctx)
	go m.copyLoop(ctx)
	go m.autostart(ctx)
	<-ctx.Done()
}

// sync loads the state of every container from the agent.
func (m *Manager) sync(ctx context.Context) error {
	res, err := m.d.Agent.ListInstances(ctx, connect.NewRequest(&agentv1.ListInstancesRequest{}))
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, rt := range res.Msg.GetInstances() {
		seen[rt.GetInstanceId()] = true
		m.setRuntime(rt, false)
	}
	m.mu.Lock()
	var gone []*agentv1.InstanceRuntime
	for id, l := range m.live {
		if !seen[id] && l.rt.GetState() != agentv1.ContainerState_CONTAINER_STATE_ABSENT {
			gone = append(gone, &agentv1.InstanceRuntime{InstanceId: id, State: agentv1.ContainerState_CONTAINER_STATE_ABSENT})
		}
	}
	m.mu.Unlock()
	for _, rt := range gone {
		m.setRuntime(rt, false)
	}
	return nil
}

func (m *Manager) watchLoop(ctx context.Context) {
	backoff := time.Second
	for ctx.Err() == nil {
		err := m.watchOnce(ctx)
		if ctx.Err() != nil {
			return
		}
		m.d.Log.Warn("instance watch ended; retrying", "err", err, "in", backoff)
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, 30*time.Second)
	}
}

func (m *Manager) watchOnce(ctx context.Context) error {
	stream, err := m.d.Agent.WatchInstances(ctx, connect.NewRequest(&agentv1.WatchInstancesRequest{}))
	if err != nil {
		return err
	}
	defer func() { _ = stream.Close() }()
	// Subscribe first, then sync, so no event falls between the two.
	if err := m.sync(ctx); err != nil {
		return err
	}
	for stream.Receive() {
		if rt := stream.Msg().GetRuntime(); rt != nil {
			m.setRuntime(rt, false)
		}
	}
	if err := stream.Err(); err != nil {
		return err
	}
	return errors.New("stream closed")
}

// setRuntime records what the agent reports and reacts to changes:
// a container that started gets a console monitor (for ready detection),
// one that stopped unexpectedly is reported as a crash.
func (m *Manager) setRuntime(rt *agentv1.InstanceRuntime, _ bool) {
	if rt == nil {
		return
	}
	id := rt.GetInstanceId()
	l := m.get(id)
	m.mu.Lock()
	prev := l.rt
	l.rt = rt
	wasRunning := running(prev)
	nowRunning := running(rt)
	newRun := nowRunning && (!wasRunning || prev.GetContainerId() != rt.GetContainerId() || prev.GetStartedAtUnix() != rt.GetStartedAtUnix())
	busy := l.busy
	if newRun {
		l.ready = false
		l.players = nil
		l.usage = nil
		l.progress, l.problem, l.notices = nil, nil, nil
		l.emptySince = time.Time{}
		delete(m.pregens, id) // Chunky waits after a start
		if l.stopMonitor != nil {
			l.stopMonitor()
		}
		mctx, cancel := context.WithCancel(m.ctx) // m.mu is held
		l.stopMonitor = cancel
		go m.monitor(mctx, id, rt.GetStartedAtUnix())
	}
	if !nowRunning {
		l.ready = false
		l.players = nil
		l.usage = nil
		if l.stopMonitor != nil {
			l.stopMonitor()
			l.stopMonitor = nil
		}
	}
	bucket, memory := l.bucket, l.memory
	if wasRunning && !nowRunning {
		l.bucket, l.memory = nil, nil
	}
	m.mu.Unlock()

	if wasRunning && !nowRunning {
		ctx := context.WithoutCancel(m.bg())
		if bucket != nil {
			m.storePeak(ctx, id, bucket.memMax, bucket.cpuMax)
		}
		m.storeMemory(ctx, id, memory, rt.GetOomKilled())
		if err := m.d.Store.RunEnded(ctx, id, time.Now()); err != nil {
			m.d.Log.Warn("record end of run", "instance", id, "err", err)
		}
		go m.countPlayers(m.bg(), id) // the game saved everything
		go m.importRacesSoon(m.bg(), id)
	}
	if wasRunning && rt.GetState() == agentv1.ContainerState_CONTAINER_STATE_EXITED && busy != opStopping && busy != opRestarting {
		m.onUnexpectedExit(id, rt)
	}
}

// monitor follows a run's console to see when the game is ready and, for
// games that log joins and leaves, who is online.
func (m *Manager) monitor(ctx context.Context, id string, startedAt int64) {
	in, err := m.d.Store.Instance(ctx, id)
	if err != nil {
		return
	}
	t, err := m.Template(in)
	if err != nil {
		return
	}
	setup, live := memorySetup(in, t), m.get(id)
	m.mu.Lock()
	live.setup = setup
	if live.memory != nil && live.memory.u.Setup == "" {
		live.memory.u.Setup = setup
	}
	m.mu.Unlock()
	if err := m.d.Store.ServerStarted(ctx, id, time.Unix(startedAt, 0)); err != nil {
		m.d.Log.Debug("record players", "instance", id, "err", err)
	}
	if err := m.d.Store.RunStarted(ctx, id, time.Unix(startedAt, 0)); err != nil {
		m.d.Log.Warn("record start of run", "instance", id, "err", err)
	}
	if res, err := m.d.Agent.GetInstanceImage(ctx, connect.NewRequest(&agentv1.GetInstanceImageRequest{InstanceId: id})); err != nil {
		m.d.Log.Debug("record image", "instance", id, "err", err)
	} else if err := m.d.Store.RunImage(ctx, id, res.Msg.GetImage(), res.Msg.GetDigest()); err != nil {
		m.d.Log.Warn("record image", "instance", id, "err", err)
	}
	if typical, err := m.d.Store.TypicalStart(ctx, id); err == nil {
		l := m.get(id)
		m.mu.Lock()
		l.typicalStart = typical
		m.mu.Unlock()
	}
	var ready *regexp.Regexp
	var pl *playerLog
	stages := newStageTracker(t.Lifecycle.Stages)
	if t.Players != nil && t.Players.Log != nil {
		pl = newPlayerLog(t, in.Settings)
	}
	if t.Lifecycle.Ready == "" {
		m.markReady(id, startedAt)
		if pl != nil {
			// Followed from its start, so it began empty.
			pl.sure = time.Since(time.Unix(startedAt, 0)) < time.Minute
			m.setPlayers(id, pl.players())
		}
	} else {
		ready = compiled(t.Lifecycle.Ready)
	}
	deaths := HasStats(t)
	if ready == nil && pl == nil && !deaths {
		return
	}
	since := startedAt * 1000
	backoff := time.Second
	for ctx.Err() == nil {
		stream, err := m.d.Agent.AttachConsole(ctx, connect.NewRequest(&agentv1.AttachConsoleRequest{InstanceId: id, History: 2000}))
		if err == nil {
			for stream.Receive() {
				for _, line := range stream.Msg().GetLines() {
					if line.GetTimeUnixMs() < since || !gameLine(line) {
						continue
					}
					// After a reconnect the history repeats: skip what was seen.
					since = line.GetTimeUnixMs()
					if ready != nil {
						if stages.line(line.GetText()) {
							p := stages.p
							m.setProgress(id, &p)
						}
						m.noteMinor(id, t, line.GetText())
					}
					if ready != nil && ready.MatchString(line.GetText()) {
						ready = nil
						took := time.UnixMilli(line.GetTimeUnixMs()).Sub(time.Unix(startedAt, 0))
						if err := m.d.Store.StartTook(ctx, id, time.Unix(startedAt, 0), max(took, time.Second)); err != nil {
							m.d.Log.Debug("record start time", "instance", id, "err", err)
						}
						m.markReady(id, startedAt)
						if pl != nil {
							pl.sure = true
							m.setPlayers(id, pl.players())
						}
					}
					if deaths {
						m.notePregen(ctx, id, line.GetText())
						m.noteDeath(ctx, id, line.GetText(), time.UnixMilli(line.GetTimeUnixMs()))
					}
					if pl != nil {
						if j := pl.line(line.GetText()); j != nil {
							m.setPlayers(id, pl.players())
							if err := m.recordEvent(ctx, id, j, time.UnixMilli(line.GetTimeUnixMs())); err != nil {
								m.d.Log.Debug("record player", "instance", id, "err", err)
							}
						}
					}
				}
				if ready == nil && pl == nil && !deaths {
					_ = stream.Close()
					return
				}
			}
			_ = stream.Close()
			since++ // the last line was handled
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, 10*time.Second)
	}
}

// recordEvent notes a join or leave at the time the game logged it: after a
// panel restart, old lines are read again.
func (m *Manager) recordEvent(ctx context.Context, id string, j *playerEvent, at time.Time) error {
	switch {
	case j.name == "":
		return nil
	case j.joined:
		return m.d.Store.PlayerJoined(ctx, id, j.name, j.id, at)
	}
	return m.d.Store.PlayerLeft(ctx, id, j.name, at)
}

// playerLog tracks who is online from join and leave lines.
type playerLog struct {
	ids                map[string]string
	join, leave, count *regexp.Regexp
	max                int
	online             []string
	// counted is the last count a count line gave, or -1.
	counted int
	// sure is true once the whole run, or a count, was seen.
	sure bool
}

type playerEvent struct {
	name, id string
	joined   bool
}

func newPlayerLog(t *templates.Template, settings templates.Values) *playerLog {
	lg := t.Players.Log
	pl := &playerLog{online: []string{}, ids: map[string]string{}, counted: -1}
	if lg.Join != "" {
		pl.join = compiled(lg.Join)
	}
	if lg.Leave != "" {
		pl.leave = compiled(lg.Leave)
	}
	if lg.Count != "" {
		pl.count = compiled(lg.Count)
	}
	if k := t.Players.Log.MaxSetting; k != "" {
		if n, err := strconv.Atoi(templates.Format(t.WithDefaults(settings)[k])); err == nil {
			pl.max = n
		}
	}
	return pl
}

func group(re *regexp.Regexp, m []string, name string) string {
	if i := re.SubexpIndex(name); i >= 0 && i < len(m) {
		return strings.TrimSpace(m[i])
	}
	return ""
}

// line handles one console line and returns the event it was, if any.
func (p *playerLog) line(text string) *playerEvent {
	if p.count != nil {
		if m := p.count.FindStringSubmatch(text); m != nil {
			if n, err := strconv.Atoi(group(p.count, m, "online")); err == nil && n >= 0 {
				p.counted, p.sure = n, true
				if n == 0 {
					p.online = p.online[:0]
				}
				return &playerEvent{}
			}
		}
	}
	if p.join == nil || p.leave == nil {
		return nil
	}
	if m := p.join.FindStringSubmatch(text); m != nil {
		ev := &playerEvent{name: group(p.join, m, "name"), id: group(p.join, m, "id"), joined: true}
		if ev.name != "" && !slices.Contains(p.online, ev.name) {
			p.online = append(p.online, ev.name)
		}
		if ev.id != "" {
			p.ids[ev.name] = ev.id
		}
		return ev
	}
	if m := p.leave.FindStringSubmatch(text); m != nil {
		ev := &playerEvent{name: group(p.leave, m, "name"), id: group(p.leave, m, "id")}
		p.online = slices.DeleteFunc(p.online, func(n string) bool { return n == ev.name })
		delete(p.ids, ev.name)
		return ev
	}
	return nil
}

func (p *playerLog) players() Players {
	online := len(p.online)
	if p.counted >= 0 && p.join == nil {
		online = p.counted
	}
	return Players{Online: online, Max: p.max, Names: slices.Clone(p.online), IDs: maps.Clone(p.ids), At: time.Now(), Sure: p.sure}
}

func (m *Manager) setPlayers(id string, p Players) {
	l := m.get(id)
	m.mu.Lock()
	l.players = &p
	m.mu.Unlock()
}

func (m *Manager) markReady(id string, startedAt int64) {
	l := m.get(id)
	m.mu.Lock()
	if !running(l.rt) || l.rt.GetStartedAtUnix() != startedAt || l.ready {
		m.mu.Unlock()
		return
	}
	l.ready = true
	l.progress = nil
	m.mu.Unlock()
	m.d.Log.Info("instance ready", "instance", id)
	go m.refreshPlayers(m.bg(), id)
	go m.applyWaitingRules(m.bg(), id)
	go m.handBack(m.bg(), id)
}

// autostart starts instances marked for it one after another, once the
// first sync is done. Instances that are already running are left alone.
func (m *Manager) autostart(ctx context.Context) {
	for range 30 {
		if m.sync(ctx) == nil {
			break
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
	all, err := m.d.Store.Instances(ctx)
	if err != nil {
		m.d.Log.Error("autostart", "err", err)
		return
	}
	for _, in := range all {
		if !in.Autostart || in.InstallState != store.InstallInstalled {
			continue
		}
		if in.Asleep {
			continue // players wake it up
		}
		if in.CrashLoopAt != nil {
			m.d.Log.Warn("not autostarting a crash-looping instance", "instance", in.ID)
			continue
		}
		l := m.get(in.ID)
		m.mu.Lock()
		r := running(l.rt)
		m.mu.Unlock()
		if r {
			continue
		}
		if err := m.Start(ctx, in.ID); err != nil {
			m.d.Log.Warn("autostart failed", "instance", in.ID, "err", err)
			m.panel(ctx, in.ID, "Not started together with the panel: "+err.Error())
			continue
		}
		m.d.Log.Info("autostarted instance", "instance", in.ID)
		// One at a time: wait for it to be ready (or give up waiting), so
		// servers do not all load their worlds at once.
		m.waitReady(ctx, in.ID, m.policy.AutostartGap)
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}

// ---- resource usage and metrics ----

type minuteBucket struct {
	minute     int64
	n          int
	cpuSum     float64
	cpuMax     float64
	memSum     float64
	memMax     uint64
	playersMax *int
}

func (b *minuteBucket) point() store.MetricPoint {
	p := store.MetricPoint{TS: b.minute * 60, CPUMax: b.cpuMax, MemMax: int64(b.memMax)} //nolint:gosec // memory fits int64
	if b.n > 0 {
		p.CPUAvg = b.cpuSum / float64(b.n)
		p.MemAvg = int64(b.memSum / float64(b.n))
	}
	if b.playersMax != nil {
		v := int64(*b.playersMax)
		p.PlayersMax = &v
	}
	return p
}

func (m *Manager) statsLoop(ctx context.Context) {
	t := time.NewTicker(statsInterval)
	defer t.Stop()
	for tick := 1; ; tick++ {
		select {
		case <-ctx.Done():
			m.storeAllMemory(context.WithoutCancel(ctx))
			return
		case <-t.C:
		}
		res, err := m.d.Agent.GetStats(ctx, connect.NewRequest(&agentv1.GetStatsRequest{}))
		if err != nil {
			continue
		}
		var flush []struct {
			id string
			p  store.MetricPoint
		}
		memory := map[string]*memBucket{}
		m.mu.Lock()
		for _, s := range res.Msg.GetStats() {
			l, ok := m.live[s.GetInstanceId()]
			if !ok || !running(l.rt) {
				continue
			}
			at := time.UnixMilli(s.GetTimeUnixMs())
			l.usage = &Usage{CPUPercent: s.GetCpuPercent(), MemoryBytes: s.GetMemoryBytes(), MemoryLimit: s.GetMemoryLimitBytes(), At: at}
			slot := m.memorySlot(at)
			if l.memory != nil && l.memory.u.TS != slot {
				memory[s.GetInstanceId()] = l.memory
				l.memory = nil
			}
			if l.memory == nil {
				l.memory = &memBucket{u: store.MemoryUse{TS: slot, Setup: l.setup}}
			}
			l.memory.java(s.GetJava())
			if tick%historyEvery != 0 {
				continue
			}
			pt := LivePoint{At: at, CPUPercent: s.GetCpuPercent(), MemoryBytes: s.GetMemoryBytes()}
			if l.players != nil && l.ready {
				n := l.players.Online
				pt.Players = &n
			}
			l.memory.add(s, l.ready, pt.Players)
			l.recent = append(l.recent, pt)
			if len(l.recent) > recentPoints {
				l.recent = l.recent[len(l.recent)-recentPoints:]
			}
			minute := at.Unix() / 60
			if l.bucket != nil && l.bucket.minute != minute {
				flush = append(flush, struct {
					id string
					p  store.MetricPoint
				}{s.GetInstanceId(), l.bucket.point()})
				l.bucket = nil
			}
			if l.bucket == nil {
				l.bucket = &minuteBucket{minute: minute}
			}
			b := l.bucket
			b.n++
			b.cpuSum += s.GetCpuPercent()
			b.cpuMax = max(b.cpuMax, s.GetCpuPercent())
			b.memSum += float64(s.GetMemoryBytes())
			b.memMax = max(b.memMax, s.GetMemoryBytes())
			if pt.Players != nil && (b.playersMax == nil || *pt.Players > *b.playersMax) {
				v := *pt.Players
				b.playersMax = &v
			}
		}
		m.mu.Unlock()
		for id, b := range memory {
			m.storeMemory(ctx, id, b, false)
		}
		for _, f := range flush {
			m.storePeak(ctx, f.id, uint64(f.p.MemMax), f.p.CPUMax) //nolint:gosec // was a uint64
			if err := m.d.Store.AddMinuteMetrics(ctx, f.id, []store.MetricPoint{f.p}); err != nil {
				m.d.Log.Warn("store metrics", "instance", f.id, "err", err)
			}
		}
	}
}

// storeAllMemory keeps what was measured so far when the panel stops.
func (m *Manager) storeAllMemory(ctx context.Context) {
	all := map[string]*memBucket{}
	m.mu.Lock()
	for id, l := range m.live {
		if l.memory != nil {
			all[id], l.memory = l.memory, nil
		}
	}
	m.mu.Unlock()
	for id, b := range all {
		m.storeMemory(ctx, id, b, false)
	}
}

func (m *Manager) rollupLoop(ctx context.Context) {
	t := time.NewTicker(rollupInterval)
	defer t.Stop()
	for {
		if err := m.d.Store.RollupMetrics(ctx, time.Now()); err != nil && ctx.Err() == nil {
			m.d.Log.Warn("metrics rollup", "err", err)
		}
		if err := m.d.Store.RollupMemoryUse(ctx, time.Now()); err != nil && ctx.Err() == nil {
			m.d.Log.Warn("memory rollup", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// LiveUsage returns what running servers use right now, by server ID. A server
// whose last reading is old is left out, so nothing old looks live.
func (m *Manager) LiveUsage() map[string]Usage {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string]Usage{}
	for id, l := range m.live {
		if l.usage != nil && running(l.rt) && time.Since(l.usage.At) < usageFresh {
			out[id] = *l.usage
		}
	}
	return out
}

// Recent returns the live samples of the last few minutes.
func (m *Manager) Recent(id string) []LivePoint {
	m.mu.Lock()
	defer m.mu.Unlock()
	l := m.live[id]
	if l == nil {
		return []LivePoint{}
	}
	out := make([]LivePoint, len(l.recent))
	copy(out, l.recent)
	return out
}

// Metrics returns stored samples between from and to.
func (m *Manager) Metrics(ctx context.Context, id string, from, to time.Time) ([]store.MetricPoint, error) {
	hourly := to.Sub(from) > 48*time.Hour
	return m.d.Store.Metrics(ctx, id, from.Unix(), to.Unix(), hourly)
}

// ---- players ----

func (m *Manager) playersLoop(ctx context.Context) {
	t := time.NewTicker(playersInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		m.mu.Lock()
		var ids []string
		for id, l := range m.live {
			if running(l.rt) && l.ready {
				ids = append(ids, id)
			}
		}
		m.mu.Unlock()
		for _, id := range ids {
			known := m.refreshPlayers(ctx, id)
			m.trackPlayers(ctx, id)
			m.checkEmpty(ctx, id, known, time.Now())
		}
	}
}

// refreshPlayers reads the player list over RCON or HTTP. Games that log
// joins and leaves are followed by monitor instead. It reports whether the
// panel knows for sure who is online now.
func (m *Manager) refreshPlayers(ctx context.Context, id string) bool {
	in, err := m.d.Store.Instance(ctx, id)
	if err != nil {
		return false
	}
	t, err := m.Template(in)
	if err != nil || t.Players == nil {
		return false
	}
	var p Players
	switch {
	case t.Players.HTTP != nil:
		p, err = m.httpPlayers(ctx, in, t.Players.HTTP)
		if err != nil {
			m.d.Log.Debug("player count", "instance", id, "err", err)
			return false
		}
	case t.Players.Command != "" && t.RCON != nil:
		out, err := m.rcon(ctx, in, t, t.Players.Command)
		if err != nil {
			m.d.Log.Debug("player list", "instance", id, "err", err)
			return false
		}
		if t.Players.Each != "" {
			p = eachPlayer(compiled(t.Players.Each), out)
			if k := t.Players.MaxSetting; k != "" {
				p.Max, _ = strconv.Atoi(templates.Format(t.WithDefaults(in.Settings)[k]))
			}
			break
		}
		var ok bool
		p, ok = parsePlayers(compiled(t.Players.Pattern), out)
		if !ok {
			m.d.Log.Debug("player list did not match the template pattern", "instance", id, "output", out)
			return false
		}
	default:
		cur := m.Players(id)
		return cur != nil && cur.Sure
	}
	p.At, p.Sure = time.Now(), true
	m.setPlayers(id, p)
	return true
}

// httpPlayers reads the player count from a JSON status page.
func (m *Manager) httpPlayers(ctx context.Context, in store.Instance, h *templates.PlayersHTTP) (Players, error) {
	var port int
	for _, p := range in.Ports {
		if p.Name == h.Port {
			port = p.Port
		}
	}
	if port == 0 {
		return Players{}, say.Errorf("the instance has no %q port", h.Port)
	}
	res, err := m.d.Agent.HTTPGet(ctx, connect.NewRequest(&agentv1.HTTPGetRequest{InstanceId: in.ID, Port: uint32(port), Path: h.Path})) //nolint:gosec // validated range
	if err != nil {
		return Players{}, err
	}
	if res.Msg.GetStatus() != 200 {
		return Players{}, fmt.Errorf("HTTP %d", res.Msg.GetStatus())
	}
	return parseHTTPPlayers(res.Msg.GetBody(), h.Online, h.Max)
}

// parseHTTPPlayers reads two number fields of a JSON object.
func parseHTTPPlayers(body []byte, online, maxField string) (Players, error) {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(body, &obj); err != nil {
		return Players{}, err
	}
	num := func(k string) (int, bool) {
		var n float64
		if raw, ok := obj[k]; ok && json.Unmarshal(raw, &n) == nil {
			return int(n), true
		}
		return 0, false
	}
	p := Players{Names: []string{}}
	var ok bool
	if p.Online, ok = num(online); !ok {
		return Players{}, say.Errorf("no number field %q", online)
	}
	if maxField != "" {
		p.Max, _ = num(maxField)
	}
	return p, nil
}

// parsePlayers reads a player list with the template's pattern, whose
// named groups are "online", "max" and "names" (comma separated).
func parsePlayers(re interface {
	FindStringSubmatch(string) []string
	SubexpIndex(string) int
}, out string) (Players, bool) {
	match := re.FindStringSubmatch(strings.TrimSpace(out))
	if match == nil {
		return Players{}, false
	}
	group := func(name string) string {
		if i := re.SubexpIndex(name); i >= 0 && i < len(match) {
			return strings.TrimSpace(match[i])
		}
		return ""
	}
	p := Players{Names: []string{}}
	p.Online, _ = strconv.Atoi(group("online"))
	p.Max, _ = strconv.Atoi(group("max"))
	for _, n := range strings.Split(group("names"), ",") {
		if n = strings.TrimSpace(n); n != "" {
			p.Names = append(p.Names, n)
		}
	}
	return p, true
}

// rcon runs a command over the instance's RCON connection.
func (m *Manager) rcon(ctx context.Context, in store.Instance, t *templates.Template, cmd string) (string, error) {
	return m.rconTimeout(ctx, in, t, cmd, 10*time.Second)
}

// rconTimeout sends an RCON command and waits up to timeout for the reply.
func (m *Manager) rconTimeout(ctx context.Context, in store.Instance, t *templates.Template, cmd string, timeout time.Duration) (string, error) {
	if t.RCON == nil {
		return "", say.New("this game has no RCON")
	}
	var port int
	for _, p := range in.Ports {
		if p.Name == t.RCON.Port {
			port = p.Port
		}
	}
	if port == 0 {
		return "", say.Errorf("the instance has no %q port", t.RCON.Port)
	}
	sec, err := m.openSecrets(in)
	if err != nil {
		return "", err
	}
	res, err := m.d.Agent.RconCommand(ctx, connect.NewRequest(&agentv1.RconCommandRequest{
		InstanceId: in.ID, Port: uint32(port), Password: sec[t.RCON.Secret], Command: cmd, TimeoutSeconds: uint32(timeout / time.Second), //nolint:gosec // small
	}))
	if err != nil {
		return "", err
	}
	return res.Msg.GetOutput(), nil
}

// eachPlayer counts the reply's lines that match re, one per player.
func eachPlayer(re *regexp.Regexp, out string) Players {
	p := Players{Names: []string{}, IDs: map[string]string{}}
	for _, l := range strings.Split(out, "\n") {
		if m := re.FindStringSubmatch(strings.TrimSpace(l)); m != nil {
			p.Online++
			if n := group(re, m, "name"); n != "" {
				p.Names = append(p.Names, n)
				if id := group(re, m, "id"); id != "" {
					p.IDs[n] = id
				}
			}
		}
	}
	return p
}
