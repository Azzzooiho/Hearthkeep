// SPDX-License-Identifier: AGPL-3.0-or-later

package gate

import (
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/db"
	"github.com/azzzooiho/hearthkeep/internal/helper"
	"github.com/azzzooiho/hearthkeep/internal/netinfo"
)

type fakeHelper struct {
	reqs   []helper.GateRequest // changes only
	active bool
	err    error
}

func (f *fakeHelper) Gate(_ context.Context, r helper.GateRequest) (helper.GateState, error) {
	if f.err != nil {
		return helper.GateState{}, f.err
	}
	if r.Action == helper.GateSet {
		f.reqs = append(f.reqs, r)
		f.active = true
	}
	return helper.GateState{Active: f.active}, nil
}

func (f *fakeHelper) last() helper.GateRequest { return f.reqs[len(f.reqs)-1] }

var (
	home     = netinfo.Neighbourhood{Prefixes: []netip.Prefix{netip.MustParsePrefix("192.168.1.0/24")}, Routers: []netip.Addr{netip.MustParseAddr("192.168.1.1")}}
	owner    = netip.MustParseAddr("192.168.1.50")
	stranger = netip.MustParseAddr("8.8.8.8")
)

type rig struct {
	*Service
	h    *fakeHelper
	st   *store.Store
	now  time.Time
	home netinfo.Neighbourhood
	nets []Network
}

func newRig(t *testing.T, change func(*Deps)) *rig {
	t.Helper()
	database, err := db.Open(t.Context(), filepath.Join(t.TempDir(), "db.sqlite"), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	r := &rig{h: &fakeHelper{}, st: store.New(database), now: time.Unix(1_800_000_000, 0), home: home}
	d := Deps{
		Store: r.st, Helper: r.h, Log: slog.New(slog.DiscardHandler),
		Networks: func(context.Context) ([]Network, error) { return r.nets, nil },
		Read:     func() netinfo.Neighbourhood { return r.home }, Now: func() time.Time { return r.now },
	}
	if change != nil {
		change(&d)
	}
	if r.Service, err = New(t.Context(), d); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestHowAnInstallationStarts(t *testing.T) {
	old := func(d *Deps) { // an installation from before 3.0 has an owner already
		if _, err := d.Store.CreateFirstAdmin(t.Context(), "owner", "hash"); err != nil {
			t.Fatal(err)
		}
	}
	rented := func(d *Deps) {
		d.Read = func() netinfo.Neighbourhood {
			return netinfo.Neighbourhood{Prefixes: []netip.Prefix{netip.MustParsePrefix("5.6.7.0/24")}, Routers: []netip.Addr{netip.MustParseAddr("5.6.7.1")}}
		}
	}
	for name, c := range map[string]struct {
		change func(*Deps)
		closed bool
	}{
		"new, at home":                {nil, true},
		"new, rented on the internet": {rented, false},
		"new, rented, with a private network too": {func(d *Deps) {
			d.Read = func() netinfo.Neighbourhood {
				return netinfo.Neighbourhood{Prefixes: []netip.Prefix{netip.MustParsePrefix("10.1.0.0/16"), netip.MustParsePrefix("5.6.7.0/24")}}
			}
		}, false},
		"new, certificate needs internet": {func(d *Deps) { d.NeedsOpen = true }, false},
		"updated from 2.7":                {old, false},
	} {
		r := newRig(t, c.change)
		if got := r.Refuses(stranger); got != c.closed {
			t.Errorf("%s: closed to strangers = %v", name, got)
		}
		if r.Refuses(owner) || r.Refuses(netip.MustParseAddr("127.0.0.1")) || r.Refuses(netip.MustParseAddr("100.100.1.2")) {
			t.Errorf("%s: closed to home, this machine or Tailscale", name)
		}
	}
}

func TestClosingNeedsAConfirmation(t *testing.T) {
	r := newRig(t, nil)
	ctx := t.Context()
	if err := r.Open(ctx); err != nil || r.Refuses(stranger) {
		t.Fatalf("open: %v", err)
	}
	if err := r.TryClose(ctx, stranger); !errors.Is(err, ErrFromOutside) {
		t.Fatalf("someone outside may lock themselves out: %v", err)
	}
	if err := r.TryClose(ctx, owner); err != nil {
		t.Fatal(err)
	}
	if q := r.h.last(); !q.Trial || !q.PanelLocal || !r.Refuses(stranger) || r.Refuses(owner) {
		t.Fatalf("trial: %+v", q)
	}
	n := len(r.h.reqs)
	if err := r.sync(ctx, false); err != nil || len(r.h.reqs) != n {
		t.Fatal("the regular check ended the trial")
	}
	r.now = r.now.Add(61 * time.Second)
	if r.Refuses(stranger) {
		t.Fatal("still closed after a minute without confirmation")
	}
	if err := r.Confirm(ctx, owner); !errors.Is(err, ErrNoTrial) {
		t.Fatalf("confirmed too late: %v", err)
	}
	if err := r.sync(ctx, false); err != nil || r.h.last().PanelLocal || r.h.last().Trial {
		t.Fatalf("after the trial: %+v, %v", r.h.last(), err)
	}
	if err := r.TryClose(ctx, owner); err != nil {
		t.Fatal(err)
	}
	if err := r.Confirm(ctx, owner); err != nil {
		t.Fatal(err)
	}
	if q := r.h.last(); q.Trial || !q.PanelLocal {
		t.Fatalf("confirmed: %+v", q)
	}
	r.now = r.now.Add(time.Hour)
	again, err := New(ctx, r.d)
	if err != nil || !r.Refuses(stranger) || !again.Refuses(stranger) {
		t.Fatalf("not kept: %v", err)
	}
}

func TestWithoutAFirewallThePanelStillRefuses(t *testing.T) {
	r := newRig(t, nil)
	r.h.err = helper.ErrContainer
	if err := r.sync(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	st, err := r.State(t.Context())
	if err != nil || !errors.Is(st.Err, helper.ErrUnavailable) || !r.Refuses(stranger) {
		t.Fatalf("%+v, %v", st, err)
	}
}

func TestKeepsTheFirewallAsItShouldBe(t *testing.T) {
	r := newRig(t, nil)
	ctx := t.Context()
	in := store.Instance{ID: "abcd2345", Name: "Plugin with a database", TemplateID: "x", NodeID: "local", HomeAccess: true}
	old := store.Instance{ID: "zzzz2345", Name: "Old", TemplateID: "x", NodeID: "local"}
	for _, i := range []store.Instance{in, old} {
		if err := r.st.CreateInstance(ctx, i); err != nil {
			t.Fatal(err)
		}
	}
	r.nets = []Network{{Instance: old.ID, Interface: "br-0123456789ab"}}
	check := func(what string, sends int) helper.GateRequest {
		t.Helper()
		n := len(r.h.reqs)
		if err := r.sync(ctx, false); err != nil {
			t.Fatal(err)
		}
		if got := len(r.h.reqs) - n; got != sends {
			t.Fatalf("%s: sent %d times, want %d", what, got, sends)
		}
		return r.h.last()
	}
	q := check("at the start", 1)
	if !q.Fence || !slices.Equal(q.Bridges, []string{"br-0123456789ab"}) || !slices.Equal(q.Exempt, []string{"hkg-abcd2345"}) {
		t.Fatalf("rules: %+v", q)
	}
	check("nothing changed", 0)
	r.h.active = false
	check("not looked at every time", 0)
	r.now = r.now.Add(lookEvery)
	check("the rules are gone", 1)
	r.home.Routers = []netip.Addr{netip.MustParseAddr("192.168.1.254")}
	check("a new router", 1)
	r.home = netinfo.Neighbourhood{}
	if check("the cable is out", 0); !r.Refuses(netip.MustParseAddr("192.168.1.254")) {
		t.Fatal("forgot the router")
	}
	r.nets = append(r.nets, Network{Instance: in.ID, Interface: "br-ba9876543210"})
	if q = check("an old network that may go home", 1); !slices.Equal(q.Exempt, []string{"br-ba9876543210"}) {
		t.Fatalf("exempt: %+v", q)
	}
	r.h.err = errors.New("broken")
	r.now = r.now.Add(lookEvery)
	check("the helper fails", 0)
	r.h.err = nil
	check("not asked again at once", 0)
	r.now = r.now.Add(time.Minute)
	check("and works again", 1)
}
