// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/azzzooiho/hearthkeep/internal/controller/safety"
)

// SafetyFix is something the page can do.
type SafetyFix struct {
	Kind   string `json:"kind" enum:"panel,fence,home,whitelist,forward"`
	Target string `json:"target,omitempty" maxLength:"64" doc:"The server, or \"site\" for the public join page"`
}

// SafetyItem is one finding.
type SafetyItem struct {
	Status   string         `json:"status" enum:"ok,unknown,warn,bad"`
	Code     string         `json:"code" doc:"Names the words the page shows"`
	Values   map[string]any `json:"values,omitempty"`
	Instance string         `json:"instanceId,omitempty"`
	Fix      *SafetyFix     `json:"fix,omitempty"`
}

// SafetyCheck is one question with its answer.
type SafetyCheck struct {
	ID     string         `json:"id" enum:"panel,address,ports,admin,fence,minecraft,accounts,router,updates"`
	Status string         `json:"status" enum:"ok,unknown,warn,bad"`
	Code   string         `json:"code"`
	Values map[string]any `json:"values,omitempty"`
	Items  []SafetyItem   `json:"items"`
	Fix    *SafetyFix     `json:"fix,omitempty"`
}

// SafetyDone is a fix that can be undone.
type SafetyDone struct {
	ID     string    `json:"id"`
	Kind   string    `json:"kind"`
	Target string    `json:"target,omitempty"`
	Name   string    `json:"name,omitempty" doc:"The server's name then"`
	At     time.Time `json:"at"`
	By     string    `json:"by"`
}

// SafetyReport is the safety check page.
type SafetyReport struct {
	Status    string        `json:"status" enum:"ok,warn,bad" doc:"The worst answer. Checks without an answer are counted in unknown"`
	Unknown   int           `json:"unknown"`
	Checks    []SafetyCheck `json:"checks"`
	LookedAt  *time.Time    `json:"lookedAt,omitempty" doc:"When updates and the router were last looked at"`
	OutsideAt *time.Time    `json:"outsideAt,omitempty" doc:"When a website last tried the ports from the internet"`
	Done      []SafetyDone  `json:"done"`
}

type safetyOutput struct{ Body SafetyReport }

func (s *Server) safetyView(ctx context.Context) (*safetyOutput, error) {
	r, err := s.d.Safety.Look(ctx)
	if err != nil {
		return nil, err
	}
	fix := func(f *safety.Fix) *SafetyFix {
		if f == nil {
			return nil
		}
		return &SafetyFix{Kind: f.Kind, Target: f.Target}
	}
	v := SafetyReport{Status: r.Status, Unknown: r.Unknown, Done: []SafetyDone{}}
	if !r.Looked.IsZero() {
		v.LookedAt = &r.Looked
	}
	if r.Outside != nil {
		v.OutsideAt = &r.Outside.At
	}
	for _, c := range r.Checks {
		x := SafetyCheck{ID: c.ID, Status: c.Status, Code: c.Code, Values: c.Values, Items: []SafetyItem{}, Fix: fix(c.Fix)}
		for _, i := range c.Items {
			x.Items = append(x.Items, SafetyItem{Status: i.Status, Code: i.Code, Values: i.Values, Instance: i.Instance, Fix: fix(i.Fix)})
		}
		v.Checks = append(v.Checks, x)
	}
	for _, d := range r.Done {
		v.Done = append(v.Done, SafetyDone(d))
	}
	return &safetyOutput{Body: v}, nil
}

func (s *Server) safetyErr(err error) error {
	if errors.Is(err, safety.ErrUnknownFix) || errors.Is(err, safety.ErrBusy) {
		return problem(http.StatusConflict, err)
	}
	return s.instErr(err)
}

func (s *Server) registerSafety(api huma.API) {
	op := func(id, method, path, summary, description string) huma.Operation {
		return huma.Operation{
			OperationID: id, Method: method, Path: path, Summary: summary, Description: description,
			Tags: []string{"Safety"}, Security: sessionSecurity, Errors: []int{401, 403, 409},
		}
	}
	huma.Register(api, op("getSafety", http.MethodGet, "/safety", "Whether anything is open that should not be", "Answers at once, with what is known now."),
		func(ctx context.Context, _ *struct{}) (*safetyOutput, error) {
			if _, err := requireAdmin(ctx); err != nil {
				return nil, err
			}
			return s.safetyView(ctx)
		})
	huma.Register(api, op("checkSafety", http.MethodPost, "/safety/check", "Look again, also at what takes time",
		"Looks for updates and asks the router. With outside, websites (check-host.net, mcstatus.io) get the home's public address and try the open TCP ports; check-host.net publishes its tests."),
		func(ctx context.Context, in *struct {
			Body struct {
				Outside bool `json:"outside"`
			}
		}) (*safetyOutput, error) {
			if _, err := requireAdmin(ctx); err != nil {
				return nil, err
			}
			if err := s.d.Safety.Check(ctx, in.Body.Outside); err != nil {
				return nil, s.safetyErr(err)
			}
			return s.safetyView(ctx)
		})
	huma.Register(api, op("fixSafety", http.MethodPost, "/safety/fix", "Do what the page offers", "Can be undone. Closing the panel is done with closePanel instead."),
		func(ctx context.Context, in *struct {
			Body struct {
				SafetyFix
				People []string `json:"people,omitempty" maxItems:"200" doc:"For whitelist: players to put on it first"`
			}
		}) (*safetyOutput, error) {
			c, err := requireAdmin(ctx)
			if err != nil {
				return nil, err
			}
			f := safety.Fix{Kind: in.Body.Kind, Target: in.Body.Target}
			if err := s.d.Safety.Fix(ctx, f, in.Body.People, c.User.Username); err != nil {
				return nil, s.safetyErr(err)
			}
			s.audit(ctx, "safety.fix", safetyTarget(f), map[string]any{"kind": f.Kind})
			return s.safetyView(ctx)
		})
	huma.Register(api, op("undoSafety", http.MethodPost, "/safety/undo/{id}", "Put back what a fix changed", ""),
		func(ctx context.Context, in *struct {
			ID string `path:"id" maxLength:"32"`
		}) (*safetyOutput, error) {
			if _, err := requireAdmin(ctx); err != nil {
				return nil, err
			}
			d, err := s.d.Safety.Undo(ctx, in.ID)
			if err != nil {
				return nil, s.safetyErr(err)
			}
			s.audit(ctx, "safety.undo", safetyTarget(safety.Fix{Kind: d.Kind, Target: d.Target}), map[string]any{"kind": d.Kind})
			return s.safetyView(ctx)
		})
}

func safetyTarget(f safety.Fix) string {
	if f.Target == "" || f.Target == safety.SiteTarget {
		return ""
	}
	return "instance:" + f.Target
}
