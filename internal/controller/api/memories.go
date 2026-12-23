// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/azzzooiho/hearthkeep/internal/controller/instances"
	"github.com/azzzooiho/hearthkeep/internal/controller/rbac"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/mcstats"
	"github.com/azzzooiho/hearthkeep/internal/say"
)

// MemoryEntry is a shared moment.
type MemoryEntry struct {
	ID         int64          `json:"id"`
	InstanceID string         `json:"instanceId"`
	Instance   string         `json:"instance" doc:"The server's name"`
	Season     int            `json:"season"`
	Kind       string         `json:"kind" enum:"own,first,played,joined,race,title,season" doc:"own was written by someone; the others were found by the panel"`
	Title      string         `json:"title,omitempty" doc:"Empty when the panel's own words fit"`
	Text       string         `json:"text,omitempty"`
	Data       map[string]any `json:"data" doc:"Who and what, for the moments the panel found"`
	At         time.Time      `json:"at"`
	Author     string         `json:"author,omitempty"`
	Photo      string         `json:"photo,omitempty" doc:"Changes when the photo does; missing without one"`
	Hidden     bool           `json:"hidden" doc:"Only shown to those who can change it"`
	CanEdit    bool           `json:"canEdit"`
	CanHide    bool           `json:"canHide"`
}

type memoryPath struct {
	ID     string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$" doc:"Instance ID"`
	Memory int64  `path:"memory" minimum:"1"`
}

type memoryOutput struct{ Body MemoryEntry }

// RecapNumber is a number the group reached together, and who did the most.
type RecapNumber struct {
	ID    string `json:"id" enum:"playtime,advancements,mined,mobs,distance,deaths,falls,swimmer,flyer,jumps,fish,cake,sleeper,trader,farmer,punchbag,lava,drowned,creepers,void"`
	Unit  string `json:"unit" enum:"count,seconds,meters,hearts"`
	Total int64  `json:"total"`
	Best  string `json:"best"`
	Value int64  `json:"value"`
}

// RecapCount is a name with a number.
type RecapCount struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// RecapView is a year on the servers someone can see.
type RecapView struct {
	Year       int           `json:"year"`
	Years      []int         `json:"years" doc:"The years there is something about"`
	Players    int           `json:"players"`
	NewPlayers []string      `json:"newPlayers"`
	Numbers    []RecapNumber `json:"numbers"`
	Races      int           `json:"races"`
	Winners    []RecapCount  `json:"winners" doc:"Race wins, most first"`
	Moments    []MemoryEntry `json:"moments" doc:"The big ones, oldest first"`
	Memories   int           `json:"memories" doc:"How many people added"`
}

// mayCurate says who can change any memory of a server.
func mayCurate(set *rbac.Set, id string) bool { return set.Can(id, rbac.InstanceManage) }

func momentErr(s *Server, err error) error {
	if errors.Is(err, store.ErrNotFound) {
		return problem(http.StatusNotFound, say.New("this memory is not there any more"))
	}
	return s.instErr(err)
}

func memoryView(m store.Memory, server string, set *rbac.Set, user int64) MemoryEntry {
	v := MemoryEntry{ID: m.ID, InstanceID: m.InstanceID, Instance: server, Season: m.Season, Kind: m.Kind, Title: m.Title, Text: m.Body, Data: m.Data,
		At: m.At, Author: m.Author, Photo: strings.TrimSuffix(m.Photo, ".jpg"), Hidden: m.State == store.MemoryHidden}
	v.CanHide = mayCurate(set, m.InstanceID)
	v.CanEdit = v.CanHide || m.UserID == user && m.UserID != 0 && set.Can(m.InstanceID, rbac.Memories)
	return v
}

// told filters out what someone may not see: hidden memories, and players
// who do not want to be on the boards.
type told struct {
	s      *Server
	set    *rbac.Set
	user   int64
	names  map[string]string
	hidden map[string]map[string]bool
}

func (s *Server) told(ctx context.Context, set *rbac.Set, user int64, only string) (*told, []string, error) {
	all, err := s.d.Store.Instances(ctx)
	if err != nil {
		return nil, nil, err
	}
	x := &told{s: s, set: set, user: user, names: map[string]string{}, hidden: map[string]map[string]bool{}}
	var ids []string
	for _, in := range all {
		if !set.Can(in.ID, rbac.View) || only != "" && in.ID != only {
			continue
		}
		x.names[in.ID] = in.Name
		if x.hidden[in.ID], err = s.d.Store.HiddenPlayers(ctx, in.ID); err != nil {
			return nil, nil, err
		}
		ids = append(ids, in.ID)
	}
	if only != "" && len(ids) == 0 {
		return nil, nil, errNoInstance
	}
	return x, ids, nil
}

func (x *told) view(m store.Memory) (MemoryEntry, bool) {
	v := memoryView(m, x.names[m.InstanceID], x.set, x.user)
	account, _ := m.Data["account"].(string)
	return v, !x.hidden[m.InstanceID][account] && (!v.Hidden || v.CanEdit)
}

func (s *Server) registerMemories(api huma.API) {
	reg := func(op huma.Operation) huma.Operation {
		op.Security, op.Tags = sessionSecurity, []string{"Memories"}
		op.Errors = []int{401, 403, 404, 409, 422}
		return op
	}
	m := s.d.Instances

	type listOutput struct {
		Body struct {
			Memories []MemoryEntry `json:"memories"`
			Next     string        `json:"next,omitempty" doc:"Pass it as before for older ones"`
		}
	}
	huma.Register(api, reg(huma.Operation{
		OperationID: "listMemories", Method: http.MethodGet, Path: "/memories", Summary: "The timeline, newest first",
	}), func(ctx context.Context, in *struct {
		Instance string `query:"instance" maxLength:"40" doc:"Only this server"`
		Season   int    `query:"season" minimum:"0" doc:"Only this season; needs a server"`
		Before   string `query:"before" maxLength:"60"`
		Limit    int    `query:"limit" minimum:"1" maximum:"100" default:"30"`
	}) (*listOutput, error) {
		cur, err := requireUser(ctx)
		if err != nil {
			return nil, err
		}
		set, err := s.perms(ctx, cur)
		if err != nil {
			return nil, err
		}
		x, ids, err := s.told(ctx, set, cur.User.ID, in.Instance)
		if err != nil {
			return nil, err
		}
		f := store.MemoryFilter{Instances: ids, Limit: in.Limit}
		if in.Instance != "" {
			f.Season = in.Season
		}
		if at, id, ok := strings.Cut(in.Before, "-"); ok {
			a, err1 := strconv.ParseInt(at, 10, 64)
			b, err2 := strconv.ParseInt(id, 10, 64)
			if err := errors.Join(err1, err2); err != nil {
				return nil, huma.Error422UnprocessableEntity("before is not from an earlier answer")
			}
			f.BeforeAt, f.BeforeID = time.Unix(a, 0), b
		}
		list, err := s.d.Store.Memories(ctx, f)
		if err != nil {
			return nil, err
		}
		out := &listOutput{}
		out.Body.Memories = []MemoryEntry{}
		for _, y := range list {
			if v, ok := x.view(y); ok {
				out.Body.Memories = append(out.Body.Memories, v)
			}
		}
		if len(list) == in.Limit {
			last := list[len(list)-1]
			out.Body.Next = strconv.FormatInt(last.At.Unix(), 10) + "-" + strconv.FormatInt(last.ID, 10)
		}
		return out, nil
	})

	one := func(ctx context.Context, x store.Memory, set *rbac.Set, user int64) (*memoryOutput, error) {
		inst, err := m.Get(ctx, x.InstanceID)
		if err != nil {
			return nil, s.instErr(err)
		}
		return &memoryOutput{Body: memoryView(x, inst.Name, set, user)}, nil
	}
	huma.Register(api, reg(huma.Operation{
		OperationID: "addMemory", Method: http.MethodPost, Path: "/instances/{id}/memories", DefaultStatus: http.StatusCreated, Summary: "Add your own memory",
	}), func(ctx context.Context, in *struct {
		ID   string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$" doc:"Instance ID"`
		Body struct {
			Title string     `json:"title" minLength:"1" maxLength:"100"`
			Text  string     `json:"text,omitempty" maxLength:"4000"`
			At    *time.Time `json:"at,omitempty" doc:"When it happened; now when missing"`
		}
	}) (*memoryOutput, error) {
		cur, set, err := s.authorize(ctx, in.ID, rbac.Memories)
		if err != nil {
			return nil, err
		}
		x := store.Memory{InstanceID: in.ID, Title: in.Body.Title, Body: in.Body.Text, UserID: cur.User.ID, Author: cur.User.Username}
		if in.Body.At != nil {
			x.At = *in.Body.At
		}
		if x, err = m.AddMemory(ctx, x); err != nil {
			return nil, momentErr(s, err)
		}
		s.audit(ctx, "memory.create", "instance:"+in.ID, map[string]any{"memory": x.ID, "title": x.Title})
		return one(ctx, x, set, cur.User.ID)
	})

	// editable finds a memory that the user may change.
	editable := func(ctx context.Context, id string, memory int64) (store.Memory, MemoryEntry, *rbac.Set, int64, error) {
		cur, set, err := s.authorize(ctx, id, rbac.View)
		if err != nil {
			return store.Memory{}, MemoryEntry{}, nil, 0, err
		}
		x, err := s.d.Store.Memory(ctx, id, memory)
		if err != nil {
			return x, MemoryEntry{}, nil, 0, momentErr(s, err)
		}
		v := memoryView(x, "", set, cur.User.ID)
		if !v.CanEdit {
			return x, v, nil, 0, problem(http.StatusForbidden, say.New("only the person who wrote this memory, or someone who manages the server, can change it"))
		}
		return x, v, set, cur.User.ID, nil
	}
	huma.Register(api, reg(huma.Operation{
		OperationID: "editMemory", Method: http.MethodPut, Path: "/instances/{id}/memories/{memory}",
		Summary: "Change a memory", Description: "People change their own; those who manage the server change any, and can hide them.",
	}), func(ctx context.Context, in *struct {
		ID     string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$" doc:"Instance ID"`
		Memory int64  `path:"memory" minimum:"1"`
		Body   struct {
			Title  string     `json:"title" maxLength:"100" doc:"Empty for the panel's own words"`
			Text   string     `json:"text" maxLength:"4000"`
			At     *time.Time `json:"at,omitempty" doc:"Only for memories people wrote"`
			Hidden bool       `json:"hidden"`
		}
	}) (*memoryOutput, error) {
		x, v, set, user, err := editable(ctx, in.ID, in.Memory)
		if err != nil {
			return nil, err
		}
		if in.Body.Hidden != v.Hidden && !v.CanHide {
			return nil, problem(http.StatusForbidden, say.New("only someone who manages the server can hide memories; you can delete your own"))
		}
		x.Title, x.Body, x.State = in.Body.Title, in.Body.Text, store.MemoryShown
		if in.Body.Hidden {
			x.State = store.MemoryHidden
		}
		if in.Body.At != nil {
			x.At = *in.Body.At
		}
		if x, err = m.EditMemory(ctx, x); err != nil {
			return nil, momentErr(s, err)
		}
		s.audit(ctx, "memory.change", "instance:"+in.ID, map[string]any{"memory": x.ID, "hidden": in.Body.Hidden})
		return one(ctx, x, set, user)
	})
	huma.Register(api, reg(huma.Operation{
		OperationID: "deleteMemory", Method: http.MethodDelete, Path: "/instances/{id}/memories/{memory}",
		Summary: "Delete a memory and its photo", Description: "The panel does not tell a deleted moment again.",
	}), func(ctx context.Context, in *memoryPath) (*struct{}, error) {
		if _, _, _, _, err := editable(ctx, in.ID, in.Memory); err != nil { //nolint:dogsled // only the check
			return nil, err
		}
		if err := m.DeleteMemory(ctx, in.ID, in.Memory); err != nil {
			return nil, momentErr(s, err)
		}
		s.audit(ctx, "memory.delete", "instance:"+in.ID, map[string]any{"memory": in.Memory})
		return nil, nil
	})

	setPhoto := func(ctx context.Context, id string, memory int64, raw []byte) (*memoryOutput, error) {
		_, _, set, user, err := editable(ctx, id, memory)
		if err != nil {
			return nil, err
		}
		if err := m.SetPhoto(ctx, id, memory, raw); err != nil {
			return nil, momentErr(s, err)
		}
		s.audit(ctx, "memory.photo", "instance:"+id, map[string]any{"memory": memory, "removed": len(raw) == 0})
		x, err := s.d.Store.Memory(ctx, id, memory)
		if err != nil {
			return nil, momentErr(s, err)
		}
		return one(ctx, x, set, user)
	}
	huma.Register(api, reg(huma.Operation{
		OperationID: "setMemoryPhoto", Method: http.MethodPut, Path: "/instances/{id}/memories/{memory}/photo", MaxBodyBytes: instances.MaxPhotoUpload,
		Summary: "Give a memory a photo", Description: "A JPEG, PNG or WebP file up to 15 MB. It is made smaller, and everything but the picture is dropped, such as where it was taken.",
	}), func(ctx context.Context, in *struct {
		ID      string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$" doc:"Instance ID"`
		Memory  int64  `path:"memory" minimum:"1"`
		RawBody []byte `contentType:"application/octet-stream"`
	}) (*memoryOutput, error) {
		if len(in.RawBody) == 0 {
			return nil, problem(http.StatusUnprocessableEntity, instances.ErrPhotoFormat)
		}
		return setPhoto(ctx, in.ID, in.Memory, in.RawBody)
	})
	huma.Register(api, reg(huma.Operation{
		OperationID: "deleteMemoryPhoto", Method: http.MethodDelete, Path: "/instances/{id}/memories/{memory}/photo", Summary: "Take a memory's photo away",
	}), func(ctx context.Context, in *memoryPath) (*memoryOutput, error) {
		return setPhoto(ctx, in.ID, in.Memory, nil)
	})
	huma.Register(api, reg(huma.Operation{
		OperationID: "getMemoryPhoto", Method: http.MethodGet, Path: "/instances/{id}/memories/{memory}/photo", Summary: "A memory's photo",
		Responses: map[string]*huma.Response{"200": {Description: "The photo", Content: map[string]*huma.MediaType{"image/jpeg": {}}}},
	}), func(ctx context.Context, in *memoryPath) (*pictureOutput, error) {
		cur, set, err := s.authorize(ctx, in.ID, rbac.View)
		if err != nil {
			return nil, err
		}
		b, x, err := m.Photo(ctx, in.ID, in.Memory)
		if v := memoryView(x, "", set, cur.User.ID); err != nil || v.Hidden && !v.CanEdit {
			if err == nil || errors.Is(err, store.ErrNotFound) {
				return nil, problem(http.StatusNotFound, errNoPicture)
			}
			return nil, err
		}
		return &pictureOutput{ContentType: "image/jpeg", CacheControl: "private, max-age=31536000, immutable", Body: b}, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "getRecap", Method: http.MethodGet, Path: "/recap", Summary: "A year together",
		Description: "Counted from what this panel stores; nothing is sent anywhere.",
	}), func(ctx context.Context, in *struct {
		Year int `query:"year" minimum:"0" maximum:"9999" doc:"0 or missing for this year"`
	}) (*struct{ Body RecapView }, error) {
		cur, err := requireUser(ctx)
		if err != nil {
			return nil, err
		}
		set, err := s.perms(ctx, cur)
		if err != nil {
			return nil, err
		}
		x, ids, err := s.told(ctx, set, cur.User.ID, "")
		if err != nil {
			return nil, err
		}
		if in.Year == 0 {
			in.Year = time.Now().Year()
		}
		v, err := s.recap(ctx, x, ids, in.Year)
		if err != nil {
			return nil, err
		}
		return &struct{ Body RecapView }{v}, nil
	})
}

// maxMoments is how many moments a recap shows.
const maxMoments = 24

func (s *Server) recap(ctx context.Context, x *told, ids []string, year int) (RecapView, error) {
	v := RecapView{Year: year, NewPlayers: []string{}, Numbers: []RecapNumber{}, Winners: []RecapCount{}, Moments: []MemoryEntry{}}
	from, to := time.Date(year, 1, 1, 0, 0, 0, 0, time.Local), time.Date(year+1, 1, 1, 0, 0, 0, 0, time.Local)
	var err error
	if v.Years, err = s.d.Store.RecapYears(ctx, ids); err != nil {
		return v, err
	}
	if now := time.Now().Year(); !slices.Contains(v.Years, now) {
		v.Years = append([]int{now}, v.Years...)
	}

	// The same person can play on several servers.
	players := map[string]*store.PlayerStats{}
	for _, id := range ids {
		list, err := s.d.Store.YearCounts(ctx, id, year)
		if err != nil {
			return v, err
		}
		here := map[string]*store.PlayerStats{}
		for _, c := range list {
			if x.hidden[id][c.AccountID] {
				continue
			}
			p := players[c.AccountID]
			if p == nil {
				p = &store.PlayerStats{AccountID: c.AccountID, Counts: map[string]int64{}}
				players[c.AccountID] = p
			}
			p.Name = c.Name
			here[c.Name] = p
			for k, n := range c.To {
				if n -= c.From[k]; n > 0 {
					p.Counts[k] += n
				}
			}
		}
		deaths, err := s.d.Store.DeathsBetween(ctx, id, from, to)
		if err != nil {
			return v, err
		}
		for name, causes := range deaths {
			for cause, n := range causes {
				if p := here[name]; p != nil {
					p.Counts["died:"+cause] += n
				}
			}
		}
	}
	all := seasonStats{}
	for _, p := range players {
		if p.Counts[mcstats.PlayTime] > 0 {
			all.players = append(all.players, *p)
		}
	}
	slices.SortFunc(all.players, func(a, b store.PlayerStats) int { return cmp.Compare(a.Name, b.Name) })
	v.Players = len(all.players)
	for _, b := range statBoards {
		list := all.rank(b.value)
		if len(list) == 0 {
			continue
		}
		n := RecapNumber{ID: b.id, Unit: b.unit, Best: list[0].Name, Value: list[0].Value}
		for _, e := range list {
			n.Total += e.Value
		}
		v.Numbers = append(v.Numbers, n)
	}

	list, err := s.d.Store.Memories(ctx, store.MemoryFilter{Instances: ids, From: from, To: to, Limit: 5000})
	if err != nil {
		return v, err
	}
	wins := map[string]int{}
	slices.Reverse(list)
	for _, y := range list {
		mv, ok := x.view(y)
		if !ok || mv.Hidden {
			continue
		}
		name, _ := y.Data["player"].(string)
		big := y.Photo != ""
		switch y.Kind {
		case instances.MemoryRace:
			v.Races++
			wins[name]++
		case instances.MemoryJoined:
			if !slices.Contains(v.NewPlayers, name) {
				v.NewPlayers = append(v.NewPlayers, name)
			}
		case instances.MemoryOwn:
			v.Memories++
			big = true
		default:
			big = true
		}
		if big {
			v.Moments = append(v.Moments, mv)
		}
	}
	if n := len(v.Moments); n > maxMoments { // those with a photo, then the rest
		rank := func(m MemoryEntry) int {
			switch {
			case m.Photo != "":
				return 0
			case m.Kind == instances.MemorySeason, m.Kind == instances.MemoryTitle, m.Kind == instances.MemoryFirst:
				return 1
			}
			return 2
		}
		slices.SortStableFunc(v.Moments, func(a, b MemoryEntry) int { return rank(a) - rank(b) })
		v.Moments = v.Moments[:maxMoments]
		slices.SortStableFunc(v.Moments, func(a, b MemoryEntry) int { return a.At.Compare(b.At) })
	}
	for name, n := range wins {
		v.Winners = append(v.Winners, RecapCount{Name: name, Count: n})
	}
	slices.SortFunc(v.Winners, func(a, b RecapCount) int { return cmp.Or(b.Count-a.Count, cmp.Compare(a.Name, b.Name)) })
	v.Winners = v.Winners[:min(len(v.Winners), 5)]
	return v, nil
}
