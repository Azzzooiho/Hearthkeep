// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/azzzooiho/hearthkeep/internal/controller/instances"
	"github.com/azzzooiho/hearthkeep/internal/controller/rbac"
)

// EntryView is one car on an Assetto Corsa grid.
type EntryView struct {
	Model         string            `json:"model" doc:"Car folder name"`
	Skin          string            `json:"skin" required:"false" doc:"Skin folder name; empty for any"`
	DriverName    string            `json:"driverName" required:"false"`
	Team          string            `json:"team" required:"false"`
	GUID          string            `json:"guid" required:"false" doc:"Steam ID that has this car booked; empty for anyone"`
	Ballast       int               `json:"ballast" required:"false" minimum:"0" maximum:"1000" doc:"kg"`
	Restrictor    int               `json:"restrictor" required:"false" minimum:"0" maximum:"100" doc:"%"`
	SpectatorMode bool              `json:"spectatorMode" required:"false"`
	Number        int               `json:"number,omitempty" required:"false" minimum:"0" maximum:"998" doc:"Race number (Assetto Corsa Competizione)"`
	Extra         map[string]string `json:"extra,omitempty" doc:"Other keys of the [CAR_n] section, kept as they are (e.g. AssettoServer's AI)"`
}

type entryListOutput struct {
	Body struct {
		Entries []EntryView `json:"entries" nullable:"false"`
	}
}

type entryListInput struct {
	ID   string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$"`
	Body struct {
		Entries []EntryView `json:"entries" minItems:"1" maxItems:"200"`
	}
}

// CarView is a car folder.
type CarView struct {
	ID    string   `json:"id"`
	Name  string   `json:"name" doc:"From ui_car.json; empty when unknown"`
	Skins []string `json:"skins" nullable:"false"`
}

// TrackView is a track folder.
type TrackView struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Layouts []string `json:"layouts" nullable:"false" doc:"Layout folders; \"\" for the track's only layout"`
}

type contentOutput struct {
	Body struct {
		Cars   []CarView   `json:"cars" nullable:"false"`
		Tracks []TrackView `json:"tracks" nullable:"false"`
	}
}

type installContentInput struct {
	ID   string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$"`
	Body struct {
		Path string `json:"path" minLength:"1" maxLength:"4096" doc:"An uploaded .zip, .tar or .tar.gz with car and track folders; removed afterwards"`
	}
}

type installContentOutput struct {
	Body struct {
		Cars   []string `json:"cars" nullable:"false"`
		Tracks []string `json:"tracks" nullable:"false"`
	}
}

func (s *Server) registerRacing(api huma.API) {
	reg := func(op huma.Operation) huma.Operation {
		op.Security = sessionSecurity
		op.Tags = []string{"Racing"}
		return op
	}
	m := func() *instances.Manager { return s.d.Instances }
	entries := func(list []instances.Entry) *entryListOutput {
		out := &entryListOutput{}
		out.Body.Entries = make([]EntryView, len(list))
		for i, e := range list {
			out.Body.Entries[i] = EntryView{Model: e.Model, Skin: e.Skin, DriverName: e.DriverName, Team: e.Team, GUID: e.GUID,
				Ballast: e.Ballast, Restrictor: e.Restrictor, SpectatorMode: e.SpectatorMode, Extra: e.Extra}
		}
		return out
	}

	huma.Register(api, reg(huma.Operation{
		OperationID: "getEntryList", Method: http.MethodGet, Path: "/instances/{id}/entry-list",
		Summary: "The grid of cars (Assetto Corsa)", Errors: []int{401, 403, 404, 422, 502},
	}), func(ctx context.Context, in *idPath) (*entryListOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.View); err != nil {
			return nil, err
		}
		list, err := m().EntryList(ctx, in.ID)
		if err != nil {
			return nil, s.instErr(err)
		}
		return entries(list), nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "setEntryList", Method: http.MethodPut, Path: "/instances/{id}/entry-list",
		Summary:     "Replace the grid of cars",
		Description: "Also sets the server's car list and player limit. Restart the server to use it.",
		Errors:      []int{401, 403, 404, 422, 502},
	}), func(ctx context.Context, in *entryListInput) (*entryListOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.Settings); err != nil {
			return nil, err
		}
		list := make([]instances.Entry, len(in.Body.Entries))
		for i, e := range in.Body.Entries {
			list[i] = instances.Entry{Model: e.Model, Skin: e.Skin, DriverName: e.DriverName, Team: e.Team, GUID: e.GUID,
				Ballast: e.Ballast, Restrictor: e.Restrictor, SpectatorMode: e.SpectatorMode, Extra: e.Extra}
		}
		if err := m().SetEntryList(ctx, in.ID, list); err != nil {
			return nil, s.instErr(err)
		}
		s.audit(ctx, "instance.entry_list", "instance:"+in.ID, map[string]any{"cars": len(list)})
		return entries(list), nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "listContent", Method: http.MethodGet, Path: "/instances/{id}/content",
		Summary: "Cars and tracks on the server", Errors: []int{401, 403, 404, 422, 502},
	}), func(ctx context.Context, in *idPath) (*contentOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.View); err != nil {
			return nil, err
		}
		c, err := m().Content(ctx, in.ID)
		if err != nil {
			return nil, s.instErr(err)
		}
		out := &contentOutput{}
		out.Body.Cars = []CarView{}
		out.Body.Tracks = []TrackView{}
		for _, car := range c.Cars {
			out.Body.Cars = append(out.Body.Cars, CarView{ID: car.ID, Name: car.Name, Skins: car.Skins})
		}
		for _, t := range c.Tracks {
			out.Body.Tracks = append(out.Body.Tracks, TrackView{ID: t.ID, Name: t.Name, Layouts: t.Layouts})
		}
		return out, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "installContent", Method: http.MethodPost, Path: "/instances/{id}/content",
		Summary:     "Add the cars and tracks in an uploaded archive",
		Description: "Upload the archive with the file manager first. Cars and tracks with the same folder name are replaced.",
		Errors:      []int{401, 403, 404, 409, 422, 502},
	}), func(ctx context.Context, in *installContentInput) (*installContentOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.FilesWrite); err != nil {
			return nil, err
		}
		cars, tracks, err := m().InstallContent(ctx, in.ID, in.Body.Path)
		if err != nil {
			return nil, s.instErr(err)
		}
		out := &installContentOutput{}
		out.Body.Cars, out.Body.Tracks = append([]string{}, cars...), append([]string{}, tracks...)
		s.audit(ctx, "instance.content.install", "instance:"+in.ID, map[string]any{"cars": cars, "tracks": tracks})
		return out, nil
	})
}
