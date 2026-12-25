// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/azzzooiho/hearthkeep/internal/controller/updates"
	"github.com/azzzooiho/hearthkeep/internal/say"
	"github.com/azzzooiho/hearthkeep/internal/version"
)

// UpdateBody describes the running version, the newest release and the
// last update.
type UpdateBody struct {
	Current     string     `json:"current" doc:"Version of this panel."`
	Enabled     bool       `json:"enabled" doc:"False when the daily check is off in the configuration."`
	Latest      string     `json:"latest,omitempty" doc:"Newest published release, once checked."`
	LatestBeta  bool       `json:"latestBeta" doc:"The newest release is a test version."`
	Available   bool       `json:"available" doc:"A newer release than this panel exists."`
	URL         string     `json:"url,omitempty" doc:"Release page."`
	Notes       string     `json:"notes,omitempty" doc:"Release notes (Markdown)."`
	PublishedAt *time.Time `json:"publishedAt,omitempty"`
	CheckedAt   *time.Time `json:"checkedAt,omitempty"`
	Error       string     `json:"error,omitempty" doc:"Why the last check failed."`
	CanInstall  bool       `json:"canInstall" doc:"The panel can install updates itself."`
	Reason      string     `json:"reason,omitempty" doc:"Why it cannot."`
	Beta        bool       `json:"beta" doc:"Test releases are offered too."`
	Auto        bool       `json:"auto" doc:"New releases are installed at 4 AM."`
	Progress    *Progress  `json:"progress,omitempty" doc:"The running or the last update."`
}

// Progress is an update in progress or its result.
type Progress struct {
	Phase      string     `json:"phase" enum:"downloading,queued,installing,checking,rolling-back,done,rolled-back,failed"`
	From       string     `json:"from,omitempty"`
	To         string     `json:"to"`
	Error      string     `json:"error,omitempty" doc:"What went wrong, in plain words."`
	Log        string     `json:"log,omitempty" doc:"End of the new version's log when it did not start."`
	StartedAt  time.Time  `json:"startedAt"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
}

type updateOutput struct {
	Body UpdateBody
}

type updateInstallInput struct {
	Body struct {
		Version string `json:"version" maxLength:"64" doc:"The version shown to the admin; it must still be the newest."`
	}
}

type updatePrefsInput struct {
	Body struct {
		Beta bool `json:"beta"`
		Auto bool `json:"auto"`
	}
}

// StatusBody is the public panel status.
type StatusBody struct {
	SetupRequired bool `json:"setupRequired" doc:"True until the first admin account has been created."`
	Container     bool `json:"container" doc:"The panel runs in a Docker container, not as a Debian package."`
}

type statusOutput struct {
	Body StatusBody
}

func (s *Server) registerSystem(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "getStatus",
		Method:      http.MethodGet,
		Path:        "/status",
		Summary:     "Public panel status",
		Description: "Unauthenticated. Tells the UI whether to show the first-run setup wizard.",
		Tags:        []string{"System"},
	}, func(ctx context.Context, _ *struct{}) (*statusOutput, error) {
		n, err := s.d.Store.CountUsers(ctx)
		if err != nil {
			return nil, err
		}
		return &statusOutput{Body: StatusBody{SetupRequired: n == 0, Container: s.d.Container}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getUpdate",
		Method:      http.MethodGet,
		Path:        "/system/update",
		Summary:     "Panel version and updates",
		Description: "Admins only. Returns the last answer from GitHub (asked once a day) and the progress of a running update.",
		Tags:        []string{"System"},
	}, func(ctx context.Context, _ *struct{}) (*updateOutput, error) {
		if _, err := requireAdmin(ctx); err != nil {
			return nil, err
		}
		return s.updateView(ctx), nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "checkUpdate",
		Method:      http.MethodPost,
		Path:        "/system/update/check",
		Summary:     "Check for updates now",
		Description: "Admins only.",
		Tags:        []string{"System"},
	}, func(ctx context.Context, _ *struct{}) (*updateOutput, error) {
		if _, err := requireAdmin(ctx); err != nil {
			return nil, err
		}
		if s.d.Updates != nil {
			_ = s.d.Updates.Check(ctx) // the view carries the error
		}
		return s.updateView(ctx), nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "setUpdatePreferences",
		Method:      http.MethodPut,
		Path:        "/system/update/preferences",
		Summary:     "Choose the update channel and automatic updates",
		Description: "Admins only.",
		Tags:        []string{"System"},
	}, func(ctx context.Context, in *updatePrefsInput) (*updateOutput, error) {
		if _, err := requireAdmin(ctx); err != nil {
			return nil, err
		}
		if s.d.Updates == nil {
			return nil, huma.Error409Conflict("Updates are not available here.")
		}
		old := s.d.Updates.Prefs(ctx)
		if err := s.d.Updates.SetPrefs(ctx, updates.Prefs{Beta: in.Body.Beta, Auto: in.Body.Auto}); err != nil {
			return nil, err
		}
		s.audit(ctx, "system.update_preferences", "", map[string]any{"beta": in.Body.Beta, "auto": in.Body.Auto})
		if old.Beta != in.Body.Beta {
			_ = s.d.Updates.Check(ctx)
		}
		return s.updateView(ctx), nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "installUpdate",
		Method:        http.MethodPost,
		Path:          "/system/update/install",
		Summary:       "Install the newest release",
		Description:   "Admins only. Returns at once; follow the progress with getUpdate. The panel restarts on the way, game servers keep running.",
		Tags:          []string{"System"},
		DefaultStatus: http.StatusAccepted,
	}, func(ctx context.Context, in *updateInstallInput) (*updateOutput, error) {
		if _, err := requireAdmin(ctx); err != nil {
			return nil, err
		}
		if s.d.Updates == nil {
			return nil, huma.Error409Conflict("Updates are not available here.")
		}
		if err := s.d.Updates.Install(ctx, in.Body.Version); err != nil {
			return nil, problem(409, say.Errorf("The update was not started: %w.", err))
		}
		s.audit(ctx, "system.update_started", "", map[string]any{"from": version.Version, "to": in.Body.Version})
		return s.updateView(ctx), nil
	})
}

func (s *Server) updateView(ctx context.Context) *updateOutput {
	b := UpdateBody{Current: version.Version}
	u := s.d.Updates
	if u == nil {
		b.Reason = "Updates are not available here."
		return &updateOutput{Body: b}
	}
	i, p := u.Info(), u.Prefs(ctx)
	b.Current, b.Enabled = i.Current, s.d.UpdateCheck
	b.Latest, b.LatestBeta, b.Available, b.URL, b.Notes, b.Error = i.Latest, i.Beta, i.Available, i.URL, i.Notes, i.Err
	b.Beta, b.Auto = p.Beta, p.Auto
	if !i.CheckedAt.IsZero() {
		b.CheckedAt = &i.CheckedAt
	}
	if !i.Published.IsZero() {
		b.PublishedAt = &i.Published
	}
	st, reason := u.State(ctx)
	b.CanInstall, b.Reason = reason == "", reason
	if st.To != "" {
		b.Progress = &Progress{Phase: st.Phase, From: st.From, To: st.To, Error: st.Error, Log: st.Log, StartedAt: st.StartedAt}
		if !st.FinishedAt.IsZero() {
			b.Progress.FinishedAt = &st.FinishedAt
		}
	}
	return &updateOutput{Body: b}
}
