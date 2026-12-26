// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/azzzooiho/hearthkeep/internal/controller/instances"
	"github.com/azzzooiho/hearthkeep/internal/controller/rbac"
	"github.com/azzzooiho/hearthkeep/internal/controller/scheduler"
)

// MemoryView is the value of a "memory" error detail, in bytes.
type MemoryView struct {
	Need  int64 `json:"need"`
	Free  int64 `json:"free"`
	Total int64 `json:"total"`
}

// StoppableView is the value of a "memory.stop" error detail: a running
// server that could be stopped to make room.
type StoppableView struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Frees   int64  `json:"frees"`
	Enough  bool   `json:"enough"`
	Players *int   `json:"players,omitempty"`
	CanStop bool   `json:"canStop"`
}

// memoryErr explains that a server does not fit. It names only servers the
// user may see.
func memoryErr(e *instances.MemoryError, set *rbac.Set) error {
	details := []error{&huma.ErrorDetail{Message: e.Error(), Location: "memory", Value: MemoryView{Need: e.Need, Free: max(e.Free, 0), Total: e.Total}}}
	for _, o := range e.Stoppable {
		if !set.Can(o.ID, rbac.View) {
			continue
		}
		details = append(details, &huma.ErrorDetail{Message: o.Name, Location: "memory.stop", Value: StoppableView{
			ID: o.ID, Name: o.Name, Frees: o.Frees, Enough: o.Enough, Players: o.Players, CanStop: set.Can(o.ID, rbac.Power),
		}})
	}
	return problem(409, e, details...)
}

// ResourcesView says what a server may use, used and stores.
type ResourcesView struct {
	MemoryLimitBytes int64           `json:"memoryLimitBytes" doc:"The most memory the server may use; 0 for no limit"`
	DiskBytes        *int64          `json:"diskBytes,omitempty" doc:"Size of the server's files, measured at most a minute ago"`
	Run              *RunView        `json:"run,omitempty" doc:"The current or last run"`
	Compressed       *CompressedView `json:"compressed,omitempty" doc:"The machine's compressed memory, for games that can use it"`
}

// CompressedView is the machine's compressed memory, for all servers together.
type CompressedView struct {
	SizeBytes   int64 `json:"sizeBytes" doc:"How much can be put away; 0 when the machine is not set up for it"`
	StoredBytes int64 `json:"storedBytes" doc:"How much is put away now"`
	UsedBytes   int64 `json:"usedBytes" doc:"The memory that takes"`
}

// RunView is a server's current or last run.
type RunView struct {
	StartedAt       time.Time  `json:"startedAt"`
	EndedAt         *time.Time `json:"endedAt,omitempty"`
	PeakMemoryBytes int64      `json:"peakMemoryBytes"`
	PeakCPUPercent  float64    `json:"peakCpuPercent" doc:"100 = one CPU core"`
}

type resourcesOutput struct {
	Body ResourcesView
}

type countdownInput struct {
	ID   string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$" doc:"Instance ID"`
	Body struct {
		Minutes int `json:"minutes" minimum:"1" maximum:"60"`
	}
}

func (s *Server) registerRunning(api huma.API) {
	tags := []string{"Instances"}

	huma.Register(api, huma.Operation{
		OperationID: "getInstanceResources", Method: http.MethodGet, Path: "/instances/{id}/resources", Tags: tags, Security: sessionSecurity,
		Summary: "Memory limit, last run's peak use and size on disk", Errors: []int{401, 403, 404},
	}, func(ctx context.Context, in *idPath) (*resourcesOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.View); err != nil {
			return nil, err
		}
		r, err := s.d.Instances.Resources(ctx, in.ID)
		if err != nil {
			return nil, s.instErr(err)
		}
		out := &resourcesOutput{Body: ResourcesView{MemoryLimitBytes: r.MemoryLimit}}
		if r.DiskBytes >= 0 {
			out.Body.DiskBytes = &r.DiskBytes
		}
		if c := r.Compressed; c != nil {
			out.Body.Compressed = &CompressedView{SizeBytes: c.Size, StoredBytes: c.Stored, UsedBytes: c.Used}
		}
		if r.Run != nil {
			out.Body.Run = &RunView{StartedAt: r.Run.StartedAt, EndedAt: r.Run.EndedAt, PeakMemoryBytes: r.Run.PeakMemory, PeakCPUPercent: r.Run.PeakCPU}
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "startRestartCountdown", Method: http.MethodPost, Path: "/instances/{id}/countdown", DefaultStatus: http.StatusAccepted,
		Tags: tags, Security: sessionSecurity,
		Summary:     "Warn players, then restart",
		Description: "Shows a message in the game at set points (such as 5 minutes, 1 minute and 10 seconds before) and then restarts the server.",
		Errors:      []int{401, 403, 404, 409, 422},
	}, func(ctx context.Context, in *countdownInput) (*instanceOutput, error) {
		cur, _, err := s.authorize(ctx, in.ID, rbac.Power)
		if err != nil {
			return nil, err
		}
		if cur.User.IsAdmin {
			ctx = instances.AsAdmin(ctx)
		}
		if _, err := s.d.Scheduler.RestartSoon(ctx, in.ID, in.Body.Minutes, cur.User.Username); err != nil {
			return nil, s.instErr(err)
		}
		s.audit(ctx, "instance.countdown", "instance:"+in.ID, map[string]any{"minutes": in.Body.Minutes})
		return s.instanceNow(ctx, in.ID)
	})

	huma.Register(api, huma.Operation{
		OperationID: "cancelRestartCountdown", Method: http.MethodDelete, Path: "/instances/{id}/countdown", DefaultStatus: http.StatusNoContent,
		Tags: tags, Security: sessionSecurity,
		Summary: "Cancel a restart that is counting down", Errors: []int{401, 403, 404, 409},
	}, func(ctx context.Context, in *idPath) (*struct{}, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.Power); err != nil {
			return nil, err
		}
		if err := s.d.Scheduler.CancelRestart(in.ID); errors.Is(err, scheduler.ErrNoRestart) {
			return nil, huma.Error409Conflict("No restart is counting down.")
		} else if err != nil {
			return nil, s.instErr(err)
		}
		s.audit(ctx, "instance.countdown_cancel", "instance:"+in.ID, nil)
		return nil, nil
	})
}

func (s *Server) instanceNow(ctx context.Context, id string) (*instanceOutput, error) {
	inst, err := s.d.Instances.Get(ctx, id)
	if err != nil {
		return nil, s.instErr(err)
	}
	return &instanceOutput{Body: s.instanceView(ctx, inst)}, nil
}
