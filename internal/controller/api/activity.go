// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/azzzooiho/hearthkeep/internal/controller/rbac"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
)

// feedAction says who sees an action in the activity feed, and which of its
// details. Anything not listed here (addresses, console commands, error
// texts, sign-ins) stays in the audit log, which only administrators read.
type feedAction struct {
	perm    rbac.Perm
	details []string
}

// adminOnly is no real permission, so only administrators pass it.
const adminOnly rbac.Perm = ""

var feedActions = map[string]feedAction{
	"instance.create":            {rbac.View, nil},
	"instance.clone":             {rbac.View, nil},
	"instance.delete":            {adminOnly, []string{"name"}},
	"instance.start":             {rbac.View, nil},
	"instance.stop":              {rbac.View, nil},
	"instance.restart":           {rbac.View, nil},
	"instance.kill":              {rbac.View, nil},
	"instance.install":           {rbac.View, nil},
	"instance.version":           {rbac.View, []string{"from", "to"}},
	"instance.crashed":           {rbac.View, []string{"oom_killed"}},
	"instance.crash_loop":        {rbac.View, []string{"crashes"}},
	"instance.auto_restart":      {rbac.View, nil},
	"instance.empty_stop":        {rbac.View, []string{"minutes", "sleep"}},
	"instance.wake":              {rbac.View, []string{"player"}},
	"instance.countdown":         {rbac.View, []string{"minutes"}},
	"instance.countdown_cancel":  {rbac.View, nil},
	"instance.countdown_restart": {rbac.View, []string{"run_by"}},
	"instance.maintenance":       {rbac.View, []string{"on"}},
	"instance.bridge":            {rbac.View, []string{"enabled"}},
	"instance.settings":          {rbac.Settings, nil},
	"instance.memory":            {rbac.View, []string{"from", "to", "undo"}},
	"instance.memory_kept":       {rbac.Memory, nil},
	"gamerules.change":           {rbac.View, []string{"rules"}},
	"crops.change":               {rbac.View, []string{"enabled"}},
	"performance.tool":           {rbac.Performance, []string{"name"}},
	"performance.check":          {rbac.Performance, nil},
	"pregen.start":               {rbac.View, nil},
	"pregen.pause":               {rbac.Performance, nil},
	"pregen.cancel":              {rbac.Performance, nil},
	"pregen.done":                {rbac.View, []string{"dimension", "radius"}},
	"map.settings":               {rbac.View, []string{"on"}},
	"map.delete":                 {rbac.Performance, nil},
	"race.weekend":               {rbac.View, []string{"track"}},
	"race.upload":                {rbac.View, nil},
	"race.correct":               {rbac.View, []string{"driver", "kind", "seconds"}},
	"race.correction_undo":       {rbac.View, []string{"driver"}},
	"race.delete":                {rbac.Racing, nil},
	"race.link":                  {rbac.Racing, []string{"driver"}},
	"season.start":               {rbac.View, []string{"name"}},
	"season.rename":              {rbac.View, []string{"name"}},
	"season.archive_delete":      {rbac.Seasons, []string{"name"}},
	"memory.create":              {rbac.View, []string{"title"}},
	"championship.create":        {rbac.View, []string{"name"}},
	"championship.change":        {rbac.Racing, []string{"name"}},
	"championship.delete":        {rbac.View, []string{"name"}},
	"instance.ports":             {rbac.Settings, nil},
	"player.kick":                {rbac.View, []string{"player"}},
	"player.ban":                 {rbac.View, []string{"player"}},
	"player.unban":               {rbac.View, []string{"player"}},
	"player.op":                  {rbac.View, []string{"player"}},
	"player.deop":                {rbac.View, []string{"player"}},
	"player.allow":               {rbac.View, []string{"player"}},
	"player.disallow":            {rbac.View, []string{"player"}},
	"player.approve":             {rbac.View, []string{"player"}},
	"player.decline":             {rbac.Friends, []string{"player"}},
	"player.hide":                {rbac.Friends, []string{"player", "hidden"}},
	"backup.create":              {rbac.Backups, nil},
	"backup.restore":             {rbac.Backups, nil},
	"backup.delete":              {rbac.Backups, nil},
	"backup.failed":              {rbac.Backups, nil},
	"backup.bring_back":          {rbac.View, nil},
	"schedule.run":               {rbac.Schedule, []string{"name", "task", "result"}},
	"file.write":                 {rbac.FilesRead, []string{"path"}},
	"file.upload":                {rbac.FilesRead, []string{"path"}},
	"file.restore":               {rbac.FilesRead, []string{"path"}},
	"file.delete":                {rbac.FilesRead, nil},
	"mod.install":                {rbac.FilesRead, []string{"name", "version"}},
	"instance.look":              {rbac.View, nil},
	"bundle.install":             {rbac.FilesRead, []string{"bundle"}},
	"bundle.remove":              {rbac.FilesRead, []string{"bundle"}},
	"mod.remove":                 {rbac.FilesRead, []string{"file"}},
	"mod.enable":                 {rbac.FilesRead, []string{"file", "enabled"}},
	"world.import":               {rbac.FilesRead, []string{"world"}},
}

// ActivityView is one line of the activity feed.
type ActivityView struct {
	ID         int64          `json:"id"`
	Time       time.Time      `json:"time"`
	Username   string         `json:"username" doc:"Who did it; empty for the panel itself"`
	Action     string         `json:"action" doc:"What happened, e.g. instance.restart"`
	InstanceID string         `json:"instanceId,omitempty" doc:"The server; empty when it was deleted"`
	Instance   string         `json:"instance" doc:"The server's name"`
	Details    map[string]any `json:"details"`
}

// feedScopes groups servers by what a user may see of them.
func feedScopes(set *rbac.Set, ids []string) []store.AuditScope {
	allowed := func(id string) []string {
		var out []string
		for a, f := range feedActions {
			if f.perm != adminOnly && set.Can(id, f.perm) {
				out = append(out, a)
			}
		}
		slices.Sort(out)
		return out
	}
	byActions := map[string]*store.AuditScope{}
	for _, id := range ids {
		if !set.Can(id, rbac.View) {
			continue
		}
		actions := allowed(id)
		key := strings.Join(actions, " ")
		if byActions[key] == nil {
			byActions[key] = &store.AuditScope{Actions: actions}
		}
		byActions[key].Targets = append(byActions[key].Targets, "instance:"+id)
	}
	out := make([]store.AuditScope, 0, len(byActions))
	for _, sc := range byActions {
		out = append(out, *sc)
	}
	return out
}

func (s *Server) registerActivity(api huma.API) {
	type activityOut struct {
		Body struct {
			Entries []ActivityView `json:"entries"`
			// Next pages backwards: pass it as before for older entries.
			Next int64 `json:"next,omitempty"`
		}
	}
	huma.Register(api, huma.Operation{
		OperationID: "listActivity", Method: http.MethodGet, Path: "/activity", Tags: []string{"Instances"}, Security: sessionSecurity,
		Summary: "What happened on the servers you can see",
		Description: "A short feed from the audit log, newest first. It shows only what your permissions on each server allow, " +
			"and never addresses, console commands or error texts.",
		Errors: []int{401, 404},
	}, func(ctx context.Context, in *struct {
		Instance string `query:"instance" maxLength:"40" doc:"Only this server"`
		Before   int64  `query:"before" minimum:"0"`
		Limit    int    `query:"limit" minimum:"1" maximum:"100" default:"20"`
	}) (*activityOut, error) {
		cur, err := requireUser(ctx)
		if err != nil {
			return nil, err
		}
		set, err := s.perms(ctx, cur)
		if err != nil {
			return nil, err
		}
		if in.Instance != "" {
			if _, _, err := s.authorize(ctx, in.Instance, rbac.View); err != nil {
				return nil, err
			}
		}
		all, err := s.d.Store.Instances(ctx)
		if err != nil {
			return nil, err
		}
		names := map[string]string{}
		var ids []string
		for _, i := range all {
			names[i.ID] = i.Name
			if in.Instance == "" || in.Instance == i.ID {
				ids = append(ids, i.ID)
			}
		}
		if in.Instance != "" && len(ids) == 0 {
			return nil, errNoInstance
		}
		scopes := feedScopes(set, ids)
		if cur.User.IsAdmin && in.Instance == "" {
			scopes = append(scopes, store.AuditScope{Actions: []string{"instance.delete"}})
		}
		es, err := s.d.Store.AuditIn(ctx, scopes, in.Before, in.Limit)
		if err != nil {
			return nil, err
		}
		out := &activityOut{}
		out.Body.Entries = make([]ActivityView, 0, len(es))
		for _, e := range es {
			id := strings.TrimPrefix(e.Target, "instance:")
			v := ActivityView{ID: e.ID, Time: e.TS, Username: e.Username, Action: e.Action, InstanceID: id, Instance: names[id], Details: map[string]any{}}
			if e.UserID == nil && e.Username == "system" {
				v.Username = ""
			}
			for _, k := range feedActions[e.Action].details {
				if d, ok := e.Details[k]; ok {
					v.Details[k] = d
				}
			}
			if v.Instance == "" {
				v.InstanceID = ""
				v.Instance, _ = e.Details["name"].(string)
			}
			out.Body.Entries = append(out.Body.Entries, v)
		}
		if len(es) == in.Limit {
			out.Body.Next = es[len(es)-1].ID
		}
		return out, nil
	})
}
