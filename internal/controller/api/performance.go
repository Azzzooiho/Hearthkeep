// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"context"
	"mime"
	"net/http"
	"path"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/azzzooiho/hearthkeep/internal/controller/instances"
	"github.com/azzzooiho/hearthkeep/internal/controller/lag"
	"github.com/azzzooiho/hearthkeep/internal/controller/rbac"
	"github.com/azzzooiho/hearthkeep/internal/say"
)

// ToolView is a helper plugin and whether it can be used now.
type ToolView struct {
	ID        string `json:"id" enum:"spark,chunky,bluemap"`
	Name      string `json:"name"`
	Supported bool   `json:"supported" doc:"False for server types that cannot have it"`
	TooOld    bool   `json:"tooOld" doc:"Not supported because of the Minecraft version"`
	Installed bool   `json:"installed"`
	Restart   bool   `json:"restart" doc:"The server has to restart before it is used"`
}

func toolView(t instances.ToolStatus) ToolView {
	return ToolView{ID: t.Tool.ID, Name: t.Tool.Name, Supported: t.Supported, TooOld: t.TooOld, Installed: t.Installed, Restart: t.Restart}
}

type toolOutput struct{ Body ToolView }

// LagView is the last answer to "why is it lagging?".
type LagView struct {
	Tool   ToolView    `json:"tool"`
	Until  *time.Time  `json:"until,omitempty" doc:"A check is running and has seen enough then"`
	Error  *Reason     `json:"error,omitempty" doc:"Why the last check failed"`
	At     *time.Time  `json:"at,omitempty"`
	Report *lag.Report `json:"report,omitempty"`
}

// Reason is a text the panel gives later, with a code like Problem's.
type Reason struct {
	Detail string   `json:"detail"`
	Code   string   `json:"code,omitempty"`
	Values []string `json:"values,omitempty"`
}

type lagOutput struct{ Body LagView }

// PregenView is the job of making the world in advance.
type PregenView struct {
	Tool      ToolView       `json:"tool"`
	FreeBytes int64          `json:"freeBytes" doc:"Disk space the job may use"`
	Job       *PregenJobView `json:"job,omitempty"`
}

// PregenJobView is one job.
type PregenJobView struct {
	State     string `json:"state" enum:"measuring,measured,running,paused,done,cancelled"`
	Waiting   bool   `json:"waiting" doc:"On hold: people play, or the server is off"`
	Problem   string `json:"problem,omitempty" enum:"disk"`
	Dimension string `json:"dimension"`
	X         int    `json:"x"`
	Z         int    `json:"z"`
	Radius    int    `json:"radius"`
	Shape     string `json:"shape"`
	Chunks    int64  `json:"chunks"`
	Total     int64  `json:"total"`
	NeedBytes int64  `json:"needBytes" doc:"Disk space it still needs, about"`
	Seconds   int64  `json:"seconds" doc:"How long it still takes, about"`
	Measured  bool   `json:"measured" doc:"The size was measured on this server and is not a typical one"`
}

type pregenOutput struct{ Body PregenView }

type pregenInput struct {
	ID   string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$" doc:"Instance ID"`
	Body struct {
		Dimension string `json:"dimension" enum:"overworld,the_nether,the_end"`
		X         int    `json:"x" minimum:"-29000000" maximum:"29000000"`
		Z         int    `json:"z" minimum:"-29000000" maximum:"29000000"`
		Radius    int    `json:"radius" minimum:"100" maximum:"50000" doc:"In blocks"`
		Shape     string `json:"shape" enum:"square,circle"`
	}
}

func (s *Server) lagNow(ctx context.Context, id string) (*lagOutput, error) {
	st, err := s.d.Instances.Lag(ctx, id)
	if err != nil {
		return nil, s.instErr(err)
	}
	out := &lagOutput{Body: LagView{Tool: toolView(st.Tool), Until: st.Until, Report: st.Report}}
	if st.Error != nil {
		out.Body.Error = &Reason{Detail: plain(st.Error)}
		if e, ok := say.Find(st.Error); ok {
			out.Body.Error.Code, out.Body.Error.Values = e.Code, e.Values
		}
	}
	if st.Report != nil {
		out.Body.At = &st.At
	}
	return out, nil
}

func (s *Server) pregenNow(ctx context.Context, id string) (*pregenOutput, error) {
	st, err := s.d.Instances.Pregen(ctx, id)
	if err != nil {
		return nil, s.instErr(err)
	}
	out := &pregenOutput{Body: PregenView{Tool: toolView(st.Tool), FreeBytes: st.FreeBytes}}
	if j := st.Job; j != nil {
		out.Body.Job = &PregenJobView{
			State: j.State, Waiting: st.Waiting, Problem: j.Problem, Dimension: j.Dimension, X: j.X, Z: j.Z, Radius: j.Radius, Shape: j.Shape,
			Chunks: j.Chunks, Total: j.Total, NeedBytes: instances.PregenBytes(*j), Seconds: int64(instances.PregenTime(*j).Seconds()), Measured: j.Measured,
		}
	}
	return out, nil
}

func (s *Server) registerPerformance(api huma.API) {
	tags := []string{"Instances"}
	op := func(id, method, p, summary string, more ...string) huma.Operation {
		o := huma.Operation{OperationID: id, Method: method, Path: "/instances/{id}" + p, Tags: tags, Security: sessionSecurity, Summary: summary, Errors: []int{401, 403, 404, 409, 422, 502}}
		if len(more) > 0 {
			o.Description = more[0]
		}
		return o
	}
	m := s.d.Instances

	huma.Register(api, op("addTool", http.MethodPost, "/tools/{tool}", "Install a helper plugin (spark or Chunky)", "It is downloaded from Modrinth. A running server uses it after a restart."),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$" doc:"Instance ID"`
			Tool string `path:"tool" enum:"spark,chunky"`
		}) (*toolOutput, error) {
			cur, _, err := s.authorize(ctx, in.ID, rbac.Performance)
			if err != nil {
				return nil, err
			}
			st, err := m.AddTool(ctx, in.ID, in.Tool, cur.User.Username)
			if err != nil {
				return nil, s.modErr(err)
			}
			s.audit(ctx, "performance.tool", "instance:"+in.ID, map[string]any{"name": st.Tool.Name})
			return &toolOutput{Body: toolView(st)}, nil
		})

	huma.Register(api, op("getLag", http.MethodGet, "/lag", "The last answer to why a server lags"),
		func(ctx context.Context, in *idPath) (*lagOutput, error) {
			if _, _, err := s.authorize(ctx, in.ID, rbac.Performance); err != nil {
				return nil, err
			}
			return s.lagNow(ctx, in.ID)
		})
	huma.Register(api, op("checkLag", http.MethodPost, "/lag", "Find out why a server lags", "Watches the server for half a minute with spark. Nothing leaves this machine. Read the answer with getLag."),
		func(ctx context.Context, in *idPath) (*lagOutput, error) {
			if _, _, err := s.authorize(ctx, in.ID, rbac.Performance); err != nil {
				return nil, err
			}
			if err := m.CheckLag(ctx, in.ID); err != nil {
				return nil, s.instErr(err)
			}
			s.audit(ctx, "performance.check", "instance:"+in.ID, nil)
			return s.lagNow(ctx, in.ID)
		})
	raw := op("downloadLagProfile", http.MethodGet, "/lag/profile", "Download the raw report of the last check")
	raw.Responses = map[string]*huma.Response{"200": {Description: "The file", Content: map[string]*huma.MediaType{"application/octet-stream": {}}}}
	huma.Register(api, raw, func(ctx context.Context, in *idPath) (*huma.StreamResponse, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.Performance); err != nil {
			return nil, err
		}
		file, err := m.LagFile(ctx, in.ID)
		if err == nil {
			_, err = m.StatFile(ctx, in.ID, file)
		}
		if err != nil {
			return nil, s.instErr(err)
		}
		return &huma.StreamResponse{Body: func(hc huma.Context) {
			hc.SetHeader("Content-Type", "application/octet-stream")
			hc.SetHeader("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": path.Base(file)}))
			if err := m.Download(hc.Context(), in.ID, file, hc.BodyWriter()); err != nil {
				s.d.Log.Warn("download failed", "instance", in.ID, "path", file, "err", err)
			}
		}}, nil
	})

	huma.Register(api, op("getPregen", http.MethodGet, "/pregen", "The job of making the world in advance"),
		func(ctx context.Context, in *idPath) (*pregenOutput, error) {
			if _, _, err := s.authorize(ctx, in.ID, rbac.Performance); err != nil {
				return nil, err
			}
			return s.pregenNow(ctx, in.ID)
		})
	huma.Register(api, op("measurePregen", http.MethodPost, "/pregen", "Choose an area to make in advance and measure what it takes",
		"Works for half a minute to see how fast this machine is, then waits for the action start."),
		func(ctx context.Context, in *pregenInput) (*pregenOutput, error) {
			if _, _, err := s.authorize(ctx, in.ID, rbac.Performance); err != nil {
				return nil, err
			}
			b := in.Body
			if err := m.MeasurePregen(ctx, in.ID, instances.PregenArea{Dimension: b.Dimension, X: b.X, Z: b.Z, Radius: b.Radius, Shape: b.Shape}); err != nil {
				return nil, s.instErr(err)
			}
			return s.pregenNow(ctx, in.ID)
		})
	huma.Register(api, op("controlPregen", http.MethodPost, "/pregen/{action}", "Start, pause or cancel the job", "Start also goes on with a paused job. What was made stays when a job is cancelled."),
		func(ctx context.Context, in *struct {
			ID     string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$" doc:"Instance ID"`
			Action string `path:"action" enum:"start,pause,cancel"`
		}) (*pregenOutput, error) {
			if _, _, err := s.authorize(ctx, in.ID, rbac.Performance); err != nil {
				return nil, err
			}
			do := map[string]func(context.Context, string) error{"start": m.StartPregen, "pause": m.PausePregen, "cancel": m.CancelPregen}[in.Action]
			if err := do(ctx, in.ID); err != nil {
				return nil, s.instErr(err)
			}
			s.audit(ctx, "pregen."+in.Action, "instance:"+in.ID, nil)
			return s.pregenNow(ctx, in.ID)
		})
}
