// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"context"
	"errors"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/azzzooiho/hearthkeep/internal/controller/instances"
	"github.com/azzzooiho/hearthkeep/internal/controller/rbac"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/say"
)

// SeasonDetail is a season with what is left of its world.
type SeasonDetail struct {
	Number      int        `json:"number"`
	Name        string     `json:"name,omitempty"`
	StartedAt   time.Time  `json:"startedAt"`
	EndedAt     *time.Time `json:"endedAt,omitempty" doc:"Missing for the current season"`
	ArchiveSize int64      `json:"archiveSize,omitempty" doc:"Size of the file with its world; missing when there is none"`
	Players     int        `json:"players" doc:"Players with numbers"`
	Winner      string     `json:"winner,omitempty" doc:"Who played the longest"`
}

// SeasonsView is a server's seasons.
type SeasonsView struct {
	Seasons []SeasonDetail `json:"seasons" doc:"The current one first"`
	Step    string         `json:"step,omitempty" enum:"stopping,packing,checking,moving,finishing" doc:"Where a change to a new season is; missing when there is none"`
}

// SeasonCarry is what a new season keeps.
type SeasonCarry struct {
	Plugins     bool `json:"plugins" doc:"Plugins or mods, and data packs"`
	Settings    bool `json:"settings"`
	Gamerules   bool `json:"gamerules"`
	Whitelist   bool `json:"whitelist"`
	Inventories bool `json:"inventories" doc:"What players carry, their ender chests and experience"`
	Stats       bool `json:"stats" doc:"The game's own counters and advancements"`
	PluginData  bool `json:"pluginData" doc:"What plugins saved, such as homes and claims"`
}

// SeasonItem is a file or folder that a new season takes away.
type SeasonItem struct {
	Path  string `json:"path"`
	Kind  string `json:"kind" enum:"world,plugins,pluginData,whitelist,map" doc:"The map is not archived, because it can be drawn again"`
	Bytes int64  `json:"bytes"`
}

// SeasonPreview says what starting a new season would do.
type SeasonPreview struct {
	World       string       `json:"world"`
	Items       []SeasonItem `json:"items"`
	Bytes       int64        `json:"bytes" doc:"The most space the archive can need"`
	FreeBytes   int64        `json:"freeBytes"`
	KeepPlugins string       `json:"keepPlugins,omitempty" enum:"modpack,bedrock" doc:"Why the plugins have to stay"`
}

type seasonPath struct {
	ID     string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$" doc:"Instance ID"`
	Season int    `path:"season" minimum:"1"`
}

type seasonsOutput struct{ Body SeasonsView }

func (s *Server) seasonsView(ctx context.Context, id string) (*seasonsOutput, error) {
	inst, err := s.d.Instances.Get(ctx, id)
	if err != nil {
		return nil, s.instErr(err)
	}
	t, err := s.d.Instances.Template(inst)
	if err != nil {
		return nil, s.instErr(err)
	}
	if !instances.HasSeasons(t) {
		return nil, problem(http.StatusNotFound, say.New("this game has no seasons"))
	}
	all, err := s.d.Store.Seasons(ctx, id)
	if err != nil {
		return nil, err
	}
	out := &seasonsOutput{Body: SeasonsView{Seasons: []SeasonDetail{}}}
	hidden, err := s.d.Store.HiddenPlayers(ctx, id)
	if err != nil {
		return nil, err
	}
	for _, x := range all {
		v := SeasonDetail{Number: x.Number, Name: x.Name, StartedAt: x.StartedAt, EndedAt: x.EndedAt, ArchiveSize: x.ArchiveSize}
		players, err := s.d.Store.PlayerStats(ctx, id, x.Number, x.World)
		if err != nil {
			return nil, err
		}
		v.Players = len(players)
		if top := (seasonStats{players: players, hidden: hidden}).rank(statBoards[0].value); len(top) > 0 {
			v.Winner = top[0].Name
		}
		out.Body.Seasons = append(out.Body.Seasons, v)
	}
	out.Body.Step, err = s.d.Instances.SeasonStep(ctx, id)
	return out, err
}

func (s *Server) seasonErr(err error) error {
	if errors.Is(err, store.ErrNotFound) {
		return huma.Error404NotFound("This season does not exist.")
	}
	return s.instErr(err)
}

func (s *Server) registerSeasons(api huma.API) {
	reg := func(op huma.Operation) huma.Operation {
		op.Security, op.Tags = sessionSecurity, []string{"Seasons"}
		op.Errors = []int{401, 403, 404, 409, 422}
		return op
	}
	m := s.d.Instances

	huma.Register(api, reg(huma.Operation{
		OperationID: "getSeasons", Method: http.MethodGet, Path: "/instances/{id}/seasons", Summary: "A server's seasons",
	}), func(ctx context.Context, in *idPath) (*seasonsOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.View); err != nil {
			return nil, err
		}
		return s.seasonsView(ctx, in.ID)
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "previewSeason", Method: http.MethodPost, Path: "/instances/{id}/seasons/preview",
		Summary: "What starting a new season would take away", Description: "Changes nothing.",
	}), func(ctx context.Context, in *struct {
		ID   string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$" doc:"Instance ID"`
		Body SeasonCarry
	}) (*struct{ Body SeasonPreview }, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.Seasons); err != nil {
			return nil, err
		}
		p, err := m.PreviewSeason(ctx, in.ID, instances.SeasonCarry(in.Body))
		if err != nil {
			return nil, s.instErr(err)
		}
		v := SeasonPreview{World: p.World, Items: []SeasonItem{}, Bytes: p.Bytes, FreeBytes: p.FreeBytes}
		for _, i := range p.Items {
			v.Items = append(v.Items, SeasonItem(i))
		}
		switch {
		case p.Modpack:
			v.KeepPlugins = "modpack"
		case p.Bridge:
			v.KeepPlugins = "bedrock"
		}
		return &struct{ Body SeasonPreview }{v}, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "startSeason", Method: http.MethodPost, Path: "/instances/{id}/seasons", DefaultStatus: http.StatusAccepted,
		Summary: "End the season and start a new one with a fresh world",
		Description: "Stops the server, packs the old world into one file and checks that file against the world. Only then is the old world removed. " +
			"When anything fails, the old world stays as it was. A server that was running starts again.",
	}), func(ctx context.Context, in *struct {
		ID   string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$" doc:"Instance ID"`
		Body struct {
			Name    string      `json:"name" minLength:"1" maxLength:"60" doc:"The finished season's name"`
			Seed    string      `json:"seed,omitempty" maxLength:"100" doc:"The new world's seed; empty for a random one"`
			Carry   SeasonCarry `json:"carry"`
			Confirm string      `json:"confirm" maxLength:"100" doc:"The server's name, to confirm"`
		}
	}) (*seasonsOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.Seasons); err != nil {
			return nil, err
		}
		if _, err := m.StartSeason(ctx, in.ID, instances.SeasonRequest{
			Name: in.Body.Name, Seed: in.Body.Seed, Carry: instances.SeasonCarry(in.Body.Carry), Confirm: in.Body.Confirm,
		}); err != nil {
			return nil, s.instErr(err)
		}
		s.audit(ctx, "season.start", "instance:"+in.ID, map[string]any{"name": in.Body.Name, "carry": in.Body.Carry})
		return s.seasonsView(ctx, in.ID)
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "renameSeason", Method: http.MethodPut, Path: "/instances/{id}/seasons/{season}", Summary: "Rename a season",
	}), func(ctx context.Context, in *struct {
		ID     string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$" doc:"Instance ID"`
		Season int    `path:"season" minimum:"1"`
		Body   struct {
			Name string `json:"name" minLength:"1" maxLength:"60"`
		}
	}) (*seasonsOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.Seasons); err != nil {
			return nil, err
		}
		if err := m.RenameSeason(ctx, in.ID, in.Season, in.Body.Name); err != nil {
			return nil, s.seasonErr(err)
		}
		s.audit(ctx, "season.rename", "instance:"+in.ID, map[string]any{"season": in.Season, "name": in.Body.Name})
		return s.seasonsView(ctx, in.ID)
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "downloadSeason", Method: http.MethodGet, Path: "/instances/{id}/seasons/{season}/archive",
		Summary:   "Download a finished season's world (.zip)",
		Responses: map[string]*huma.Response{"200": {Description: "The file", Content: map[string]*huma.MediaType{"application/zip": {}}}},
	}), func(ctx context.Context, in *seasonPath) (*huma.StreamResponse, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.Seasons); err != nil {
			return nil, err
		}
		inst, err := m.Get(ctx, in.ID)
		if err != nil {
			return nil, s.instErr(err)
		}
		x, size, fetch, err := m.OpenSeasonArchive(ctx, in.ID, in.Season)
		if err != nil {
			return nil, s.seasonErr(err)
		}
		s.audit(ctx, "season.download", "instance:"+in.ID, map[string]any{"season": in.Season})
		name := safeFileName(inst.Name+" "+x.Name) + ".zip"
		return &huma.StreamResponse{Body: func(hc huma.Context) {
			hc.SetHeader("Content-Type", "application/zip")
			hc.SetHeader("Content-Length", strconv.FormatInt(size, 10))
			hc.SetHeader("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
			hc.SetHeader("X-Content-Type-Options", "nosniff")
			if err := fetch(hc.Context(), hc.BodyWriter()); err != nil {
				s.d.Log.Warn("season download failed", "instance", in.ID, "season", in.Season, "err", err)
			}
		}}, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "deleteSeasonArchive", Method: http.MethodDelete, Path: "/instances/{id}/seasons/{season}/archive",
		Summary: "Delete a finished season's world", Description: "Its dates, leaderboards and memories stay.",
	}), func(ctx context.Context, in *seasonPath) (*seasonsOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.Seasons); err != nil {
			return nil, err
		}
		all, err := s.d.Store.Seasons(ctx, in.ID)
		if err != nil {
			return nil, err
		}
		if err := m.DeleteSeasonArchive(ctx, in.ID, in.Season); err != nil {
			return nil, s.seasonErr(err)
		}
		i := slices.IndexFunc(all, func(x store.Season) bool { return x.Number == in.Season })
		s.audit(ctx, "season.archive_delete", "instance:"+in.ID, map[string]any{"season": in.Season, "name": all[i].Name})
		return s.seasonsView(ctx, in.ID)
	})
}
