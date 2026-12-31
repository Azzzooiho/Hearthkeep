// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"mime"
	"net/http"
	"strings"
	"time"
	"unicode"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"

	"github.com/azzzooiho/hearthkeep/internal/controller/auth"
	"github.com/azzzooiho/hearthkeep/internal/controller/httpx"
	"github.com/azzzooiho/hearthkeep/internal/controller/instances"
	"github.com/azzzooiho/hearthkeep/internal/controller/rbac"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/say"
	"github.com/azzzooiho/hearthkeep/internal/version"
)

// maxWaiting requests to join are kept per server.
const maxWaiting = 20

// JoinGuideView is one way to connect.
type JoinGuideView struct {
	Title   string   `json:"title"`
	Address string   `json:"address,omitempty" doc:"What players type; empty when host and port are apart or the server is searched by name"`
	Host    string   `json:"host,omitempty"`
	Port    int      `json:"port,omitempty"`
	Steps   []string `json:"steps"`
}

// JoinView is a server's "How to join" page and its settings.
type JoinView struct {
	Name         string          `json:"name"`
	Game         string          `json:"game"`
	Guides       []JoinGuideView `json:"guides"`
	Password     bool            `json:"password" doc:"The server asks for a password; it is never shown"`
	Place        string          `json:"place" enum:"home,internet,tunnel,tailscale" doc:"Which address the page shows"`
	Places       []string        `json:"places" doc:"The addresses this machine has"`
	Modpack      *JoinPackView   `json:"modpack,omitempty" doc:"The modpack players need"`
	Available    bool            `json:"available" doc:"False when the chosen address is not known"`
	Token        string          `json:"token,omitempty" doc:"The link is <panel>/join/<token>; empty while it is off"`
	ExpiresAt    *time.Time      `json:"expiresAt,omitempty" doc:"When the link stops working; missing for never"`
	ShowAddress  bool            `json:"showAddress" doc:"Everyone with the link sees how to connect, not only those who were let in"`
	HasAllowlist bool            `json:"hasAllowlist"`
	AllowlistOn  bool            `json:"allowlistOn" doc:"Whether only players on the whitelist can join"`
	PublicURL    string          `json:"publicUrl,omitempty" doc:"The address of the public join page, in front of /join/; empty while it is off"`
}

// PublicJoinView is what someone with the link sees.
type PublicJoinView struct {
	Name     string   `json:"name"`
	Game     string   `json:"game"`
	Look     LookView `json:"look"`
	CanAsk   bool     `json:"canAsk" doc:"Whether visitors can ask to join"`
	Editions []string `json:"editions" doc:"Whose names the server takes: java, bedrock. Empty when any name will do"`
	// State, Player and Hidden are about the visitor's own request.
	State  string `json:"state" enum:",waiting,approved,declined" doc:"The visitor's own request; empty when there is none"`
	Player string `json:"player,omitempty" doc:"The name the visitor asked with"`
	Hidden *bool  `json:"hidden,omitempty" doc:"Whether the visitor is kept off the leaderboards; missing when that cannot be changed here"`
	// The rest is only filled in when Open is true.
	Open      bool            `json:"open" doc:"Whether the visitor may see how to connect"`
	Guides    []JoinGuideView `json:"guides"`
	Modpack   *JoinPackView   `json:"modpack,omitempty" doc:"The modpack players need"`
	Available bool            `json:"available"`
}

// AskerCheck is a looked-up name.
type AskerCheck struct {
	Status string `json:"status" enum:"found,unknown,invalid,unchecked" doc:"unchecked: the site did not answer"`
	Name   string `json:"name" doc:"Spelled as the account has it, when found"`
	Face   string `json:"face,omitempty" doc:"The face of the account's skin, as a data: address"`
}

// JoinRequestView is someone asking to join.
type JoinRequestView struct {
	ID        int64      `json:"id"`
	Edition   string     `json:"edition" enum:"java,bedrock,"`
	Name      string     `json:"name"`
	AccountID string     `json:"accountId,omitempty"`
	Checked   bool       `json:"checked" doc:"False when the name could not be confirmed"`
	Message   string     `json:"message,omitempty"`
	State     string     `json:"state" enum:"waiting,approved,declined"`
	CreatedAt time.Time  `json:"createdAt"`
	DecidedAt *time.Time `json:"decidedAt,omitempty"`
	DecidedBy string     `json:"decidedBy,omitempty"`
}

type joinOutput struct{ Body JoinView }

type publicJoinOutput struct{ Body PublicJoinView }

// JoinVisitor is what a visitor's browser sends.
type JoinVisitor struct {
	Token string `path:"token" pattern:"^[A-Za-z0-9_-]{20,100}$"`
	Code  string `header:"X-Join-Code" maxLength:"100" doc:"The secret the browser got when asking"`
}

var errBadJoinLink = huma.Error404NotFound("This link does not work any more. Ask the owner of the server for a new one.")

// JoinLimits slow down visitors of the join pages. They are separate from
// the sign-in limits, so nobody can lock people out of the panel here.
type JoinLimits struct {
	links, names, asks, everyone *auth.LoginLimiter
}

// NewJoinLimits returns the limits.
func NewJoinLimits() *JoinLimits {
	limit := func(burst float64, refill time.Duration) *auth.LoginLimiter {
		l := auth.NewLoginLimiter()
		l.Burst, l.IPRefill = burst, refill
		return l
	}
	return &JoinLimits{
		links: limit(60, 2*time.Second),
		names: limit(12, 10*time.Second),
		asks:  limit(4, 10*time.Minute),
		// Names are looked up at Mojang, which would block the whole house
		// if a crowd of visitors asked too much.
		everyone: limit(60, time.Second),
	}
}

// Sweep forgets old visitors. Call it periodically.
func (l *JoinLimits) Sweep() {
	for _, x := range []*auth.LoginLimiter{l.links, l.names, l.asks, l.everyone} {
		x.Sweep()
	}
}

func visitor(ctx context.Context) string { return httpx.Visitor(httpx.Info(ctx).IP) }

func allow(l *auth.LoginLimiter, who string) error {
	if ok, wait := l.Allow(who, who); !ok {
		return tooMany(wait)
	}
	return nil
}

// joinPage finds the server a player's link belongs to. Wrong links count
// extra: links cannot be guessed.
func (s *Server) joinPage(ctx context.Context, token string) (store.Instance, store.JoinPage, error) {
	who := visitor(ctx)
	if err := allow(s.d.JoinLimits.links, who); err != nil {
		return store.Instance{}, store.JoinPage{}, err
	}
	page, err := s.d.Store.JoinPageByToken(ctx, token, time.Now())
	if errors.Is(err, store.ErrNotFound) {
		s.d.JoinLimits.links.Failure(who)
		return store.Instance{}, page, errBadJoinLink
	}
	if err != nil {
		return store.Instance{}, page, err
	}
	inst, err := s.d.Instances.Get(ctx, page.InstanceID)
	if err != nil {
		return store.Instance{}, page, errBadJoinLink
	}
	return inst, page, nil
}

func hashCode(code string) string {
	h := sha256.Sum256([]byte(code))
	return hex.EncodeToString(h[:])
}

func secretCode() (string, error) {
	b := make([]byte, 18)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// asked returns the visitor's own request, or nil.
func (s *Server) asked(ctx context.Context, instanceID, code string) (*store.JoinRequest, error) {
	if code == "" {
		return nil, nil
	}
	r, err := s.d.Store.JoinRequestByCode(ctx, instanceID, hashCode(code))
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil
	}
	return &r, err
}

// mayConnect reports whether a visitor may see how to connect: the owner
// shows it to everyone, said yes, or the visitor is signed in and can see
// the server anyway.
func (s *Server) mayConnect(ctx context.Context, page store.JoinPage, r *store.JoinRequest) bool {
	if page.ShowAddress || r != nil && r.State == store.RequestApproved {
		return true
	}
	_, _, err := s.authorize(ctx, page.InstanceID, rbac.View)
	return err == nil
}

// joinView fills in the page for a server.
func (s *Server) joinView(ctx context.Context, in store.Instance, page store.JoinPage) (JoinView, error) {
	v := JoinView{Name: in.Name, Game: in.TemplateID, Guides: []JoinGuideView{}, Place: page.Place, Places: []string{}, Token: page.Token,
		ExpiresAt: page.ExpiresAt, ShowAddress: page.ShowAddress, Modpack: s.joinPack(ctx, in.ID)}
	if page.ExpiresAt != nil && !page.ExpiresAt.After(time.Now()) {
		v.Token, v.ExpiresAt = "", nil // it ran out
	}
	if t, ok := s.d.Instances.Templates().Get(in.TemplateID); ok {
		v.Game = t.Name
	}
	rules, err := s.d.Instances.JoinRules(ctx, in.ID)
	if err != nil {
		return v, s.instErr(err)
	}
	v.HasAllowlist, v.AllowlistOn = rules.HasAllowlist, rules.AllowlistOn
	if s.d.JoinSite != nil {
		v.PublicURL = s.d.JoinSite.Status(ctx).URL
	}
	a := s.d.Network.Addresses(ctx)
	places := [][2]string{{"home", a.Home}, {"internet", a.Internet}, {"tailscale", a.Tailscale}}
	var through map[string]instances.At
	if in.Tunnel {
		// The tunnel takes the place of the home's own address, which is
		// never shown while it is on, also not while the tunnel is down.
		if through, err = s.through(ctx, in); err != nil {
			return v, s.instErr(err)
		}
		places[1] = [2]string{"tunnel", ""}
		if len(through) > 0 {
			places[1][1] = "tunnel"
		}
		if v.Place == "internet" {
			v.Place = "tunnel"
		}
	}
	host := ""
	for _, h := range places {
		if h[1] == "" {
			continue
		}
		v.Places = append(v.Places, h[0])
		if h[0] == v.Place {
			host = h[1]
		}
	}
	if host == "" {
		return v, nil
	}
	v.Available = true
	if v.Place != "tunnel" {
		through = nil
	}
	guides, password, err := s.d.Instances.JoinGuides(ctx, in.ID, host, through)
	if err != nil {
		return v, s.instErr(err)
	}
	v.Password = password
	for _, g := range guides {
		v.Guides = append(v.Guides, JoinGuideView(g))
	}
	return v, nil
}

func (s *Server) publicJoin(ctx context.Context, inst store.Instance, page store.JoinPage, r *store.JoinRequest) (*publicJoinOutput, error) {
	l, err := s.d.Instances.Look(ctx, inst)
	if err != nil {
		return nil, err
	}
	rules, err := s.d.Instances.JoinRules(ctx, inst.ID)
	if err != nil {
		return nil, s.instErr(err)
	}
	full, err := s.joinView(ctx, inst, page)
	if err != nil {
		return nil, err
	}
	v := PublicJoinView{Name: inst.Name, Game: full.Game, Look: lookView(l), Editions: rules.Editions, Guides: []JoinGuideView{},
		// Asking is pointless where everyone may come in anyway.
		CanAsk: !page.ShowAddress || rules.AllowlistOn}
	if r != nil {
		v.State, v.Player = r.State, r.Name
		if acct := s.d.Instances.GameAccount(ctx, *r); r.State == store.RequestApproved && acct != "" && s.hasStats(inst) {
			hidden, err := s.d.Store.HiddenPlayers(ctx, inst.ID)
			if err != nil {
				return nil, err
			}
			h := hidden[acct]
			v.Hidden = &h
		}
	}
	if v.Open = s.mayConnect(ctx, page, r); v.Open {
		v.Guides, v.Modpack, v.Available = full.Guides, full.Modpack, full.Available
	}
	return &publicJoinOutput{Body: v}, nil
}

func (s *Server) hasStats(in store.Instance) bool {
	t, ok := s.d.Instances.Templates().Get(in.TemplateID)
	return ok && instances.HasStats(t)
}

// checkAsker looks a name up for a visitor.
func (s *Server) checkAsker(ctx context.Context, id, edition, name string) (instances.NameCheck, error) {
	if err := allow(s.d.JoinLimits.everyone, "everyone"); err != nil {
		return instances.NameCheck{}, err
	}
	c, err := s.d.Instances.CheckAsker(ctx, id, edition, name)
	return c, s.instErr(err)
}

// tidyMessage makes a visitor's text one harmless paragraph.
func tidyMessage(m string) string {
	m = strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\r' || r == '\t' || r == '\u2028' || r == '\u2029':
			return ' '
		case !unicode.IsPrint(r) && r != '\u200d': // the joiner is part of emoji
			return -1
		}
		return r
	}, m)
	return strings.Join(strings.Fields(m), " ")
}

var (
	errAskUnknown   = say.New("no Minecraft account has this name; check the spelling")
	errAskInvalid   = say.New("that is not a possible player name")
	errAskUnchecked = say.New("the name could not be checked right now; try again in a minute")
	errAskFull      = say.New("too many people are waiting for an answer; try again later")
	errAskTwice     = say.New("someone already asked with this name; the owner still has to answer")
	errAskOff       = say.New("this page does not take requests; you can join right away")
	errAskAnswered  = say.New("someone else answered this request already")
)

// NewJoinSite builds the public join page's own API: only what a visitor
// with a link needs. It knows no sessions, so nothing behind a sign-in can
// be reached through it, whatever is sent.
func NewJoinSite(d Deps) http.Handler {
	s := &Server{d: d}
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !isSafeMethod(r.Method) {
				if !httpx.SameOrigin(r, httpx.Info(r.Context()), "") {
					writeProblem(w, http.StatusForbidden, "cross-origin request refused")
					return
				}
				if !strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "application/json") {
					writeProblem(w, http.StatusUnsupportedMediaType, "request body must be JSON")
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	})
	cfg := huma.DefaultConfig("Hearthkeep join page", version.Version)
	cfg.OpenAPIPath, cfg.DocsPath, cfg.SchemasPath, cfg.CreateHooks = "", "", "", nil
	s.registerJoinVisitors(humachi.New(r, cfg))
	return r
}

// registerJoinVisitors adds what people without an account can do.
func (s *Server) registerJoinVisitors(api huma.API) {
	m := s.d.Instances
	op := func(o huma.Operation) huma.Operation {
		o.Tags = []string{"Join page"}
		return o
	}

	huma.Register(api, op(huma.Operation{
		OperationID: "openJoinPage", Method: http.MethodGet, Path: "/join/{token}",
		Summary:     "The page players see",
		Description: "Shows the server's name and look. How to connect is only shown to those who were let in, unless the owner shows it to everyone.",
		Errors:      []int{404, 429},
	}), func(ctx context.Context, in *JoinVisitor) (*publicJoinOutput, error) {
		inst, page, err := s.joinPage(ctx, in.Token)
		if err != nil {
			return nil, err
		}
		r, err := s.asked(ctx, inst.ID, in.Code)
		if err != nil {
			return nil, err
		}
		return s.publicJoin(ctx, inst, page, r)
	})

	huma.Register(api, op(huma.Operation{
		OperationID: "checkAskerName", Method: http.MethodPost, Path: "/join/{token}/name",
		Summary: "Look up the name someone wants to join with", Errors: []int{404, 422, 429},
	}), func(ctx context.Context, in *struct {
		JoinVisitor
		Body struct {
			Edition string `json:"edition" enum:"java,bedrock,"`
			Name    string `json:"name" minLength:"1" maxLength:"32"`
		}
	}) (*struct{ Body AskerCheck }, error) {
		inst, _, err := s.joinPage(ctx, in.Token)
		if err != nil {
			return nil, err
		}
		if err := allow(s.d.JoinLimits.names, visitor(ctx)); err != nil {
			return nil, err
		}
		c, err := s.checkAsker(ctx, inst.ID, in.Body.Edition, in.Body.Name)
		if err != nil {
			return nil, err
		}
		out := &struct{ Body AskerCheck }{AskerCheck{Status: c.Status, Name: c.Name}}
		if c.Status == "found" && in.Body.Edition == instances.EditionJava {
			fctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			if b, err := m.Face(fctx, c.ID); err == nil {
				out.Body.Face = "data:image/png;base64," + base64.StdEncoding.EncodeToString(b)
			}
		}
		return out, nil
	})

	huma.Register(api, op(huma.Operation{
		OperationID: "askToJoin", Method: http.MethodPost, Path: "/join/{token}/requests",
		Summary: "Ask to join", Description: "Answers with a secret code. Send it as X-Join-Code to see the answer later.",
		DefaultStatus: http.StatusCreated, Errors: []int{404, 409, 422, 429, 502},
	}), func(ctx context.Context, in *struct {
		JoinVisitor
		Body struct {
			Edition string `json:"edition" enum:"java,bedrock,"`
			Name    string `json:"name" minLength:"1" maxLength:"32"`
			Message string `json:"message,omitempty" maxLength:"300"`
		}
	}) (*struct {
		Body struct {
			Code string `json:"code"`
		}
	}, error) {
		inst, page, err := s.joinPage(ctx, in.Token)
		if err != nil {
			return nil, err
		}
		rules, err := m.JoinRules(ctx, inst.ID)
		if err != nil {
			return nil, s.instErr(err)
		}
		if page.ShowAddress && !rules.AllowlistOn {
			return nil, problem(http.StatusConflict, errAskOff)
		}
		if err := allow(s.d.JoinLimits.asks, visitor(ctx)); err != nil {
			return nil, err
		}
		c, err := s.checkAsker(ctx, inst.ID, in.Body.Edition, in.Body.Name)
		switch {
		case err != nil:
			return nil, err
		case c.Status == "invalid":
			return nil, problem(http.StatusUnprocessableEntity, errAskInvalid)
		// GeyserMC does not know every gamertag, so only Java names are sure.
		case c.Status == "unknown" && in.Body.Edition == instances.EditionJava:
			return nil, problem(http.StatusUnprocessableEntity, errAskUnknown)
		case c.Status == "unchecked":
			return nil, problem(http.StatusBadGateway, errAskUnchecked)
		}
		code, err := secretCode()
		if err != nil {
			return nil, err
		}
		err = s.d.Store.AddJoinRequest(ctx, store.JoinRequest{
			InstanceID: inst.ID, Edition: in.Body.Edition, Name: c.Name, AccountID: c.ID, Message: tidyMessage(in.Body.Message),
			CodeHash: hashCode(code), CreatedAt: time.Now(),
		}, maxWaiting)
		switch {
		case errors.Is(err, store.ErrTooManyWaiting):
			return nil, problem(http.StatusConflict, errAskFull)
		case errors.Is(err, store.ErrAlreadyWaiting):
			return nil, problem(http.StatusConflict, errAskTwice)
		case err != nil:
			return nil, err
		}
		if s.d.Discord != nil {
			s.d.Discord.JoinRequest(inst.ID, c.Name)
		}
		out := &struct {
			Body struct {
				Code string `json:"code"`
			}
		}{}
		out.Body.Code = code
		return out, nil
	})

	huma.Register(api, op(huma.Operation{
		OperationID: "hideMyself", Method: http.MethodPut, Path: "/join/{token}/hidden",
		Summary: "Stay off the leaderboards, for someone who was let in", Errors: []int{404, 429},
	}), func(ctx context.Context, in *struct {
		JoinVisitor
		Body struct {
			Hidden bool `json:"hidden"`
		}
	}) (*publicJoinOutput, error) {
		inst, page, err := s.joinPage(ctx, in.Token)
		if err != nil {
			return nil, err
		}
		r, err := s.asked(ctx, inst.ID, in.Code)
		if err != nil {
			return nil, err
		}
		if r == nil || r.State != store.RequestApproved {
			return nil, errBadJoinLink
		}
		if acct := m.GameAccount(ctx, *r); acct != "" {
			if err := s.d.Store.HidePlayer(ctx, inst.ID, acct, in.Body.Hidden); err != nil {
				return nil, err
			}
		}
		return s.publicJoin(ctx, inst, page, r)
	})

	huma.Register(api, op(huma.Operation{
		OperationID: "downloadJoinModpack", Method: http.MethodGet, Path: "/join/{token}/modpack",
		Summary: "The uploaded modpack file, for those who may connect", Errors: []int{404, 429},
		Responses: map[string]*huma.Response{"200": {Description: "The .mrpack file", Content: map[string]*huma.MediaType{"application/octet-stream": {}}}},
	}), func(ctx context.Context, in *struct {
		Token string `path:"token" pattern:"^[A-Za-z0-9_-]{20,100}$"`
		Code  string `query:"code" maxLength:"100" doc:"The secret from asking, because a download link cannot send a header"`
	}) (*huma.StreamResponse, error) {
		inst, page, err := s.joinPage(ctx, in.Token)
		if err != nil {
			return nil, err
		}
		r, err := s.asked(ctx, inst.ID, in.Code)
		if err != nil {
			return nil, err
		}
		if !s.mayConnect(ctx, page, r) {
			return nil, errBadJoinLink
		}
		p, err := m.Modpack(ctx, inst.ID)
		if err != nil || p.Source != instances.SourceUpload {
			return nil, errBadJoinLink
		}
		name := strings.Map(func(r rune) rune {
			if strings.ContainsRune(`/\:*?"<>|`, r) || r < ' ' {
				return '-'
			}
			return r
		}, p.Name+" "+p.Version) + ".mrpack"
		return &huma.StreamResponse{Body: func(hc huma.Context) {
			hc.SetHeader("Content-Type", "application/octet-stream")
			hc.SetHeader("X-Content-Type-Options", "nosniff")
			hc.SetHeader("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
			if err := m.ModpackDownload(ctx, inst.ID, hc.BodyWriter()); err != nil {
				s.d.Log.Warn("send a modpack to a player", "instance", inst.ID, "err", err)
			}
		}}, nil
	})

	huma.Register(api, op(huma.Operation{
		OperationID: "getJoinPagePicture", Method: http.MethodGet, Path: "/join/{token}/{picture}",
		Summary: "The banner or icon on the page players see", Errors: []int{404, 429},
		Responses: map[string]*huma.Response{"200": {Description: "The picture", Content: map[string]*huma.MediaType{"image/png": {}, "image/jpeg": {}}}},
	}), func(ctx context.Context, in *struct {
		Token   string `path:"token" pattern:"^[A-Za-z0-9_-]{20,100}$"`
		Picture string `path:"picture" enum:"banner,icon"`
	}) (*pictureOutput, error) {
		inst, _, err := s.joinPage(ctx, in.Token)
		if err != nil {
			return nil, err
		}
		return s.lookPicture(ctx, inst.ID, in.Picture)
	})
}

// registerJoinPage adds the owner's side: the link, and answering requests.
func (s *Server) registerJoinPage(api huma.API) {
	s.registerJoinVisitors(api)
	m := s.d.Instances
	reg := func(op huma.Operation) huma.Operation {
		op.Security, op.Tags = sessionSecurity, []string{"Players"}
		return op
	}
	join := func(ctx context.Context, id string) (*joinOutput, error) {
		inst, err := m.Get(ctx, id)
		if err != nil {
			return nil, s.instErr(err)
		}
		page, err := s.d.Store.JoinPage(ctx, id)
		if err != nil {
			return nil, err
		}
		v, err := s.joinView(ctx, inst, page)
		return &joinOutput{Body: v}, err
	}

	huma.Register(api, reg(huma.Operation{
		OperationID: "getJoinPage", Method: http.MethodGet, Path: "/instances/{id}/join",
		Summary: "How players connect, and the link to share", Errors: []int{401, 403, 404},
	}), func(ctx context.Context, in *idPath) (*joinOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.View); err != nil {
			return nil, err
		}
		return join(ctx, in.ID)
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "setJoinPage", Method: http.MethodPut, Path: "/instances/{id}/join",
		Summary:     "Choose the address to show and turn the link on or off",
		Description: "Turning the link off makes it stop working for good; turning it on again makes a new one. What is left out stays as it is.",
		Errors:      []int{401, 403, 404, 422},
	}), func(ctx context.Context, in *struct {
		ID   string `path:"id"`
		Body struct {
			Place       string `json:"place" enum:"home,internet,tunnel,tailscale" doc:"internet and tunnel are the same choice: while the server uses the tunnel, that is the address for everyone"`
			Link        bool   `json:"link"`
			ShowAddress *bool  `json:"showAddress,omitempty" doc:"Show everyone with the link how to connect"`
			ExpiresDays *int   `json:"expiresDays,omitempty" minimum:"0" maximum:"365" doc:"Days from now after which the link stops working; 0 for never"`
		}
	}) (*joinOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.Settings); err != nil {
			return nil, err
		}
		if _, err := m.Get(ctx, in.ID); err != nil {
			return nil, s.instErr(err)
		}
		page, err := s.d.Store.JoinPage(ctx, in.ID)
		if err != nil {
			return nil, err
		}
		if page.ExpiresAt != nil && !page.ExpiresAt.After(time.Now()) {
			page.Token, page.ExpiresAt = "", nil // a link that ran out never comes back
		}
		if page.Place = in.Body.Place; page.Place == "tunnel" {
			page.Place = "internet"
		}
		if in.Body.ShowAddress != nil {
			page.ShowAddress = *in.Body.ShowAddress
		}
		if d := in.Body.ExpiresDays; d != nil {
			page.ExpiresAt = nil
			if *d > 0 {
				t := time.Now().AddDate(0, 0, *d)
				page.ExpiresAt = &t
			}
		}
		switch {
		case !in.Body.Link:
			page.Token, page.ExpiresAt = "", nil
		case page.Token == "":
			if page.Token, err = secretCode(); err != nil {
				return nil, err
			}
		}
		if err := s.d.Store.SetJoinPage(ctx, page); err != nil {
			return nil, err
		}
		s.audit(ctx, "instance.join_page", "instance:"+in.ID, map[string]any{"place": page.Place, "link": in.Body.Link, "showAddress": page.ShowAddress})
		return join(ctx, in.ID)
	})

	type requestsOutput struct {
		Body struct {
			Requests     []JoinRequestView `json:"requests"`
			HasAllowlist bool              `json:"hasAllowlist"`
			AllowlistOn  bool              `json:"allowlistOn" doc:"While false, people who were not let in can join too"`
		}
	}
	list := func(ctx context.Context, id string) (*requestsOutput, error) {
		all, err := s.d.Store.JoinRequests(ctx, id)
		if err != nil {
			return nil, err
		}
		rules, err := m.JoinRules(ctx, id)
		if err != nil {
			return nil, s.instErr(err)
		}
		out := &requestsOutput{}
		out.Body.HasAllowlist, out.Body.AllowlistOn = rules.HasAllowlist, rules.AllowlistOn
		out.Body.Requests = make([]JoinRequestView, len(all))
		for i, r := range all {
			out.Body.Requests[i] = JoinRequestView{ID: r.ID, Edition: r.Edition, Name: r.Name, AccountID: r.AccountID,
				Checked: r.AccountID != "" || r.Edition == "", Message: r.Message, State: r.State, CreatedAt: r.CreatedAt, DecidedAt: r.DecidedAt, DecidedBy: r.DecidedBy}
		}
		return out, nil
	}

	huma.Register(api, reg(huma.Operation{
		OperationID: "listJoinRequests", Method: http.MethodGet, Path: "/instances/{id}/join/requests",
		Summary: "People who asked to join", Errors: []int{401, 403, 404},
	}), func(ctx context.Context, in *idPath) (*requestsOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.Friends); err != nil {
			return nil, err
		}
		return list(ctx, in.ID)
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "answerJoinRequest", Method: http.MethodPost, Path: "/instances/{id}/join/requests/{request}",
		Summary: "Let someone in, or not", Description: "Letting someone in puts them on the whitelist, also while the server sleeps.",
		Errors: []int{401, 403, 404, 409, 422, 502},
	}), func(ctx context.Context, in *struct {
		ID      string `path:"id"`
		Request int64  `path:"request"`
		Body    struct {
			Approve bool `json:"approve"`
		}
	}) (*requestsOutput, error) {
		cur, _, err := s.authorize(ctx, in.ID, rbac.Friends)
		if err != nil {
			return nil, err
		}
		r, err := s.d.Store.JoinRequest(ctx, in.ID, in.Request)
		if errors.Is(err, store.ErrNotFound) || err == nil && r.State != store.RequestWaiting {
			return nil, problem(http.StatusConflict, errAskAnswered)
		}
		if err != nil {
			return nil, err
		}
		state, action := store.RequestDeclined, "player.decline"
		if in.Body.Approve {
			state, action = store.RequestApproved, "player.approve"
			// First the whitelist: if that fails, the request keeps waiting.
			if err := m.Admit(context.WithoutCancel(ctx), r); err != nil {
				return nil, s.instErr(err)
			}
		}
		err = s.d.Store.AnswerJoinRequest(context.WithoutCancel(ctx), in.ID, r.ID, state, cur.User.Username, time.Now())
		if errors.Is(err, store.ErrNotFound) {
			return nil, problem(http.StatusConflict, errAskAnswered)
		}
		if err != nil {
			return nil, err
		}
		s.audit(ctx, action, "instance:"+in.ID, map[string]any{"player": r.Name})
		return list(ctx, in.ID)
	})
}
