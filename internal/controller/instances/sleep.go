// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/say"

	"connectrpc.com/connect"

	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
)

// Stopping a server when nobody plays, and starting it again when someone
// joins. While a server sleeps the panel answers on its port (a "door",
// held by the agent). The port is given back just before the game starts,
// so nothing stands between players and the running game.

// MaxEmptyMinutes is the longest a server may be told to wait for players.
const MaxEmptyMinutes = 24 * 60

const (
	doorInterval = 15 * time.Second
	// maxWakes in wakeWindow bounds how often joining players start a
	// server: while it sleeps, nothing proves who they are.
	maxWakes   = 6
	wakeWindow = time.Hour
	// doorCloseWait bounds how long giving up the port may take.
	doorCloseWait = 5 * time.Second
)

// What players see.
const (
	motdAsleep = "Asleep. Join to start the server."
	motdWaking = "Starting up, join again in a moment"

	sayWaking   = "Starting up, join again in a moment."
	sayStranger = "This server is asleep, and it only starts for players it knows. Ask the owner to start it or to add you."
	sayClosed   = "This server is closed for maintenance. Try again later."
	sayBusy     = "The server is busy right now. Try again in a few minutes."
	sayMemory   = "The server cannot start: other servers use the memory it needs. Ask the owner."
	sayTooOften = "This server was started too often in the last hour. Ask the owner to start it."
	sayFailed   = "The server could not be started. Ask the owner to look at it."
)

// SetSleep changes after how many empty minutes a server stops (0 for
// never) and whether players who join start it again.
func (m *Manager) SetSleep(ctx context.Context, id string, minutes int, wake bool) error {
	in, t, err := m.getWithTemplate(ctx, id)
	if err != nil {
		return err
	}
	switch {
	case minutes < 0 || minutes > MaxEmptyMinutes:
		return say.Errorf("%w: the wait must be between 0 and %d minutes", ErrInvalid, MaxEmptyMinutes)
	case minutes > 0 && t.Players == nil:
		return say.Errorf("%w: the panel cannot tell whether anyone plays this game, so it cannot stop it when it is empty", ErrInvalid)
	case wake && t.Lifecycle.Sleep == nil:
		return say.Errorf("%w: this game cannot be started by joining", ErrInvalid)
	case wake && minutes == 0:
		return say.Errorf("%w: choose after how many minutes the server goes to sleep", ErrInvalid)
	}
	if err := m.d.Store.SetSleep(ctx, id, minutes, wake); err != nil {
		return err
	}
	l := m.get(id)
	m.mu.Lock()
	if minutes == 0 {
		l.emptySince = time.Time{}
	}
	m.mu.Unlock()
	if !wake {
		return m.endSleep(ctx, in)
	}
	return nil
}

// checkEmpty stops a running server once it was empty for long enough.
// known says that the panel is sure who is online; a server is never
// stopped on a guess.
func (m *Manager) checkEmpty(ctx context.Context, id string, known bool, now time.Time) {
	in, t, err := m.getWithTemplate(ctx, id)
	if err != nil {
		return
	}
	l := m.get(id)
	m.mu.Lock()
	empty := in.StopWhenEmpty > 0 && known && l.ready && l.players != nil && l.players.Online == 0 && !m.pregenOnLocked(id)
	switch {
	case !empty:
		l.emptySince = time.Time{}
	case l.emptySince.IsZero():
		l.emptySince = now
	}
	due := empty && l.busy == "" && now.Sub(l.emptySince) >= time.Duration(in.StopWhenEmpty)*time.Minute
	m.mu.Unlock()
	if !due {
		return
	}
	sleep := in.WakeOnJoin && t.Lifecycle.Sleep != nil
	msg := fmt.Sprintf("Nobody played for %s, so the server stops.", humanDuration(time.Duration(in.StopWhenEmpty)*time.Minute))
	if sleep {
		msg += " It starts again when a player it knows joins."
	}
	m.panel(ctx, id, msg)
	if err := m.stop(ctx, id, sleep); err != nil {
		m.d.Log.Warn("stop empty server", "instance", id, "err", err)
		return
	}
	m.auditSystem(ctx, "instance.empty_stop", id, map[string]any{"minutes": in.StopWhenEmpty, "sleep": sleep})
}

// endSleep stops waiting for players.
func (m *Manager) endSleep(ctx context.Context, in store.Instance) error {
	if !in.Asleep {
		return nil
	}
	if err := m.d.Store.SetAsleep(ctx, in.ID, false); err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	m.closeDoor(in.ID)
	return nil
}

// ---- doors ----

// door is a sleeping server's port, held by the agent.
type door struct {
	port   int
	real   bool // connections start with the player's address
	shared bool // many players come from one address
	stream *connect.BidiStreamForClient[agentv1.HoldPortRequest, agentv1.HoldPortResponse]
	cancel context.CancelFunc
	done   chan struct{}
	sendMu sync.Mutex
	// answers counts players waiting for a message.
	answers sync.WaitGroup
}

func (d *door) send(r *agentv1.HoldPortRequest) {
	d.sendMu.Lock()
	defer d.sendMu.Unlock()
	_ = d.stream.Send(r) // a broken stream ends the receive loop
}

func (d *door) config(t *templates.Template, in store.Instance, motd string) {
	n, _ := t.WithDefaults(in.Settings)[t.Lifecycle.Sleep.MaxPlayersSetting].(int64)
	d.send(&agentv1.HoldPortRequest{Request: &agentv1.HoldPortRequest_Config{Config: &agentv1.HoldPortConfig{
		Port: uint32(d.port), Motd: motd, MaxPlayers: uint32(min(max(n, 0), 1<<20)), //nolint:gosec // bounded
		ProxyProtocol: d.real, SharedAddress: d.shared,
	}}})
}

// close gives the port back and waits until it is free.
func (d *door) close() {
	waited := make(chan struct{})
	go func() {
		d.answers.Wait()
		close(waited)
	}()
	deadline := time.After(doorCloseWait)
	select {
	case <-waited:
	case <-deadline:
	}
	d.sendMu.Lock()
	_ = d.stream.CloseRequest()
	d.sendMu.Unlock()
	select {
	case <-d.done:
	case <-deadline:
	}
	d.cancel()
}

func (m *Manager) kickDoors() {
	select {
	case m.doorKick <- struct{}{}:
	default:
	}
}

// doorLoop keeps the port of every sleeping server open, and no others.
func (m *Manager) doorLoop(ctx context.Context) {
	t := time.NewTicker(doorInterval)
	defer t.Stop()
	for {
		m.syncDoors(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-m.doorKick:
		}
	}
}

func (m *Manager) syncDoors(ctx context.Context) {
	all, err := m.d.Store.Instances(ctx)
	if err != nil {
		if ctx.Err() == nil {
			m.d.Log.Error("sleeping servers", "err", err)
		}
		return
	}
	known := map[string]bool{}
	for _, in := range all {
		known[in.ID] = true
		if in.Asleep {
			m.openDoor(ctx, in.ID)
		}
	}
	m.doorMu.Lock()
	var stale []*door
	for id, d := range m.doors {
		if !known[id] {
			delete(m.doors, id)
			stale = append(stale, d)
		}
	}
	m.doorMu.Unlock()
	for _, d := range stale {
		d.close()
	}
}

// openDoor waits for players on a sleeping server's port, if it does not
// already.
func (m *Manager) openDoor(ctx context.Context, id string) {
	m.doorMu.Lock()
	defer m.doorMu.Unlock()
	// Read again under the lock: a start clears asleep before it closes
	// the door.
	in, t, err := m.getWithTemplate(ctx, id)
	if err != nil || !in.Asleep || t.Lifecycle.Sleep == nil || in.InstallState != store.InstallInstalled || m.isRunning(id) {
		return
	}
	port := 0
	for _, p := range in.Ports {
		if p.Name == t.Lifecycle.Sleep.Port {
			port = p.Port
		}
	}
	if d := m.doors[id]; d != nil {
		if d.port == port && d.real == in.TunnelReal && d.shared == in.Tunnel {
			return
		}
		delete(m.doors, id)
		d.close()
	}
	dctx, cancel := context.WithCancel(ctx)
	d := &door{port: port, real: in.TunnelReal, shared: in.Tunnel, stream: m.d.Agent.HoldPort(dctx), cancel: cancel, done: make(chan struct{})}
	d.config(t, in, motdAsleep)
	first, err := d.stream.Receive()
	l := m.get(id)
	if err != nil || !first.GetListening() {
		cancel()
		m.d.Log.Warn("cannot wait for players", "instance", id, "port", port, "err", err)
		m.mu.Lock()
		l.sleepErr = fmt.Sprintf("Players cannot start the server by joining: port %d cannot be opened. Another program may use it.", port)
		m.mu.Unlock()
		return
	}
	m.mu.Lock()
	l.sleepErr = ""
	m.mu.Unlock()
	m.doors[id] = d
	go m.watchDoor(dctx, id, d)
}

func (m *Manager) watchDoor(ctx context.Context, id string, d *door) {
	defer func() {
		_ = d.stream.CloseResponse()
		close(d.done)
		m.doorMu.Lock()
		if m.doors[id] == d {
			delete(m.doors, id)
		}
		m.doorMu.Unlock()
		d.cancel()
	}()
	for {
		ev, err := d.stream.Receive()
		if err != nil {
			return
		}
		j := ev.GetJoin()
		if j == nil {
			continue
		}
		d.answers.Add(1)
		go func() {
			defer d.answers.Done()
			msg := m.wake(ctx, id, j.GetName(), j.GetAddress(), d)
			d.send(&agentv1.HoldPortRequest{Request: &agentv1.HoldPortRequest_Answer{Answer: &agentv1.JoinAnswer{Id: j.GetId(), Message: msg}}})
		}()
	}
}

// closeDoor gives a server's port back, if the panel holds it.
func (m *Manager) closeDoor(id string) {
	m.doorMu.Lock()
	d := m.doors[id]
	delete(m.doors, id)
	m.doorMu.Unlock()
	if d != nil {
		d.close()
	}
}

// holdsPort says whether the panel itself uses a server's port.
func (m *Manager) holdsPort(id string, port int) bool {
	m.doorMu.Lock()
	defer m.doorMu.Unlock()
	d := m.doors[id]
	return d != nil && d.port == port
}

// wake decides about a player who joins a sleeping server and returns what
// to tell them. The name is not proven: whoever uses a known player's name
// can start the server, but the game itself still checks who gets in.
func (m *Manager) wake(ctx context.Context, id, name, addr string, d *door) string {
	in, t, err := m.getWithTemplate(ctx, id)
	if err != nil {
		return sayFailed
	}
	l := m.get(id)
	m.mu.Lock()
	busy := l.busy
	m.mu.Unlock()
	ok, err := m.mayWake(ctx, id, name)
	switch {
	case err != nil:
		m.d.Log.Warn("look up joining player", "instance", id, "err", err)
		return sayFailed
	case !ok:
		m.d.Log.Info("unknown player at a sleeping server", "instance", id, "player", name, "addr", addr)
		return sayStranger
	case busy == opStarting:
		return sayWaking
	case m.checkMaintenance(ctx, in) != nil:
		return sayClosed
	case busy != "":
		return sayBusy
	}
	now := time.Now()
	m.mu.Lock()
	kept := l.wakes[:0]
	for _, w := range l.wakes {
		if now.Sub(w) < wakeWindow {
			kept = append(kept, w)
		}
	}
	l.wakes = kept
	tooOften := len(kept) >= maxWakes
	if !tooOften {
		l.wakes = append(l.wakes, now)
	}
	m.mu.Unlock()
	if tooOften {
		return sayTooOften
	}
	m.panel(ctx, id, name+" joins: waking the server up.")
	if err := m.startOp(ctx, id, false); err != nil {
		var me *MemoryError
		switch {
		case errors.As(err, &me):
			m.panel(ctx, id, err.Error())
			return sayMemory
		case errors.Is(err, ErrBusy):
			return sayWaking // someone else was faster
		}
		m.panel(ctx, id, "Could not start the server: "+err.Error())
		m.d.Log.Warn("wake failed", "instance", id, "err", err)
		return sayFailed
	}
	d.config(t, in, motdWaking)
	m.auditSystem(ctx, "instance.wake", id, map[string]any{"player": name, "address": addr})
	return sayWaking
}

// mayWake says whether a player may start the server: with the allow list
// on, those on it and operators; otherwise also everyone who has played
// here before. Banned players never do.
func (m *Manager) mayWake(ctx context.Context, id, name string) (bool, error) {
	pe, err := m.People(ctx, id)
	if err != nil {
		return false, err
	}
	for _, p := range pe.Players {
		if strings.EqualFold(p.Name, name) {
			return !p.IsBanned && (p.Allowed || p.Operator || (!pe.AllowlistOn && !p.LastSeen.IsZero())), nil
		}
	}
	return false, nil
}
