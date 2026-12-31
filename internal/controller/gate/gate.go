// SPDX-License-Identifier: AGPL-3.0-or-later

// Package gate decides who may reach what: it keeps strangers away from the
// panel and game servers away from the home. The rules themselves live in
// the machine's firewall, which the root helper writes. The panel's own
// door is watched twice: by the firewall and by the panel.
package gate

import (
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/helper"
	"github.com/azzzooiho/hearthkeep/internal/netinfo"
	"github.com/azzzooiho/hearthkeep/internal/say"
)

// Settings.
const (
	fenceSetting = "gate.fence"
	// PanelSetting is "1" when only the home and Tailscale reach the panel.
	PanelSetting = "gate.panel_local"
)

// Problems the owner can do something about.
var (
	ErrFromOutside = say.New("you are connected from the internet right now, so this would lock you out. Do it at home or over Tailscale")
	ErrNeedsOpen   = say.New("the panel's certificate from Let's Encrypt can only be renewed while the internet reaches the panel")
	ErrNoTrial     = say.New("the minute is over, so the panel answers everyone again. Try once more")
)

// Helper is the root helper's part.
type Helper interface {
	Gate(ctx context.Context, r helper.GateRequest) (helper.GateState, error)
}

// Network is one game server's network interface.
type Network struct{ Instance, Interface string }

// Deps are the gate's dependencies.
type Deps struct {
	Store    *store.Store
	Helper   Helper
	Networks func(ctx context.Context) ([]Network, error)
	// Tunnel lists the game ports a tunnel's program may reach; nil is none.
	Tunnel func(ctx context.Context) ([]helper.GatePort, error)
	// Closed reports whether the gates are closed, and whether the panel is
	// closed to strangers with them.
	Closed func() (gates, panel bool)
	// Read reads the machine's networks; tests replace it.
	Read func() netinfo.Neighbourhood
	// NeedsOpen is set when the panel gets its certificate over the internet.
	NeedsOpen bool
	Log       *slog.Logger
	Now       func() time.Time
}

// Service is the gate.
type Service struct {
	d    Deps
	poke chan struct{}
	// settled is closed once the firewall was asked for the first time.
	settled chan struct{}

	syncMu sync.Mutex // one change at a time

	mu     sync.RWMutex
	home   netinfo.Neighbourhood
	closed bool
	trial  time.Time // until when, or zero
	sent   *helper.GateRules
	looked time.Time // when the firewall last answered
	err    error     // why the firewall does not do it
}

// State is what the gate does now.
type State struct {
	Fence bool
	// PanelLocal is true once closing the panel is confirmed.
	PanelLocal bool
	// TrialUntil is when a closing that is not confirmed ends.
	TrialUntil *time.Time
	// Err says why the firewall does not follow, or is nil.
	Err error
}

// New makes the gate and reads its settings. An installation without the
// setting stays open: one from before 3.0 until its owner decides, a new one
// until FirstOwner.
func New(ctx context.Context, d Deps) (*Service, error) {
	if d.Read == nil {
		d.Read = netinfo.ReadNeighbourhood
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.Closed == nil {
		d.Closed = func() (bool, bool) { return false, false }
	}
	s := &Service{d: d, poke: make(chan struct{}, 1), settled: make(chan struct{}), home: d.Read()}
	v, err := d.Store.GetSetting(ctx, PanelSetting)
	if errors.Is(err, store.ErrNotFound) {
		v, err = "0", nil
	}
	if err != nil {
		return nil, err
	}
	s.closed = v == "1"
	return s, nil
}

// FirstOwner decides how a new installation goes on once it has an owner,
// who connects from this address: closed to strangers, unless that would
// close it to the owner as well. Before that moment nobody knows where the
// owner sits, and the setup token guards the panel.
func (s *Service) FirstOwner(ctx context.Context, from netip.Addr) error {
	s.mu.RLock()
	closed := !s.d.NeedsOpen && atHome(s.home) && !s.home.Stranger(from)
	s.mu.RUnlock()
	v := "0"
	if closed {
		v = "1"
	}
	if err := s.d.Store.SetSetting(ctx, PanelSetting, v); err != nil {
		return err
	}
	s.mu.Lock()
	s.closed = closed
	s.mu.Unlock()
	s.Changed()
	return nil
}

// atHome reports whether the machine is only part of private networks. A
// rented server is on the internet itself: there, everyone is a stranger,
// also the owner.
func atHome(n netinfo.Neighbourhood) bool {
	private := false
	for _, p := range n.Prefixes {
		switch a := p.Addr(); {
		case !a.Is4():
		case a.IsPrivate():
			private = true
		case !slices.ContainsFunc(netinfo.Home, func(h netip.Prefix) bool { return h.Contains(a) }):
			return false
		}
	}
	return private
}

// PanelClosed reports whether the panel is closed to strangers for good.
func (s *Service) PanelClosed() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.closed
}

// Refuses reports whether the panel must not answer this visitor.
func (s *Service) Refuses(a netip.Addr) bool {
	_, panel := s.d.Closed()
	s.mu.RLock()
	defer s.mu.RUnlock()
	return (s.closed || panel || s.d.Now().Before(s.trial)) && s.home.Stranger(a)
}

// Stranger reports whether an address belongs to someone on the internet.
func (s *Service) Stranger(a netip.Addr) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.home.Stranger(a)
}

// State returns what the gate does now.
func (s *Service) State(ctx context.Context) (State, error) {
	fence, err := s.fence(ctx)
	if err != nil {
		return State{}, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := State{Fence: fence, PanelLocal: s.closed, Err: s.err}
	if s.d.Now().Before(s.trial) {
		t := s.trial
		st.TrialUntil = &t
	}
	return st, nil
}

func (s *Service) fence(ctx context.Context) (bool, error) {
	v, err := s.d.Store.GetSetting(ctx, fenceSetting)
	if errors.Is(err, store.ErrNotFound) {
		return true, nil
	}
	return v != "0", err
}

// SetFence turns the fence around all game servers on or off.
func (s *Service) SetFence(ctx context.Context, on bool) error {
	v := "0"
	if on {
		v = "1"
	}
	if err := s.d.Store.SetSetting(ctx, fenceSetting, v); err != nil {
		return err
	}
	return s.sync(ctx, true)
}

// TryClose closes the panel to strangers for one minute. from is who asks.
func (s *Service) TryClose(ctx context.Context, from netip.Addr) error {
	switch {
	case s.d.NeedsOpen:
		return ErrNeedsOpen
	case s.Stranger(from):
		return ErrFromOutside
	}
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.trial = s.d.Now().Add(helper.TrialSeconds * time.Second)
	s.mu.Unlock()
	r, err := s.rules(ctx)
	if err != nil {
		return err
	}
	r.PanelLocal = true
	_, err = s.d.Helper.Gate(ctx, helper.GateRequest{Action: helper.GateSet, GateRules: r, Trial: true})
	s.result(nil, err)
	return nil // without the firewall, the panel still does its own part
}

// Confirm keeps the panel closed to strangers. That the question arrives
// here is the proof that whoever asks can still reach the panel.
func (s *Service) Confirm(ctx context.Context, from netip.Addr) error {
	if s.Stranger(from) {
		return ErrFromOutside
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	if !s.d.Now().Before(s.trial) {
		s.mu.Unlock()
		return ErrNoTrial
	}
	s.mu.Unlock()
	if err := s.d.Store.SetSetting(ctx, PanelSetting, "1"); err != nil {
		return err
	}
	s.mu.Lock()
	s.closed, s.trial = true, time.Time{}
	s.mu.Unlock()
	return s.sync(ctx, true)
}

// Open lets everyone who can reach the machine reach the panel's sign-in.
func (s *Service) Open(ctx context.Context) error {
	if err := s.d.Store.SetSetting(ctx, PanelSetting, "0"); err != nil {
		return err
	}
	s.mu.Lock()
	s.closed, s.trial = false, time.Time{}
	s.mu.Unlock()
	return s.sync(ctx, true)
}

// Changed says that a server's network or its permission changed.
func (s *Service) Changed() {
	select {
	case s.poke <- struct{}{}:
	default:
	}
}

// Settled is closed once the rules were sent to the firewall after a start,
// whether it took them or not.
func (s *Service) Settled() <-chan struct{} { return s.settled }

// How often the network is looked at, which costs nothing, and how often the
// firewall, which starts a program.
const (
	networkEvery = 5 * time.Second
	lookEvery    = 5 * time.Minute
)

// Run keeps the firewall as it should be: after a start, when the network
// changes, and when another program removed the rules.
func (s *Service) Run(ctx context.Context) {
	t := time.NewTicker(networkEvery)
	defer t.Stop()
	for first := true; ; first = false {
		if err := s.sync(ctx, false); err != nil && ctx.Err() == nil {
			s.d.Log.Error("update the firewall", "err", err)
		}
		if first {
			close(s.settled)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-s.poke:
		}
	}
}

func (s *Service) rules(ctx context.Context) (helper.GateRules, error) {
	var r helper.GateRules
	var err error
	if r.Fence, err = s.fence(ctx); err != nil {
		return r, err
	}
	s.mu.RLock()
	r.PanelLocal = s.closed
	s.mu.RUnlock()
	gates, panel := s.d.Closed()
	r.PanelLocal = r.PanelLocal || panel
	if r.Closed = gates; gates {
		if r.Games, err = s.games(ctx); err != nil {
			return r, err
		}
	}
	home, err := s.d.Store.HomeAccess(ctx)
	if err != nil {
		return r, err
	}
	nets, err := s.d.Networks(ctx)
	if err != nil {
		// Docker is away. New networks are covered by their name.
		s.d.Log.Debug("list game networks", "err", err)
	}
	for _, n := range nets {
		if !strings.HasPrefix(n.Interface, helper.GameBridge) {
			r.Bridges = append(r.Bridges, n.Interface)
		}
		if home[n.Instance] {
			r.Exempt = append(r.Exempt, n.Interface)
			delete(home, n.Instance)
		}
	}
	for id := range home { // no network yet
		r.Exempt = append(r.Exempt, helper.GameBridge+id)
	}
	if s.d.Tunnel != nil {
		if r.Tunnel, err = s.d.Tunnel(ctx); err != nil {
			return r, err
		}
		slices.SortFunc(r.Tunnel, helper.GatePort.Compare)
		r.Tunnel = slices.Compact(r.Tunnel)
	}
	slices.Sort(r.Bridges)
	slices.Sort(r.Exempt)
	return r, nil
}

// games lists the players' ports of all servers. Most are answered in a
// container, which the firewall knows by its network; the others by a game on
// the machine's own network, or by the panel while a server sleeps.
func (s *Service) games(ctx context.Context) ([]helper.GatePort, error) {
	taken, err := s.d.Store.PublicPorts(ctx)
	if err != nil {
		return nil, err
	}
	var out []helper.GatePort
	for k := range taken {
		port, proto, ok := strings.Cut(k, "/")
		n, err := strconv.Atoi(port)
		if ok && err == nil {
			out = append(out, helper.GatePort{Protocol: proto, Port: n})
		}
	}
	slices.SortFunc(out, helper.GatePort.Compare)
	return out, nil
}

func (s *Service) sync(ctx context.Context, force bool) error {
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	s.mu.Lock()
	home := s.d.Read().Or(s.home)
	moved := !home.Equal(s.home)
	s.home = home
	now := s.d.Now()
	trying := now.Before(s.trial)
	sent := s.sent
	failed := s.err != nil
	look := now.Sub(s.looked) >= lookEvery || failed && now.Sub(s.looked) >= time.Minute
	s.mu.Unlock()
	if trying && !force {
		return nil // loading anything now would end the minute early
	}
	r, err := s.rules(ctx)
	if err != nil {
		return err
	}
	if !force && !moved && sent != nil && sent.Equal(r) {
		if !look {
			return nil
		}
		if !failed {
			st, err := s.d.Helper.Gate(ctx, helper.GateRequest{Action: helper.GateRead})
			if err != nil || st.Active {
				s.result(sent, err)
				return nil
			}
			s.d.Log.Warn("another program removed the panel's firewall rules; putting them back")
		}
	}
	_, err = s.d.Helper.Gate(ctx, helper.GateRequest{Action: helper.GateSet, GateRules: r})
	s.result(&r, err)
	return nil
}

// errTrying means a change has to wait for the end of the minute in which the
// owner tries a closed panel.
var errTrying = say.New("the firewall is busy with the 60-second test; this goes on right after it")

// Apply brings the firewall up to date and reports whether it follows.
func (s *Service) Apply(ctx context.Context) error {
	if err := s.sync(ctx, false); err != nil {
		return err
	}
	want, err := s.rules(ctx)
	if err != nil {
		return err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	switch {
	case s.err != nil:
		return s.err
	case s.sent == nil || !s.sent.Equal(want):
		return errTrying
	}
	return nil
}

// result remembers what the firewall has now and what went wrong.
func (s *Service) result(sent *helper.GateRules, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil && (s.err == nil || s.err.Error() != err.Error()) {
		s.d.Log.Warn("the firewall does not follow", "err", err)
	}
	s.sent, s.err, s.looked = sent, err, s.d.Now()
}

// Neighbourhood returns the machine's networks as they are now.
func (s *Service) Neighbourhood() netinfo.Neighbourhood {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.home
}
