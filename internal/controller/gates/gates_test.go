// SPDX-License-Identifier: AGPL-3.0-or-later

package gates

import (
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"

	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/db"
	"github.com/azzzooiho/hearthkeep/internal/helper"
)

type house struct {
	Deps
	firewall, tunnels error
	router            [2]int
	routerErr         error
	panelClosed       bool
	opened            int
}

var (
	home   = netip.MustParseAddr("192.168.1.9")
	abroad = netip.MustParseAddr("203.0.113.9")
)

func newHouse(t *testing.T) *house {
	t.Helper()
	database, err := db.Open(t.Context(), filepath.Join(t.TempDir(), "x.db"), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	h := &house{router: [2]int{1, 0}}
	h.Deps = Deps{
		Store: store.New(database), Log: slog.New(slog.DiscardHandler),
		Stranger:    func(a netip.Addr) bool { return a == abroad },
		PanelClosed: func() bool { return h.panelClosed },
		Firewall:    func(context.Context) error { return h.firewall },
		Tunnels:     func(context.Context) (bool, error) { return true, h.tunnels },
		Router:      func(context.Context) (int, int, error) { return h.router[0], h.router[1], h.routerErr },
		JoinSite:    func(context.Context) (bool, error) { return false, nil },
		Opened:      func() { h.opened++ },
	}
	return h
}

func (h *house) service(t *testing.T) *Service {
	t.Helper()
	s, err := New(t.Context(), h.Deps)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func results(st State) string {
	var out []string
	for _, x := range st.Steps {
		out = append(out, x.ID+"="+x.Result)
	}
	return strings.Join(out, " ")
}

func TestCloseSurvivesARestart(t *testing.T) {
	h := newHouse(t)
	s := h.service(t)
	st, err := s.Close(t.Context(), "mia", home)
	if err != nil || results(st) != "firewall=done tunnels=done router=done join_site=nothing panel=done" {
		t.Fatalf("%s %v", results(st), err)
	}
	s = h.service(t) // the panel starts again
	if st := s.State(); !s.Closed() || !s.PanelToo() || st.By != "mia" || st.Steps[2].Count != 1 {
		t.Errorf("after a restart: %+v", st)
	}
	if _, err := s.Close(t.Context(), "mia", home); !errors.Is(err, ErrClosed) {
		t.Errorf("twice: %v", err)
	}
	if err := s.Open(t.Context()); err != nil || h.opened != 1 || s.Closed() || h.service(t).Closed() {
		t.Errorf("open: %v", err)
	}
	if err := s.Open(t.Context()); !errors.Is(err, ErrOpen) {
		t.Errorf("open twice: %v", err)
	}
}

// Whoever presses the button must not be shut out by it.
func TestPanelStaysReachable(t *testing.T) {
	for _, x := range []struct {
		name  string
		from  netip.Addr
		setup func(*house)
		want  string
	}{
		{"from abroad", abroad, func(*house) {}, Skipped},
		{"certificate over the internet", home, func(h *house) { h.NeedsOpen = true }, Skipped},
		{"closed already", abroad, func(h *house) { h.panelClosed = true }, Nothing},
	} {
		h := newHouse(t)
		x.setup(h)
		s := h.service(t)
		st, err := s.Close(t.Context(), "mia", x.from)
		if err != nil || st.Steps[4].Result != x.want || s.PanelToo() {
			t.Errorf("%s: %s %v", x.name, results(st), err)
		}
	}
}

func TestAStepThatFails(t *testing.T) {
	h := newHouse(t)
	h.firewall, h.tunnels, h.routerErr = helper.ErrUnavailable, context.DeadlineExceeded, errors.New("no answer")
	s := h.service(t)
	st, err := s.Close(t.Context(), "mia", home)
	if err != nil || !s.Closed() || results(st) != "firewall=failed tunnels=failed router=failed join_site=nothing panel=done" {
		t.Fatalf("the gates stay closed, whatever fails: %s %v", results(st), err)
	}
	for _, x := range st.Steps[:3] {
		if x.Detail == "" {
			t.Errorf("%s does not say why", x.ID)
		}
	}
	h.firewall, h.tunnels, h.routerErr, h.router = nil, nil, nil, [2]int{3, 1}
	if st, err = s.Again(t.Context()); err != nil || results(st) != "firewall=done tunnels=done router=failed join_site=nothing panel=done" || st.Steps[2].Count != 1 {
		t.Errorf("one rule left: %+v %v", st.Steps, err)
	}
	// Nothing is left to remove, which is a success and not "there was none".
	h.router = [2]int{0, 0}
	for range 2 {
		if st, err = s.Again(t.Context()); err != nil || st.Steps[2] != (Step{ID: StepRouter, Result: Done, Count: 1}) {
			t.Errorf("all gone: %+v %v", st.Steps, err)
		}
	}
	if len(st.Steps) != 5 {
		t.Errorf("steps pile up: %s", results(st))
	}
}

// A mark that cannot be read counts as closed.
func TestADamagedMark(t *testing.T) {
	h := newHouse(t)
	if err := h.Store.SetSetting(t.Context(), setting, "{"); err != nil {
		t.Fatal(err)
	}
	if !h.service(t).Closed() {
		t.Error("open")
	}
}
