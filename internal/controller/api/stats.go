// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/azzzooiho/hearthkeep/internal/controller/rbac"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/mcstats"
)

// Units of the numbers on the boards.
const (
	unitCount    = "count"
	unitSeconds  = "seconds"
	unitDistance = "meters"
	unitHearts   = "hearts"
)

// statBoards are the leaderboards, in the order they are shown.
var statBoards = []struct {
	id, unit string
	fun      bool
	value    func(map[string]int64) int64
}{
	{"playtime", unitSeconds, false, func(c map[string]int64) int64 { return c[mcstats.PlayTime] / 20 }},
	{"advancements", unitCount, false, of(mcstats.Advancements)},
	{"mined", unitCount, false, of(mcstats.Mined)},
	{"mobs", unitCount, false, of(mcstats.MobKills)},
	{"distance", unitDistance, false, func(c map[string]int64) int64 { return c[mcstats.Distance] / 100 }},
	{"deaths", unitCount, false, of(mcstats.Deaths)},
	{"falls", unitCount, true, of("died:" + mcstats.DiedFalling)},
	{"swimmer", unitDistance, true, func(c map[string]int64) int64 { return c[mcstats.Swum] / 100 }},
	{"flyer", unitDistance, true, func(c map[string]int64) int64 { return c[mcstats.Flown] / 100 }},
	{"jumps", unitCount, true, of(mcstats.Jumps)},
	{"fish", unitCount, true, of(mcstats.Fish)},
	{"cake", unitCount, true, of(mcstats.Cake)},
	{"sleeper", unitCount, true, of(mcstats.Sleeps)},
	{"trader", unitCount, true, of(mcstats.Trades)},
	{"farmer", unitCount, true, of(mcstats.Bred)},
	{"punchbag", unitHearts, true, func(c map[string]int64) int64 { return c[mcstats.DamageTaken] / 20 }},
	{"lava", unitCount, true, of("died:" + mcstats.DiedLava)},
	{"drowned", unitCount, true, of("died:" + mcstats.DiedDrowning)},
	{"creepers", unitCount, true, of("died:" + mcstats.DiedCreeper)},
	{"void", unitCount, true, of("died:" + mcstats.DiedVoid)},
}

func of(key string) func(map[string]int64) int64 {
	return func(c map[string]int64) int64 { return c[key] }
}

// SeasonView is a season with its own leaderboards.
type SeasonView struct {
	Number    int        `json:"number"`
	Name      string     `json:"name,omitempty"`
	StartedAt time.Time  `json:"startedAt"`
	EndedAt   *time.Time `json:"endedAt,omitempty" doc:"Missing for the current season"`
}

// BoardEntry is one place on a board.
type BoardEntry struct {
	AccountID string `json:"accountId"`
	Name      string `json:"name"`
	Value     int64  `json:"value"`
}

// BoardView is one leaderboard.
type BoardView struct {
	ID      string       `json:"id" enum:"playtime,advancements,mined,mobs,distance,deaths,falls,swimmer,flyer,jumps,fish,cake,sleeper,trader,farmer,punchbag,lava,drowned,creepers,void"`
	Unit    string       `json:"unit" enum:"count,seconds,meters,hearts"`
	Fun     bool         `json:"fun" doc:"One of the silly ones"`
	Entries []BoardEntry `json:"entries" doc:"The best ten"`
}

// StatPlayer is a player who has numbers.
type StatPlayer struct {
	AccountID string `json:"accountId"`
	Name      string `json:"name"`
	Hidden    bool   `json:"hidden" doc:"Kept off the boards; only shown to those who can change that"`
}

// StatsView is a season's leaderboards.
type StatsView struct {
	Season    int          `json:"season"`
	Seasons   []SeasonView `json:"seasons"`
	Boards    []BoardView  `json:"boards" doc:"Without the ones nobody is on"`
	Players   []StatPlayer `json:"players"`
	UpdatedAt *time.Time   `json:"updatedAt,omitempty"`
}

// PlayerStat is a player's number and place on a board.
type PlayerStat struct {
	ID    string `json:"id"`
	Unit  string `json:"unit" enum:"count,seconds,meters,hearts"`
	Value int64  `json:"value"`
	Rank  int    `json:"rank,omitempty" doc:"1 is the best; missing for hidden players"`
}

// NamedCount is how often something was mined or killed.
type NamedCount struct {
	ID    string `json:"id" doc:"The game's own name, such as minecraft:stone"`
	Count int64  `json:"count"`
}

// PlayerStatsView is a player's own page.
type PlayerStatsView struct {
	AccountID string               `json:"accountId"`
	Name      string               `json:"name"`
	Hidden    bool                 `json:"hidden"`
	Season    int                  `json:"season"`
	Seasons   []SeasonView         `json:"seasons"`
	Stats     []PlayerStat         `json:"stats"`
	Blocks    []NamedCount         `json:"blocks" doc:"Mined most"`
	Mobs      []NamedCount         `json:"mobs" doc:"Killed most"`
	Firsts    map[string]time.Time `json:"firsts" doc:"When something was first done: diamond, nether, end, dragon, wither, elytra"`
	UpdatedAt time.Time            `json:"updatedAt"`
}

type seasonStats struct {
	season  int
	seasons []SeasonView
	players []store.PlayerStats
	hidden  map[string]bool
}

// seasonStats reads a season's numbers; 0 is the current season.
func (s *Server) seasonStats(ctx context.Context, id string, number int) (seasonStats, error) {
	var out seasonStats
	inst, err := s.d.Instances.Get(ctx, id)
	if err != nil {
		return out, s.instErr(err)
	}
	if !s.hasStats(inst) {
		return out, huma.Error404NotFound("This game does not keep numbers about its players.")
	}
	all, err := s.d.Store.Seasons(ctx, id)
	if err != nil {
		return out, err
	}
	if number == 0 {
		number = all[0].Number
	}
	i := slices.IndexFunc(all, func(x store.Season) bool { return x.Number == number })
	if i < 0 {
		return out, huma.Error404NotFound("This season does not exist.")
	}
	out.season = number
	for _, x := range all {
		out.seasons = append(out.seasons, SeasonView{Number: x.Number, Name: x.Name, StartedAt: x.StartedAt, EndedAt: x.EndedAt})
	}
	if out.players, err = s.d.Store.PlayerStats(ctx, id, number, all[i].World); err != nil {
		return out, err
	}
	deaths, err := s.d.Store.DeathCauses(ctx, id, number)
	if err != nil {
		return out, err
	}
	for _, p := range out.players {
		for cause, n := range deaths[p.Name] {
			p.Counts["died:"+cause] = n
		}
	}
	out.hidden, err = s.d.Store.HiddenPlayers(ctx, id)
	return out, err
}

// rank returns everyone with more than nothing, best first.
func (x seasonStats) rank(value func(map[string]int64) int64) []BoardEntry {
	out := []BoardEntry{}
	for _, p := range x.players {
		if v := value(p.Counts); v > 0 && !x.hidden[p.AccountID] {
			out = append(out, BoardEntry{AccountID: p.AccountID, Name: p.Name, Value: v})
		}
	}
	slices.SortStableFunc(out, func(a, b BoardEntry) int { return cmp.Compare(b.Value, a.Value) })
	return out
}

func topOf(counts map[string]int64, prefix string) []NamedCount {
	out := []NamedCount{}
	for k, n := range counts {
		if id, ok := strings.CutPrefix(k, prefix); ok {
			out = append(out, NamedCount{ID: id, Count: n})
		}
	}
	slices.SortFunc(out, func(a, b NamedCount) int {
		return cmp.Or(cmp.Compare(b.Count, a.Count), cmp.Compare(a.ID, b.ID))
	})
	return out
}

func (s *Server) registerStats(api huma.API) {
	reg := func(op huma.Operation) huma.Operation {
		op.Security, op.Tags = sessionSecurity, []string{"Leaderboards"}
		return op
	}

	huma.Register(api, reg(huma.Operation{
		OperationID: "getLeaderboards", Method: http.MethodGet, Path: "/instances/{id}/stats",
		Summary: "The leaderboards of a season", Errors: []int{401, 403, 404},
	}), func(ctx context.Context, in *struct {
		ID     string `path:"id"`
		Season int    `query:"season" minimum:"0" doc:"0 or missing for the current one"`
	}) (*struct{ Body StatsView }, error) {
		_, set, err := s.authorize(ctx, in.ID, rbac.View)
		if err != nil {
			return nil, err
		}
		x, err := s.seasonStats(ctx, in.ID, in.Season)
		if err != nil {
			return nil, err
		}
		v := StatsView{Season: x.season, Seasons: x.seasons, Boards: []BoardView{}, Players: []StatPlayer{}}
		for _, b := range statBoards {
			if l := x.rank(b.value); len(l) > 0 {
				v.Boards = append(v.Boards, BoardView{ID: b.id, Unit: b.unit, Fun: b.fun, Entries: l[:min(len(l), 10)]})
			}
		}
		for _, p := range x.players {
			if v.UpdatedAt == nil || p.UpdatedAt.After(*v.UpdatedAt) {
				v.UpdatedAt = &p.UpdatedAt
			}
			if h := x.hidden[p.AccountID]; !h || set.Can(in.ID, rbac.Friends) {
				v.Players = append(v.Players, StatPlayer{AccountID: p.AccountID, Name: p.Name, Hidden: h})
			}
		}
		return &struct{ Body StatsView }{v}, nil
	})

	type playerInput struct {
		ID      string `path:"id"`
		Account string `path:"account" pattern:"^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$"`
	}
	noPlayer := huma.Error404NotFound("There are no numbers about this player.")

	huma.Register(api, reg(huma.Operation{
		OperationID: "getPlayerStats", Method: http.MethodGet, Path: "/instances/{id}/stats/players/{account}",
		Summary: "One player's numbers", Errors: []int{401, 403, 404},
	}), func(ctx context.Context, in *struct {
		ID      string `path:"id"`
		Account string `path:"account" pattern:"^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$"`
		Season  int    `query:"season" minimum:"0" doc:"0 or missing for the current one"`
	}) (*struct{ Body PlayerStatsView }, error) {
		_, set, err := s.authorize(ctx, in.ID, rbac.View)
		if err != nil {
			return nil, err
		}
		x, err := s.seasonStats(ctx, in.ID, in.Season)
		if err != nil {
			return nil, err
		}
		i := slices.IndexFunc(x.players, func(p store.PlayerStats) bool { return p.AccountID == in.Account })
		if i < 0 || x.hidden[in.Account] && !set.Can(in.ID, rbac.Friends) {
			return nil, noPlayer
		}
		p := x.players[i]
		v := PlayerStatsView{AccountID: p.AccountID, Name: p.Name, Hidden: x.hidden[p.AccountID], Season: x.season, Seasons: x.seasons,
			Stats: []PlayerStat{}, Blocks: topOf(p.Counts, mcstats.BlockPrefix), Mobs: topOf(p.Counts, mcstats.MobPrefix),
			Firsts: map[string]time.Time{}, UpdatedAt: p.UpdatedAt}
		for _, b := range statBoards {
			st := PlayerStat{ID: b.id, Unit: b.unit, Value: b.value(p.Counts)}
			if st.Value == 0 {
				continue
			}
			if !v.Hidden { // equal numbers share a place
				st.Rank = 1 + slices.IndexFunc(x.rank(b.value), func(e BoardEntry) bool { return e.Value == st.Value })
			}
			v.Stats = append(v.Stats, st)
		}
		for k, at := range p.Firsts {
			v.Firsts[k] = time.Unix(at, 0)
		}
		return &struct{ Body PlayerStatsView }{v}, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "hidePlayer", Method: http.MethodPut, Path: "/instances/{id}/stats/players/{account}/hidden",
		Summary: "Keep a player off the leaderboards, or show them again", DefaultStatus: http.StatusNoContent, Errors: []int{401, 403, 404},
	}), func(ctx context.Context, in *struct {
		ID      string `path:"id"`
		Account string `path:"account" pattern:"^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$"`
		Body    struct {
			Hidden bool `json:"hidden"`
		}
	}) (*struct{}, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.Friends); err != nil {
			return nil, err
		}
		x, err := s.seasonStats(ctx, in.ID, 0)
		if err != nil {
			return nil, err
		}
		i := slices.IndexFunc(x.players, func(p store.PlayerStats) bool { return p.AccountID == in.Account })
		if i < 0 && !x.hidden[in.Account] {
			return nil, noPlayer
		}
		if err := s.d.Store.HidePlayer(ctx, in.ID, in.Account, in.Body.Hidden); err != nil {
			return nil, err
		}
		name := ""
		if i >= 0 {
			name = x.players[i].Name
		}
		s.audit(ctx, "player.hide", "instance:"+in.ID, map[string]any{"player": name, "hidden": in.Body.Hidden})
		return nil, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "getPlayerFace", Method: http.MethodGet, Path: "/instances/{id}/faces/{account}",
		Summary: "The face of a Java player's skin", Errors: []int{401, 403, 404},
		Responses: map[string]*huma.Response{"200": {Description: "The picture, 8 by 8 pixels", Content: map[string]*huma.MediaType{"image/png": {}}}},
	}), func(ctx context.Context, in *playerInput) (*pictureOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.View); err != nil {
			return nil, err
		}
		b, err := s.d.Instances.Face(ctx, in.Account)
		if errors.Is(err, store.ErrNotFound) {
			return nil, problem(http.StatusNotFound, errNoPicture)
		}
		if err != nil {
			s.d.Log.Debug("player face", "err", err)
			return nil, problem(http.StatusNotFound, errNoPicture)
		}
		return &pictureOutput{ContentType: "image/png", CacheControl: "private, max-age=86400", Body: b}, nil
	})
}
