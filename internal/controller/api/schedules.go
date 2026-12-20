// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/danielgtaylor/huma/v2"

	"github.com/azzzooiho/hearthkeep/internal/controller/rbac"
	"github.com/azzzooiho/hearthkeep/internal/controller/scheduler"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
)

// ScheduleView is a scheduled task as the API shows it.
type ScheduleView struct {
	ID            int64       `json:"id"`
	Name          string      `json:"name"`
	Cron          string      `json:"cron" doc:"Five fields: minute hour day month weekday, in the panel's time zone"`
	Action        string      `json:"action" enum:"restart,stop,start,backup,command,update,update-check"`
	Command       string      `json:"command,omitempty"`
	WarnMinutes   int         `json:"warnMinutes"`
	OnlyWhenEmpty bool        `json:"onlyWhenEmpty"`
	Enabled       bool        `json:"enabled"`
	Running       bool        `json:"running" doc:"A run is in progress, such as a countdown"`
	NextRuns      []time.Time `json:"nextRuns" doc:"The next times it runs, if enabled"`
	LastRunAt     *time.Time  `json:"lastRunAt,omitempty"`
	LastResult    string      `json:"lastResult,omitempty" enum:"running,ok,skipped,failed"`
	LastMessage   string      `json:"lastMessage,omitempty"`
	CreatedBy     string      `json:"createdBy"`
}

// ScheduleBody is what a client sends to create or change a task.
type ScheduleBody struct {
	Name          string `json:"name" minLength:"1" maxLength:"60"`
	Cron          string `json:"cron" minLength:"1" maxLength:"100"`
	Action        string `json:"action" enum:"restart,stop,start,backup,command,update,update-check"`
	Command       string `json:"command,omitempty" maxLength:"1000" doc:"The console command, for the command task"`
	WarnMinutes   int    `json:"warnMinutes,omitempty" minimum:"0" maximum:"60" doc:"Warn players this many minutes before a restart, stop or update"`
	OnlyWhenEmpty bool   `json:"onlyWhenEmpty,omitempty" doc:"Skip the run when players are online"`
	Enabled       bool   `json:"enabled"`
}

func (s *Server) scheduleView(sc store.Schedule) ScheduleView {
	v := ScheduleView{
		ID: sc.ID, Name: sc.Name, Cron: sc.Cron, Action: sc.Action, Command: sc.Command, WarnMinutes: sc.WarnMinutes,
		OnlyWhenEmpty: sc.OnlyWhenEmpty, Enabled: sc.Enabled, Running: s.d.Scheduler.Running(sc.ID), NextRuns: []time.Time{},
		LastRunAt: sc.LastRunAt, LastResult: sc.LastResult, LastMessage: sc.LastMessage, CreatedBy: sc.CreatedBy,
	}
	if sc.Enabled {
		if runs, err := scheduler.NextRuns(sc.Cron, time.Now().In(s.d.Scheduler.Location()), 3); err == nil {
			v.NextRuns = runs
		}
	}
	return v
}

// actionPerm is the permission a task needs besides "schedule": scheduling
// a restart must not let someone restart a server they could not restart
// by hand.
func actionPerm(action string) rbac.Perm {
	switch action {
	case store.ActionRestart, store.ActionStop, store.ActionStart:
		return rbac.Power
	case store.ActionBackup:
		return rbac.Backups
	case store.ActionCommand:
		return rbac.ConsoleWrite
	case store.ActionUpdate:
		return rbac.InstanceManage
	}
	return rbac.View
}

func validSchedule(b *ScheduleBody) error {
	b.Name = strings.TrimSpace(b.Name)
	b.Cron = strings.Join(strings.Fields(b.Cron), " ")
	var details []error
	if b.Name == "" {
		details = append(details, &huma.ErrorDetail{Message: "give the task a name", Location: "body.name"})
	}
	if _, err := scheduler.Parse(b.Cron); err != nil {
		details = append(details, &huma.ErrorDetail{Message: err.Error(), Location: "body.cron", Value: b.Cron})
	}
	if b.Action == store.ActionCommand {
		b.Command = strings.TrimSpace(b.Command)
		if b.Command == "" || strings.ContainsAny(b.Command, "\r\n") || !utf8.ValidString(b.Command) {
			details = append(details, &huma.ErrorDetail{Message: "a command is one line of text", Location: "body.command"})
		}
	} else {
		b.Command = ""
	}
	switch b.Action {
	case store.ActionRestart, store.ActionStop, store.ActionUpdate:
	default:
		b.WarnMinutes = 0
	}
	if len(details) > 0 {
		return huma.Error422UnprocessableEntity("The task is not valid.", details...)
	}
	return nil
}

type scheduleListOutput struct {
	Body struct {
		Schedules []ScheduleView `json:"schedules"`
		TimeZone  string         `json:"timeZone" doc:"The time zone schedules run in"`
		// CanWarn says whether the game can show players a countdown.
		CanWarn bool `json:"canWarn"`
	}
}

type scheduleOutput struct {
	Body ScheduleView
}

type createScheduleInput struct {
	ID   string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$" doc:"Instance ID"`
	Body ScheduleBody
}

type schedulePath struct {
	ID         string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$" doc:"Instance ID"`
	ScheduleID int64  `path:"scheduleId" minimum:"1"`
}

type updateScheduleInput struct {
	ID         string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$" doc:"Instance ID"`
	ScheduleID int64  `path:"scheduleId" minimum:"1"`
	Body       ScheduleBody
}

type previewInput struct {
	Cron string `query:"cron" maxLength:"100"`
}

type previewOutput struct {
	Body struct {
		NextRuns []time.Time `json:"nextRuns"`
		TimeZone string      `json:"timeZone"`
	}
}

func (s *Server) registerSchedules(api huma.API) {
	reg := func(op huma.Operation) huma.Operation {
		op.Security = sessionSecurity
		op.Tags = []string{"Schedules"}
		return op
	}
	// authorize checks "schedule" on the server and, for a task, the
	// permission its action needs.
	authorize := func(ctx context.Context, id, action string) (string, error) {
		cur, set, err := s.authorize(ctx, id, rbac.Schedule)
		if err != nil {
			return "", err
		}
		if action != "" && !set.Can(id, actionPerm(action)) {
			return "", huma.Error403Forbidden("you may not do this task on this server yourself, so you can't schedule it")
		}
		return cur.User.Username, nil
	}
	get := func(ctx context.Context, id string, scheduleID int64) (store.Schedule, error) {
		sc, err := s.d.Store.Schedule(ctx, id, scheduleID)
		if errors.Is(err, store.ErrNotFound) {
			return sc, huma.Error404NotFound("scheduled task not found")
		}
		return sc, err
	}

	huma.Register(api, reg(huma.Operation{
		OperationID: "listSchedules", Method: http.MethodGet, Path: "/instances/{id}/schedules",
		Summary: "List an instance's scheduled tasks", Errors: []int{401, 403, 404},
	}), func(ctx context.Context, in *idPath) (*scheduleListOutput, error) {
		if _, err := authorize(ctx, in.ID, ""); err != nil {
			return nil, err
		}
		inst, err := s.d.Instances.Get(ctx, in.ID)
		if err != nil {
			return nil, s.instErr(err)
		}
		list, err := s.d.Store.Schedules(ctx, in.ID)
		if err != nil {
			return nil, err
		}
		out := &scheduleListOutput{}
		out.Body.Schedules = make([]ScheduleView, len(list))
		for i, sc := range list {
			out.Body.Schedules[i] = s.scheduleView(sc)
		}
		out.Body.TimeZone = scheduler.ZoneName(s.d.Scheduler.Location())
		out.Body.CanWarn = s.d.Instances.CanBroadcast(inst)
		return out, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "previewSchedule", Method: http.MethodGet, Path: "/schedule-preview",
		Summary: "Show when a cron expression runs next", Errors: []int{401, 422},
	}), func(ctx context.Context, in *previewInput) (*previewOutput, error) {
		if _, err := requireUser(ctx); err != nil {
			return nil, err
		}
		runs, err := scheduler.NextRuns(strings.Join(strings.Fields(in.Cron), " "), time.Now().In(s.d.Scheduler.Location()), 3)
		if err != nil {
			return nil, huma.Error422UnprocessableEntity(err.Error())
		}
		out := &previewOutput{}
		out.Body.NextRuns = runs
		out.Body.TimeZone = scheduler.ZoneName(s.d.Scheduler.Location())
		return out, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "createSchedule", Method: http.MethodPost, Path: "/instances/{id}/schedules", DefaultStatus: http.StatusCreated,
		Summary: "Add a scheduled task", Errors: []int{401, 403, 404, 422},
	}), func(ctx context.Context, in *createScheduleInput) (*scheduleOutput, error) {
		by, err := authorize(ctx, in.ID, in.Body.Action)
		if err != nil {
			return nil, err
		}
		if err := validSchedule(&in.Body); err != nil {
			return nil, err
		}
		if _, err := s.d.Instances.Get(ctx, in.ID); err != nil {
			return nil, s.instErr(err)
		}
		b := in.Body
		sc, err := s.d.Store.CreateSchedule(ctx, store.Schedule{
			InstanceID: in.ID, Name: b.Name, Cron: b.Cron, Action: b.Action, Command: b.Command, WarnMinutes: b.WarnMinutes,
			OnlyWhenEmpty: b.OnlyWhenEmpty, Enabled: b.Enabled, CreatedBy: by,
		})
		if err != nil {
			return nil, err
		}
		s.audit(ctx, "schedule.create", "instance:"+in.ID, map[string]any{"schedule": sc.ID, "name": sc.Name, "cron": sc.Cron, "task": sc.Action, "command": sc.Command})
		return &scheduleOutput{Body: s.scheduleView(sc)}, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "updateSchedule", Method: http.MethodPut, Path: "/instances/{id}/schedules/{scheduleId}",
		Summary: "Change a scheduled task", Description: "Turning a task off also cancels a countdown in progress.",
		Errors: []int{401, 403, 404, 422},
	}), func(ctx context.Context, in *updateScheduleInput) (*scheduleOutput, error) {
		if _, err := authorize(ctx, in.ID, in.Body.Action); err != nil {
			return nil, err
		}
		old, err := get(ctx, in.ID, in.ScheduleID)
		if err != nil {
			return nil, err
		}
		// Changing someone else's task also needs the rights for what it did.
		if _, err := authorize(ctx, in.ID, old.Action); err != nil {
			return nil, err
		}
		if err := validSchedule(&in.Body); err != nil {
			return nil, err
		}
		b := in.Body
		old.Name, old.Cron, old.Action, old.Command, old.WarnMinutes, old.OnlyWhenEmpty, old.Enabled =
			b.Name, b.Cron, b.Action, b.Command, b.WarnMinutes, b.OnlyWhenEmpty, b.Enabled
		sc, err := s.d.Store.UpdateSchedule(ctx, old)
		if err != nil {
			return nil, err
		}
		if !sc.Enabled {
			s.d.Scheduler.Cancel(sc.ID)
		}
		s.audit(ctx, "schedule.update", "instance:"+in.ID, map[string]any{"schedule": sc.ID, "name": sc.Name, "cron": sc.Cron, "task": sc.Action, "enabled": sc.Enabled})
		return &scheduleOutput{Body: s.scheduleView(sc)}, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "deleteSchedule", Method: http.MethodDelete, Path: "/instances/{id}/schedules/{scheduleId}", DefaultStatus: http.StatusNoContent,
		Summary: "Delete a scheduled task", Description: "Also cancels a countdown in progress.", Errors: []int{401, 403, 404},
	}), func(ctx context.Context, in *schedulePath) (*struct{}, error) {
		if _, err := authorize(ctx, in.ID, ""); err != nil {
			return nil, err
		}
		sc, err := get(ctx, in.ID, in.ScheduleID)
		if err != nil {
			return nil, err
		}
		if _, err := authorize(ctx, in.ID, sc.Action); err != nil {
			return nil, err
		}
		s.d.Scheduler.Cancel(sc.ID)
		if err := s.d.Store.DeleteSchedule(ctx, in.ID, sc.ID); err != nil {
			return nil, err
		}
		s.audit(ctx, "schedule.delete", "instance:"+in.ID, map[string]any{"schedule": sc.ID, "name": sc.Name})
		return nil, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "runSchedule", Method: http.MethodPost, Path: "/instances/{id}/schedules/{scheduleId}/run", DefaultStatus: http.StatusAccepted,
		Summary: "Run a scheduled task now", Description: "Runs it once, with its countdown, whether or not it is turned on.",
		Errors: []int{401, 403, 404, 409},
	}), func(ctx context.Context, in *schedulePath) (*scheduleOutput, error) {
		if _, err := authorize(ctx, in.ID, ""); err != nil {
			return nil, err
		}
		sc, err := get(ctx, in.ID, in.ScheduleID)
		if err != nil {
			return nil, err
		}
		by, err := authorize(ctx, in.ID, sc.Action)
		if err != nil {
			return nil, err
		}
		if !s.d.Scheduler.Start(sc, by) {
			return nil, huma.Error409Conflict("this task is already running")
		}
		s.audit(ctx, "schedule.run_now", "instance:"+in.ID, map[string]any{"schedule": sc.ID, "name": sc.Name})
		if sc, err = get(ctx, in.ID, in.ScheduleID); err != nil {
			return nil, err
		}
		return &scheduleOutput{Body: s.scheduleView(sc)}, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "cancelSchedule", Method: http.MethodPost, Path: "/instances/{id}/schedules/{scheduleId}/cancel",
		Summary: "Cancel a task's run in progress", Description: "Stops a countdown before the task acts.",
		Errors: []int{401, 403, 404},
	}), func(ctx context.Context, in *schedulePath) (*scheduleOutput, error) {
		if _, err := authorize(ctx, in.ID, ""); err != nil {
			return nil, err
		}
		sc, err := get(ctx, in.ID, in.ScheduleID)
		if err != nil {
			return nil, err
		}
		s.d.Scheduler.Cancel(sc.ID)
		s.audit(ctx, "schedule.cancel", "instance:"+in.ID, map[string]any{"schedule": sc.ID, "name": sc.Name})
		return &scheduleOutput{Body: s.scheduleView(sc)}, nil
	})
}
