// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"context"
	"net/http"
	"slices"
	"time"

	"connectrpc.com/connect"
	"github.com/danielgtaylor/huma/v2"

	"github.com/azzzooiho/hearthkeep/internal/controller/network"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
	"github.com/azzzooiho/hearthkeep/internal/say"
)

// Steps of the first-run tour, in order.
const (
	tourAccount = "account"
	tourMachine = "machine"
	tourServer  = "server"
	tourPlay    = "play"
	tourConnect = "connect"
	tourInvite  = "invite"
)

// TourStep is one step of the tour. Whether it is done is looked up each
// time, never just ticked off.
type TourStep struct {
	ID      string `json:"id" enum:"account,machine,server,play,connect,invite"`
	State   string `json:"state" enum:"done,todo,skipped"`
	Problem string `json:"problem,omitempty" enum:"docker,disk,machine,untested,site" doc:"Why it is not done, when there is more to say. untested: done, but no website can prove that this game is reachable"`
}

// TourView is the first-run tour of the signed-in user.
type TourView struct {
	Open   bool       `json:"open" doc:"The tour is under way"`
	Server string     `json:"server,omitempty" doc:"The server the tour is about"`
	Steps  []TourStep `json:"steps" doc:"Only for administrators; everyone else gets a short look around"`
}

type tourOutput struct{ Body TourView }

func (s *Server) tourView(ctx context.Context, u store.User, t store.Tour) (*tourOutput, error) {
	v := TourView{Open: t.Open, Steps: []TourStep{}}
	// Nobody looks at the steps of a closed tour, so nothing is asked for them.
	if !t.Open || !u.IsAdmin {
		return &tourOutput{Body: v}, nil
	}
	in, err := s.tourServer(ctx, t)
	if err != nil {
		return nil, err
	}
	step := func(id string, done bool, problem string) {
		st := TourStep{ID: id, State: "todo", Problem: problem}
		switch {
		case done:
			st.State = "done"
		case slices.Contains(t.Skipped, id):
			st.State = "skipped"
		}
		v.Steps = append(v.Steps, st)
	}
	step(tourAccount, true, "")
	problem := s.machineProblem(ctx)
	step(tourMachine, problem == "", problem)
	if in == nil {
		for _, id := range []string{tourServer, tourPlay, tourConnect, tourInvite} {
			step(id, false, "")
		}
		return &tourOutput{Body: v}, nil
	}
	v.Server = in.ID
	step(tourServer, in.InstalledAt != nil, "")

	joined := t.Joined == in.ID
	if !joined {
		if joined, err = s.someonePlayed(ctx, in.ID); err != nil {
			return nil, err
		}
		if joined {
			if _, err := s.d.Store.UpdateTour(ctx, u.ID, func(t *store.Tour) { t.Joined = in.ID }); err != nil {
				return nil, err
			}
		}
	}
	step(tourPlay, joined, "")

	page, err := s.d.Store.JoinPage(ctx, in.ID)
	if err != nil {
		return nil, err
	}
	switch {
	case page.Place == "tailscale" && s.d.Network.Addresses(ctx).Tailscale != "":
		step(tourConnect, true, "")
	case t.Connected == in.ID && !t.Proven:
		step(tourConnect, true, "untested")
	default:
		step(tourConnect, t.Connected == in.ID, "")
	}

	link := page.Token != "" && (page.ExpiresAt == nil || page.ExpiresAt.After(time.Now()))
	// Without the public page, the link only opens where the panel does.
	if link && page.Place == "internet" && (s.d.JoinSite == nil || s.d.JoinSite.Status(ctx).URL == "") {
		step(tourInvite, false, "site")
	} else {
		step(tourInvite, link, "")
	}
	return &tourOutput{Body: v}, nil
}

// tourServer is the server the tour is about: the chosen one, or else the
// oldest. It is nil while there is none.
func (s *Server) tourServer(ctx context.Context, t store.Tour) (*store.Instance, error) {
	all, err := s.d.Instances.List(ctx)
	if err != nil || len(all) == 0 {
		return nil, err
	}
	if i := slices.IndexFunc(all, func(in store.Instance) bool { return in.ID == t.Server }); i >= 0 {
		return &all[i], nil
	}
	first := slices.MinFunc(all, func(a, b store.Instance) int { return a.CreatedAt.Compare(b.CreatedAt) })
	return &first, nil
}

// machineProblem says what stands in the way of running a server here.
func (s *Server) machineProblem(ctx context.Context) string {
	res, err := s.d.Agent.GetHostInfo(ctx, connect.NewRequest(&agentv1.GetHostInfoRequest{}))
	if err != nil {
		s.d.Log.Error("agent GetHostInfo failed", "err", err)
		return "machine"
	}
	if !res.Msg.GetDocker().GetReachable() {
		return "docker"
	}
	for _, w := range res.Msg.GetWarnings() {
		if w.GetCode() == "low_disk" {
			return "disk"
		}
		if w.GetSeverity() == agentv1.WarningSeverity_WARNING_SEVERITY_CRITICAL {
			return "machine"
		}
	}
	return ""
}

// someonePlayed says whether anybody ever joined a server. Some games only
// tell how many are playing, so those count while they are on.
func (s *Server) someonePlayed(ctx context.Context, id string) (bool, error) {
	seen, err := s.d.Store.SeenPlayers(ctx, id, 1)
	if err != nil || len(seen) > 0 {
		return len(seen) > 0, err
	}
	p := s.d.Instances.Players(id)
	return p != nil && p.Online > 0, nil
}

// tourChecked remembers how a connection check went, for the tour.
func (s *Server) tourChecked(ctx context.Context, id string, steps []network.Step) {
	c := current(ctx)
	if c == nil || !c.User.IsAdmin {
		return
	}
	t, err := s.d.Store.Tour(ctx, c.User.ID)
	if err != nil || !t.Open {
		return
	}
	in, err := s.tourServer(ctx, t)
	if err != nil || in == nil || in.ID != id {
		return
	}
	good, proven := checkWentWell(steps, s.networkView(ctx, *in).OutsideTest == "")
	if _, err := s.d.Store.UpdateTour(ctx, c.User.ID, func(t *store.Tour) {
		t.Connected, t.Proven = "", proven
		if good {
			t.Connected = id
		}
	}); err != nil {
		s.d.Log.Warn("could not save the tour", "err", err)
	}
}

// checkWentWell reads the result of a connection check. Only an answer from
// the internet proves it; when no website can test the game, everything
// before that has to be right.
func checkWentWell(steps []network.Step, untestable bool) (good, proven bool) {
	for _, st := range steps {
		if st.ID == "internet" {
			proven = st.Status == network.StepOK
			return proven || untestable && st.Status != network.StepFail, proven
		}
		if st.Status != network.StepOK && (untestable || st.Status == network.StepFail) {
			return false, false
		}
	}
	return false, false
}

func (s *Server) registerTour(api huma.API) {
	reg := func(op huma.Operation) huma.Operation {
		op.Security, op.Tags = sessionSecurity, []string{"Tour"}
		return op
	}
	huma.Register(api, reg(huma.Operation{
		OperationID: "getTour", Method: http.MethodGet, Path: "/tour",
		Summary: "How far you are in the first-run tour", Errors: []int{401},
	}), func(ctx context.Context, _ *struct{}) (*tourOutput, error) {
		c, err := requireUser(ctx)
		if err != nil {
			return nil, err
		}
		t, err := s.d.Store.Tour(ctx, c.User.ID)
		if err != nil {
			return nil, err
		}
		return s.tourView(ctx, c.User, t)
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "setTour", Method: http.MethodPut, Path: "/tour",
		Summary:     "Leave, resume or replay the tour, or skip a step",
		Description: "What is left out stays as it is. Steps cannot be marked as done: the panel looks that up.",
		Errors:      []int{401, 422},
	}), func(ctx context.Context, in *struct {
		Body struct {
			Open    *bool     `json:"open,omitempty"`
			Replay  bool      `json:"replay,omitempty" doc:"Start over: forget the skipped steps and the last connection check"`
			Server  *string   `json:"server,omitempty" maxLength:"40"`
			Skipped *[]string `json:"skipped,omitempty" maxItems:"6" enum:"account,machine,server,play,connect,invite"`
		}
	}) (*tourOutput, error) {
		c, err := requireUser(ctx)
		if err != nil {
			return nil, err
		}
		b := in.Body
		if b.Server != nil && *b.Server != "" {
			if !c.User.IsAdmin {
				return nil, errNoInstance
			}
			if _, err := s.d.Instances.Get(ctx, *b.Server); err != nil {
				return nil, problem(http.StatusUnprocessableEntity, say.Errorf("this server does not exist"))
			}
		}
		t, err := s.d.Store.UpdateTour(ctx, c.User.ID, func(t *store.Tour) {
			if b.Replay {
				*t = store.Tour{Open: true}
			}
			if b.Open != nil {
				t.Open = *b.Open
			}
			if b.Server != nil {
				t.Server = *b.Server
			}
			if b.Skipped != nil {
				t.Skipped = *b.Skipped
			}
		})
		if err != nil {
			return nil, err
		}
		return s.tourView(ctx, c.User, t)
	})
}
