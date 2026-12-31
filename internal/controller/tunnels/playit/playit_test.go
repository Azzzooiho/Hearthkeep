// SPDX-License-Identifier: AGPL-3.0-or-later

package playit

import (
	"context"
	"errors"
	"net/http/httptest"
	"testing"

	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	"github.com/azzzooiho/hearthkeep/internal/controller/tunnels"
	"github.com/azzzooiho/hearthkeep/internal/controller/tunnels/playittest"
)

func standIn(t *testing.T) (*playittest.Server, *Client) {
	t.Helper()
	s := playittest.New()
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	c := New()
	c.API = srv.URL
	return s, c
}

func TestLinking(t *testing.T) {
	s, c := standIn(t)
	ctx := context.Background()
	code, err := c.NewCode()
	if err != nil || len(code) != 20 || c.ApprovalURL(code) != "https://playit.gg/claim/"+code {
		t.Fatalf("code %q %v", code, err)
	}
	for state, want := range map[string]tunnels.LinkState{
		"WaitingForUserVisit": tunnels.LinkWaiting, "WaitingForUser": tunnels.LinkOpened, "UserRejected": tunnels.LinkRejected, "UserAccepted": tunnels.LinkApproved,
	} {
		s.Claim = state
		got, key, err := c.Poll(ctx, code)
		if err != nil || got != want || (key != "") != (want == tunnels.LinkApproved) {
			t.Errorf("%s: %s %q %v", state, got, key, err)
		}
	}
	s.Claim = "SomethingNew"
	if _, _, err := c.Poll(ctx, code); err == nil {
		t.Error("an unknown state was accepted")
	}
	s.Down = true
	if _, _, err := c.Poll(ctx, code); err == nil {
		t.Error("an outage was not noticed")
	}
}

func TestTunnels(t *testing.T) {
	for _, old := range []bool{false, true} {
		s, c := standIn(t)
		s.OldFormat = old
		ctx := context.Background()
		to := tunnels.Target{Host: "172.20.0.1", Port: 25565}
		id, err := c.Create(ctx, playittest.Key, tunnels.Want{Name: "Survival (hk-1-game)", Kind: tunnels.Kind{Game: templates.TunnelJava, Protocol: "tcp", Count: 1}, To: to})
		if err != nil {
			t.Fatal(old, err)
		}
		udp, err := c.Create(ctx, playittest.Key, tunnels.Want{Name: "ARK (hk-2-game)", Software: "ARK", Kind: tunnels.Kind{Protocol: "udp", Count: 2}, To: tunnels.Target{Host: "172.20.0.1", Port: 7777}})
		if err != nil || s.Tunnels[1].Protocol != "udp" || s.Tunnels[1].Count != 2 {
			t.Fatal(old, err, s.Tunnels[1])
		}
		if !old && s.Tunnels[1].Software != "ARK" {
			t.Errorf("playit.gg was not told the game: %+v", s.Tunnels[1])
		}
		a, err := c.Account(ctx, playittest.Key)
		if err != nil || len(a.Tunnels) != 2 || a.Paid || !a.Verified {
			t.Fatalf("%+v %v", a, err)
		}
		r := a.Tunnels[0]
		if r.ID != id || r.To != to || r.Address != "friends-40001.example.net" || r.Port != 40001 || r.Pending || r.Problem != "" {
			t.Errorf("java: %+v", r)
		}
		if r := a.Tunnels[1]; r.Address != "friends-40002.example.net:40002" || r.Host != "friends-40002.example.net" || r.Port != 40002 {
			t.Errorf("udp: %+v", r)
		}
		to.RealAddresses = true
		if err := c.Point(ctx, playittest.Key, id, to); err != nil || !s.Tunnels[0].Proxy {
			t.Errorf("point: %v %+v", err, s.Tunnels[0])
		}
		s.Tunnels[0].Enabled = false
		if a, _ = c.Account(ctx, playittest.Key); a.Tunnels[0].Problem != tunnels.ProblemDisabled || !a.Tunnels[0].To.RealAddresses {
			t.Errorf("switched off there: %+v", a.Tunnels[0])
		}
		if err := c.Delete(ctx, playittest.Key, udp); err != nil || len(s.Tunnels) != 1 {
			t.Errorf("delete: %v", err)
		}
		if err := c.Delete(ctx, playittest.Key, udp); !errors.Is(err, tunnels.ErrGone) {
			t.Errorf("deleted twice: %v", err)
		}
	}
}

func TestRefusals(t *testing.T) {
	s, c := standIn(t)
	ctx := context.Background()
	create := func(k tunnels.Kind) error {
		_, err := c.Create(ctx, playittest.Key, tunnels.Want{Name: "Test (hk-1-game)", Kind: k, To: tunnels.Target{Host: "172.20.0.1", Port: 9600}})
		return err
	}
	problem := func(err error) tunnels.Problem {
		var r *tunnels.Refusal
		if errors.As(err, &r) {
			return r.Problem
		}
		return ""
	}
	raw := tunnels.Kind{Protocol: "both", Count: 1}
	if !c.NeedsPaid(raw) || problem(create(raw)) != tunnels.ProblemPaid {
		t.Error("TCP for an unknown game is not free")
	}
	java := tunnels.Kind{Game: templates.TunnelJava, Protocol: "tcp", Count: 1}
	for code, want := range map[string]tunnels.Problem{
		"AccountPortLimitReached": tunnels.ProblemLimit, "RequiresVerifiedAccount": tunnels.ProblemUnverified,
		"AccountHasFlaggedTunnel": tunnels.ProblemFlagged, "NotAllowedWithReadOnly": tunnels.ProblemReadOnly, "AgentVersionTooOld": tunnels.ProblemNotReady, "NeverSeenBefore": tunnels.ProblemOther,
	} {
		s.Refuse = code
		if got := problem(create(java)); got != want {
			t.Errorf("%s: %s", code, got)
		}
	}
	if len(s.Tunnels) != 0 {
		t.Error("a refused tunnel was made")
	}
	s.Removed = true
	if _, err := c.Account(ctx, playittest.Key); problem(err) != tunnels.ProblemKey {
		t.Errorf("removed computer: %v", err)
	}
	s.Down = true
	if _, err := c.Account(ctx, playittest.Key); err == nil || problem(err) != "" {
		t.Errorf("outage: %v", err)
	}
}
