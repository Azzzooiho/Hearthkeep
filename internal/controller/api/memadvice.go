// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/azzzooiho/hearthkeep/internal/controller/instances"
	"github.com/azzzooiho/hearthkeep/internal/controller/memlearn"
	"github.com/azzzooiho/hearthkeep/internal/controller/rbac"
	"github.com/azzzooiho/hearthkeep/internal/controller/shelf"
)

// MemoryAdviceView is what the panel learned about a server's memory.
type MemoryAdviceView struct {
	Kind      string              `json:"kind" enum:"java,plain,fixed"`
	State     string              `json:"state" enum:"learning,fine,lower,raise,back,full" doc:"back: it struggles since a suggestion was followed; full: it needs more than it can get"`
	FromMiB   int                 `json:"fromMiB" doc:"The memory setting now"`
	ToMiB     int                 `json:"toMiB" doc:"The suggested setting; the same as fromMiB when there is no suggestion"`
	NeedBytes int64               `json:"needBytes" doc:"The most it really needed; 0 when unknown"`
	Missing   []string            `json:"missing" doc:"What has to be seen before the panel suggests less: days, play, players"`
	Evidence  MemoryEvidenceView  `json:"evidence"`
	Signs     MemorySignsView     `json:"signs"`
	Points    []MemoryPointView   `json:"points" doc:"One for each day"`
	Times     *MemoryTimesView    `json:"times,omitempty" doc:"When it is used, for games that need the same memory whatever the setting"`
	UndoMiB   int                 `json:"undoMiB,omitempty" doc:"The setting before the last followed suggestion"`
	Waiting   bool                `json:"waiting" doc:"The memory changed and counts from the next start"`
	Goals     MemoryEvidenceGoals `json:"goals"`
	// StopWhenEmpty tells whether that advice was followed already.
	StopWhenEmpty bool `json:"stopWhenEmpty"`
}

// MemoryEvidenceGoals is how much must be seen.
type MemoryEvidenceGoals struct {
	Days        int `json:"days"`
	PlayedHours int `json:"playedHours"`
	RanHours    int `json:"ranHours" doc:"Instead of play, when the panel cannot see the players"`
}

// MemoryEvidenceView is what was seen since the server is as it is now.
type MemoryEvidenceView struct {
	Since       *time.Time `json:"since,omitempty"`
	Days        int        `json:"days"`
	RanHours    float64    `json:"ranHours"`
	PlayedHours float64    `json:"playedHours"`
	Players     *int       `json:"players,omitempty" doc:"The most at once; missing when the panel cannot see them"`
	Usual       int        `json:"usual" doc:"How many are normally on"`
}

// MemorySignsView counts signs of too little memory in the last two weeks.
type MemorySignsView struct {
	OutOfMemory  int     `json:"outOfMemory"`
	Tidying      int     `json:"tidying" doc:"Stretches of ten minutes in which Java was busy cleaning up"`
	Full         int     `json:"full" doc:"Stretches in which nearly all memory was used"`
	MachineShort int     `json:"machineShort" doc:"Stretches in which the whole machine was short"`
	TidyPercent  float64 `json:"tidyPercent" doc:"The worst share of time spent cleaning up"`
	PauseMs      int64   `json:"pauseMs" doc:"The longest freeze"`
}

// MemoryPointView is one day.
type MemoryPointView struct {
	Day       time.Time `json:"day"`
	NeedBytes int64     `json:"needBytes"`
	Players   *int      `json:"players,omitempty"`
}

// MemoryTimesView is when a server is used, over four weeks.
type MemoryTimesView struct {
	RanHours    float64 `json:"ranHours"`
	PlayedHours float64 `json:"playedHours"`
	FromHour    int     `json:"fromHour" doc:"Nine tenths of the playing is between fromHour and toHour, in the machine's time; both 0 when nobody played"`
	ToHour      int     `json:"toHour"`
}

func hours(d time.Duration) float64 { return float64(d.Round(6*time.Minute)) / float64(time.Hour) }

func memoryAdviceView(a *instances.MemoryAdvice) MemoryAdviceView {
	e, g := a.Evidence, a.Signs
	v := MemoryAdviceView{
		Kind: string(a.Kind), State: string(a.State), FromMiB: a.From, ToMiB: a.To, NeedBytes: a.Need, Missing: a.Missing, Waiting: a.Waiting, StopWhenEmpty: a.StopWhenEmpty,
		Evidence: MemoryEvidenceView{Since: timeOrNil(e.Since), Days: e.Days, RanHours: hours(e.Ran), PlayedHours: hours(e.Played), Players: e.Players, Usual: e.Usual},
		Signs:    MemorySignsView{OutOfMemory: g.OutOfMemory, Tidying: g.Tidying, Full: g.Full, MachineShort: g.MachineShort, TidyPercent: g.TidyShare * 100, PauseMs: g.Pause},
		Goals:    MemoryEvidenceGoals{Days: memlearn.NeedDays, PlayedHours: int(memlearn.NeedPlay / time.Hour), RanHours: int(memlearn.NeedRan / time.Hour)},
		Points:   []MemoryPointView{},
	}
	if v.Missing == nil {
		v.Missing = []string{}
	}
	for _, p := range a.Points {
		v.Points = append(v.Points, MemoryPointView{Day: p.Day, NeedBytes: p.Need, Players: p.Players})
	}
	if t := a.Times; t != nil {
		v.Times = &MemoryTimesView{RanHours: hours(t.Ran), PlayedHours: hours(t.Played), FromHour: t.From, ToHour: t.To}
	}
	if a.Undo != nil {
		v.UndoMiB = a.Undo.From
	}
	return v
}

type memoryAdviceOutput struct {
	Body struct {
		Advice *MemoryAdviceView `json:"advice,omitempty" doc:"Missing when the game has no memory setting"`
	}
}

func (s *Server) memoryAdvice(ctx context.Context, id string) (*memoryAdviceOutput, error) {
	a, err := s.d.Instances.MemoryAdvice(ctx, id)
	if err != nil {
		return nil, s.instErr(err)
	}
	out := &memoryAdviceOutput{}
	if a != nil {
		v := memoryAdviceView(a)
		out.Body.Advice = &v
	}
	return out, nil
}

// ShelfServer is a server on the shelf.
type ShelfServer struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	TemplateID   string `json:"templateId"`
	Running      bool   `json:"running"`
	SizeBytes    int64  `json:"sizeBytes" doc:"The room it takes"`
	SmallerBytes int64  `json:"smallerBytes,omitempty" doc:"The room it would take with the panel's suggestion"`
	Compress     bool   `json:"compress" doc:"The system may compress its memory"`
}

// ShelfAnswer says whether servers fit together.
type ShelfAnswer struct {
	Fit           string `json:"fit" enum:"fits,tight,no"`
	NeedBytes     int64  `json:"needBytes"`
	SqueezedBytes int64  `json:"squeezedBytes" doc:"What compressed memory takes off that"`
	LeftBytes     int64  `json:"leftBytes" doc:"Negative when it is too much"`
}

// ShelfView is the machine's memory as a shelf.
type ShelfView struct {
	Known        bool          `json:"known" doc:"false when the machine's memory could not be read"`
	TotalBytes   int64         `json:"totalBytes" doc:"What this machine has, which can be a part of a bigger one"`
	SystemBytes  int64         `json:"systemBytes" doc:"What the system, the panel and everything else use"`
	ReserveBytes int64         `json:"reserveBytes" doc:"What always stays free"`
	RoomBytes    int64         `json:"roomBytes" doc:"What is there for servers"`
	Servers      []ShelfServer `json:"servers"`
	Combinations [][]string    `json:"combinations" doc:"Servers that fit together, the most played first"`
	Chosen       []string      `json:"chosen" doc:"The servers the answer is about"`
	Answer       ShelfAnswer   `json:"answer"`
}

type shelfOutput struct{ Body ShelfView }

func (s *Server) registerMemoryAdvice(api huma.API) {
	op := func(id, method, path, summary, description string) huma.Operation {
		return huma.Operation{
			OperationID: id, Method: method, Path: path, Summary: summary, Description: description,
			Tags: []string{"Memory"}, Security: sessionSecurity, Errors: []int{401, 403, 404, 409, 422},
		}
	}
	huma.Register(api, op("getMemoryAdvice", http.MethodGet, "/instances/{id}/memory-advice", "How much memory a server really needs", "See docs/memory.md for the formula."),
		func(ctx context.Context, in *idPath) (*memoryAdviceOutput, error) {
			if _, _, err := s.authorize(ctx, in.ID, rbac.View); err != nil {
				return nil, err
			}
			return s.memoryAdvice(ctx, in.ID)
		})
	huma.Register(api, op("answerMemoryAdvice", http.MethodPost, "/instances/{id}/memory-advice", "Follow, undo or refuse the suggestion for a server's memory",
		"apply gives the server toMiB from its next start. undo goes back to the memory from before. keep silences the suggestion for a month."),
		func(ctx context.Context, in *struct {
			ID   string `path:"id"`
			Body struct {
				Do    string `json:"do" enum:"apply,undo,keep"`
				ToMiB int    `json:"toMiB,omitempty" doc:"The suggestion the user saw; needed for apply and keep"`
			}
		}) (*memoryAdviceOutput, error) {
			cur, _, err := s.authorize(ctx, in.ID, rbac.Memory)
			if err != nil {
				return nil, err
			}
			before, err := s.d.Instances.MemoryAdvice(ctx, in.ID)
			if err != nil {
				return nil, s.instErr(err)
			}
			by := cur.User.Username
			ctx = instances.WithEditor(ctx, by)
			action := "instance.memory"
			switch in.Body.Do {
			case "undo":
				err = s.d.Instances.UndoMemoryAdvice(ctx, in.ID, by)
			case "keep":
				action = "instance.memory_kept"
				err = s.d.Instances.KeepMemory(ctx, in.ID, in.Body.ToMiB, by)
			default:
				err = s.d.Instances.FollowMemoryAdvice(ctx, in.ID, in.Body.ToMiB, by)
			}
			if err != nil {
				return nil, s.instErr(err)
			}
			out, err := s.memoryAdvice(ctx, in.ID)
			if err == nil && before != nil && out.Body.Advice != nil {
				s.audit(ctx, action, "instance:"+in.ID, map[string]any{"from": before.From, "to": out.Body.Advice.FromMiB, "undo": in.Body.Do == "undo"})
			}
			return out, err
		})

	type hint struct {
		InstanceID string `json:"instanceId"`
		State      string `json:"state" enum:"lower,raise,back,full"`
		FromMiB    int    `json:"fromMiB"`
		ToMiB      int    `json:"toMiB"`
	}
	type hintsOutput struct {
		Body struct {
			Hints []hint `json:"hints"`
		}
	}
	huma.Register(api, op("listMemoryAdvice", http.MethodGet, "/memory-advice", "Servers with a suggestion for their memory", "Only servers whose suggestions the user may follow."),
		func(ctx context.Context, _ *struct{}) (*hintsOutput, error) {
			cur, err := requireUser(ctx)
			if err != nil {
				return nil, err
			}
			set, err := s.perms(ctx, cur)
			if err != nil {
				return nil, err
			}
			all, err := s.d.Instances.AllMemoryAdvice(ctx)
			if err != nil {
				return nil, err
			}
			out := &hintsOutput{}
			out.Body.Hints = []hint{}
			for id, a := range all {
				if set.Can(id, rbac.View) && set.Can(id, rbac.Memory) && a.State != memlearn.Fine && a.State != memlearn.Learning {
					out.Body.Hints = append(out.Body.Hints, hint{InstanceID: id, State: string(a.State), FromMiB: a.From, ToMiB: a.To})
				}
			}
			return out, nil
		})

	huma.Register(api, op("getShelf", http.MethodGet, "/memory/shelf", "Which servers fit into memory together (admins)",
		"Uses the same calculation as the check before a server starts. Without servers, the answer is about those running now."),
		func(ctx context.Context, in *struct {
			Servers []string `query:"servers" maxItems:"200" doc:"The servers to run together"`
			Choose  bool     `query:"choose" doc:"Set to ask about exactly these servers, also when there are none"`
		}) (*shelfOutput, error) {
			if _, err := requireAdmin(ctx); err != nil {
				return nil, err
			}
			sh, err := s.d.Instances.Shelf(ctx)
			if err != nil {
				return nil, err
			}
			all, err := s.d.Instances.List(ctx)
			if err != nil {
				return nil, err
			}
			game := map[string]string{}
			for _, i := range all {
				game[i.ID] = i.TemplateID
			}
			v := ShelfView{Known: sh.Known, Servers: []ShelfServer{}, Combinations: [][]string{}, Chosen: []string{}, Answer: ShelfAnswer{Fit: string(shelf.Fits)}}
			if !sh.Known {
				return &shelfOutput{Body: v}, nil
			}
			v.TotalBytes, v.SystemBytes, v.ReserveBytes, v.RoomBytes = sh.Machine.Total, sh.System(), shelf.Reserve, max(sh.Room(), 0)
			for _, o := range sh.Servers {
				v.Servers = append(v.Servers, ShelfServer{
					ID: o.ID, Name: o.Name, TemplateID: game[o.ID], Running: o.Running, SizeBytes: o.Size(), SmallerBytes: sh.Smaller[o.ID], Compress: o.Compress,
				})
				if in.Choose && slices.Contains(in.Servers, o.ID) || !in.Choose && o.Running {
					v.Chosen = append(v.Chosen, o.ID)
				}
			}
			if c := sh.Combinations(3); c != nil {
				v.Combinations = c
			}
			a := sh.Check(v.Chosen)
			v.Answer = ShelfAnswer{Fit: string(a.Fit), NeedBytes: a.Need, SqueezedBytes: a.Squeezed, LeftBytes: a.Left}
			return &shelfOutput{Body: v}, nil
		})
}
