// SPDX-License-Identifier: AGPL-3.0-or-later

// Package gates is the emergency button: it shuts off everything public at
// once and opens it again later.
//
// Closing changes no setting. It is one mark that every way in looks at:
// the tunnels, the router's rules, the public join page and the firewall.
// Taking the mark away therefore brings back exactly what was on, and a
// machine that restarts comes back closed.
package gates

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/netip"
	"sync"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/helper"
	"github.com/azzzooiho/hearthkeep/internal/say"
)

const setting = "gates.closed"

// stepTime bounds each step: a router that does not answer must not hold up
// the others.
const stepTime = 25 * time.Second

// Deps are the ways in.
type Deps struct {
	Store *store.Store
	// Stranger reports whether an address is on the internet.
	Stranger func(netip.Addr) bool
	// NeedsOpen is set when the panel gets its certificate over the internet.
	NeedsOpen bool
	// PanelClosed reports whether the panel answers only at home anyway.
	PanelClosed func() bool

	// Firewall brings the machine's firewall up to date with the mark.
	Firewall func(ctx context.Context) error
	// Tunnels stops the tunnel's program. active is false when there is none.
	Tunnels func(ctx context.Context) (active bool, err error)
	// Router takes the panel's rules off the router. left is how many the
	// router kept.
	Router func(ctx context.Context) (removed, left int, err error)
	// JoinSite closes the public join page. active is false when it is off.
	JoinSite func(ctx context.Context) (active bool, err error)
	// Opened tells every part that the mark is gone.
	Opened func()

	Log *slog.Logger
	Now func() time.Time
}

// Step IDs.
const (
	StepFirewall = "firewall"
	StepTunnels  = "tunnels"
	StepRouter   = "router"
	StepJoinSite = "join_site"
	StepPanel    = "panel"
)

// Step results.
const (
	Done    = "done"
	Nothing = "nothing" // there was nothing to close
	Failed  = "failed"
	Skipped = "skipped" // left open on purpose
)

// Step is what became of one way in.
type Step struct {
	ID     string `json:"id"`
	Result string `json:"result"`
	// Detail is a reason in plain words, for failed steps.
	Detail string `json:"detail,omitempty"`
	Count  int    `json:"count,omitempty"`
}

type saved struct {
	At time.Time `json:"at"`
	By string    `json:"by"`
	// Panel closes the panel to strangers as well.
	Panel bool   `json:"panel"`
	Steps []Step `json:"steps"`
}

// State is what the panel shows.
type State struct {
	Closed bool
	At     time.Time
	By     string
	Steps  []Step
}

// Service is the button.
type Service struct {
	d    Deps
	work sync.Mutex

	mu  sync.RWMutex
	now *saved // nil while open
}

// Problems the owner can do something about.
var (
	ErrClosed = say.New("the gates are closed already")
	ErrOpen   = say.New("the gates are open already")
)

// New reads whether the gates are closed.
func New(ctx context.Context, d Deps) (*Service, error) {
	if d.Now == nil {
		d.Now = time.Now
	}
	s := &Service{d: d}
	v, err := d.Store.GetSetting(ctx, setting)
	if errors.Is(err, store.ErrNotFound) || err == nil && v == "" {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	var c saved
	if err := json.Unmarshal([]byte(v), &c); err != nil {
		// Something is written there, so closed is the safe answer.
		d.Log.Error("read whether the gates are closed", "err", err)
	}
	s.now = &c
	return s, nil
}

// Closed reports whether the gates are closed.
func (s *Service) Closed() bool {
	if s == nil {
		return false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.now != nil
}

// PanelToo reports whether the panel is closed to strangers with them.
func (s *Service) PanelToo() bool {
	if s == nil {
		return false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.now != nil && s.now.Panel
}

// State returns what the panel shows.
func (s *Service) State() State {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.now == nil {
		return State{Steps: []Step{}}
	}
	return State{Closed: true, At: s.now.At, By: s.now.By, Steps: append([]Step{}, s.now.Steps...)}
}

func (s *Service) save(ctx context.Context, c *saved) error {
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	if err := s.d.Store.SetSetting(ctx, setting, string(b)); err != nil {
		return err
	}
	s.mu.Lock()
	s.now = c
	s.mu.Unlock()
	return nil
}

// Close shuts every way in. from is where whoever asks is connected from:
// the panel is closed too, unless that would shut them out.
func (s *Service) Close(ctx context.Context, by string, from netip.Addr) (State, error) {
	s.work.Lock()
	defer s.work.Unlock()
	if s.Closed() {
		return State{}, ErrClosed
	}
	c := &saved{At: s.d.Now(), By: by, Steps: []Step{}}
	panel := Step{ID: StepPanel, Result: Done}
	switch {
	case s.d.PanelClosed():
		panel.Result = Nothing
	case s.d.NeedsOpen:
		panel.Result = Skipped
	case s.d.Stranger(from):
		panel.Result = Skipped
	default:
		c.Panel = true
	}
	// Written down first: from here on nothing opens any more, whatever
	// happens to the steps.
	if err := s.save(ctx, c); err != nil {
		return State{}, err
	}
	steps := s.shut(ctx)
	if c.Panel && steps[0].Result == Failed {
		panel.Result = Done // the panel itself refuses strangers as well
	}
	next := *c
	next.Steps = append(steps, panel)
	if err := s.save(ctx, &next); err != nil {
		s.d.Log.Error("write down how closing went", "err", err)
	}
	s.d.Log.Warn("the gates were closed", "by", by)
	return s.State(), nil
}

// Again tries the steps once more, after one failed.
func (s *Service) Again(ctx context.Context) (State, error) {
	s.work.Lock()
	defer s.work.Unlock()
	s.mu.RLock()
	c := s.now
	s.mu.RUnlock()
	if c == nil {
		return State{}, ErrOpen
	}
	old := map[string]Step{}
	next := *c
	next.Steps = s.shut(ctx)
	for _, st := range c.Steps {
		old[st.ID] = st
		if st.ID == StepPanel {
			next.Steps = append(next.Steps, st)
		}
	}
	for i, st := range next.Steps {
		// Nothing is left to do, because it was done before.
		if o := old[st.ID]; st.Result == Nothing && (o.Result == Failed || o.Result == Done) {
			next.Steps[i].Result, next.Steps[i].Count = Done, o.Count
		}
	}
	if err := s.save(ctx, &next); err != nil {
		return State{}, err
	}
	return s.State(), nil
}

// shut runs all steps at once. The firewall's is first in the answer.
func (s *Service) shut(ctx context.Context) []Step {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), stepTime)
	defer cancel()
	activity := func(id string, f func(context.Context) (bool, error)) Step {
		switch active, err := f(ctx); {
		case err != nil:
			return Step{ID: id, Result: Failed, Detail: reason(err)}
		case !active:
			return Step{ID: id, Result: Nothing}
		}
		return Step{ID: id, Result: Done}
	}
	work := []func() Step{
		func() Step {
			return activity(StepFirewall, func(ctx context.Context) (bool, error) { return true, s.d.Firewall(ctx) })
		},
		func() Step { return activity(StepTunnels, s.d.Tunnels) },
		func() Step {
			switch removed, left, err := s.d.Router(ctx); {
			case err != nil:
				return Step{ID: StepRouter, Result: Failed, Detail: reason(err)}
			case left > 0:
				return Step{ID: StepRouter, Result: Failed, Count: left}
			case removed == 0:
				return Step{ID: StepRouter, Result: Nothing}
			default:
				return Step{ID: StepRouter, Result: Done, Count: removed}
			}
		},
		func() Step { return activity(StepJoinSite, s.d.JoinSite) },
	}
	out := make([]Step, len(work))
	var wg sync.WaitGroup
	for i, f := range work {
		wg.Go(func() { out[i] = f() })
	}
	wg.Wait()
	for _, st := range out {
		if st.Result == Failed {
			s.d.Log.Error("closing the gates: a step failed", "step", st.ID, "why", st.Detail, "left", st.Count)
		}
	}
	return out
}

func reason(err error) string {
	switch {
	case errors.Is(err, helper.ErrUnavailable):
		return "The helper service that changes the firewall is not running on this machine."
	case errors.Is(err, context.DeadlineExceeded):
		return "It took too long."
	}
	var h interface{ HelperMessage() string }
	if errors.As(err, &h) {
		return h.HelperMessage()
	}
	return err.Error()
}

// Open takes the mark away, so that everything is as it was.
func (s *Service) Open(ctx context.Context) error {
	s.work.Lock()
	defer s.work.Unlock()
	if !s.Closed() {
		return ErrOpen
	}
	if err := s.d.Store.SetSetting(ctx, setting, ""); err != nil {
		return err
	}
	s.mu.Lock()
	s.now = nil
	s.mu.Unlock()
	err := s.d.Firewall(ctx)
	s.d.Opened()
	s.d.Log.Warn("the gates were opened")
	return err
}
