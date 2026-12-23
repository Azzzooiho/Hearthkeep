// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/azzzooiho/hearthkeep/internal/controller/httpx"
	"github.com/azzzooiho/hearthkeep/internal/controller/instances"
	"github.com/azzzooiho/hearthkeep/internal/controller/rbac"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/say"
)

// LookView is how a server looks, with the game's defaults filled in.
type LookView struct {
	Tagline string `json:"tagline" doc:"Empty for the game's own"`
	Accent  string `json:"accent" doc:"A color as #rrggbb"`
	Banner  string `json:"banner" doc:"A drawn scene, or own"`
	Icon    string `json:"icon" doc:"A drawn icon, or own"`
	Game    string `json:"game" doc:"The game's own scene, which also picks the default tagline"`
	Version int64  `json:"version" doc:"Changes when the pictures do"`
}

// ServerListView is what the game's own server list shows.
type ServerListView struct {
	Icon    bool   `json:"icon" doc:"The game shows a picture that can be set"`
	Message bool   `json:"message" doc:"The game shows a text that can be set"`
	HasIcon bool   `json:"hasIcon" doc:"There is a picture already"`
	Current string `json:"current,omitempty" doc:"The text it shows now"`
}

type lookInput struct {
	ID   string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$" doc:"Instance ID"`
	Body struct {
		Tagline     string `json:"tagline" maxLength:"400"`
		Accent      string `json:"accent" maxLength:"7" doc:"Empty for the game's own"`
		Banner      string `json:"banner" maxLength:"20" doc:"Empty for the game's own"`
		Icon        string `json:"icon" maxLength:"20" doc:"Empty for the game's own"`
		BannerImage []byte `json:"bannerImage,omitempty" doc:"A new picture (PNG or JPEG), when banner is own"`
		IconImage   []byte `json:"iconImage,omitempty" doc:"A new picture (PNG or JPEG), when icon is own"`
		ListIcon    []byte `json:"listIcon,omitempty" doc:"Also becomes the icon in the game's server list; 64 by 64 pixels"`
		ListMessage string `json:"listMessage,omitempty" maxLength:"400" doc:"Also becomes the text in the game's server list"`
	}
}

type pictureOutput struct {
	ContentType  string `header:"Content-Type"`
	CacheControl string `header:"Cache-Control"`
	Body         []byte
}

func lookView(l instances.Look) LookView {
	v := LookView{Tagline: l.Tagline, Accent: l.Accent, Banner: l.Banner, Icon: l.Icon, Game: l.Game}
	if !l.UpdatedAt.IsZero() {
		v.Version = l.UpdatedAt.UnixMilli()
	}
	return v
}

func (s *Server) lookPicture(ctx context.Context, id, which string) (*pictureOutput, error) {
	b, ct, err := s.d.Instances.LookPicture(ctx, id, store.LookImage(which))
	if errors.Is(err, store.ErrNotFound) {
		return nil, problem(http.StatusNotFound, errNoPicture)
	}
	if err != nil {
		return nil, err
	}
	// The address changes with the picture (?v=).
	return &pictureOutput{ContentType: ct, CacheControl: "private, max-age=31536000, immutable", Body: b}, nil
}

var errNoPicture = say.New("this server has no picture of its own")

func (s *Server) registerLook(api huma.API) {
	tags := []string{"Instances"}
	picture := map[string]*huma.Response{"200": {
		Description: "The picture",
		Content:     map[string]*huma.MediaType{"image/png": {}, "image/jpeg": {}},
	}}
	huma.Register(api, huma.Operation{
		OperationID: "getServerList", Method: http.MethodGet, Path: "/instances/{id}/look/server-list", Tags: tags, Security: sessionSecurity,
		Summary: "What the game's own server list shows", Errors: []int{401, 403, 404},
	}, func(ctx context.Context, in *idPath) (*struct{ Body ServerListView }, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.Settings); err != nil {
			return nil, err
		}
		l, err := s.d.Instances.ServerList(ctx, in.ID)
		if err != nil {
			return nil, s.instErr(err)
		}
		return &struct{ Body ServerListView }{ServerListView(l)}, nil
	})
	huma.Register(api, huma.Operation{
		OperationID: "setLook", Method: http.MethodPut, Path: "/instances/{id}/look", Tags: tags, Security: sessionSecurity,
		Summary: "Change a server's banner, icon, color and tagline", Errors: []int{401, 403, 404, 409, 422},
	}, func(ctx context.Context, in *lookInput) (*struct{ Body LookView }, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.Settings); err != nil {
			return nil, err
		}
		b := in.Body
		err := s.d.Instances.SetLook(ctx, in.ID, instances.LookChange{
			Tagline: b.Tagline, Accent: b.Accent, Banner: b.Banner, Icon: b.Icon,
			BannerImage: b.BannerImage, IconImage: b.IconImage, ListIcon: b.ListIcon, ListMessage: b.ListMessage,
		})
		if err != nil {
			return nil, s.instErr(err)
		}
		s.audit(ctx, "instance.look", "instance:"+in.ID, map[string]any{"serverList": b.ListIcon != nil || b.ListMessage != ""})
		inst, err := s.d.Instances.Get(ctx, in.ID)
		if err != nil {
			return nil, s.instErr(err)
		}
		l, err := s.d.Instances.Look(ctx, inst)
		if err != nil {
			return nil, err
		}
		return &struct{ Body LookView }{lookView(l)}, nil
	})
	huma.Register(api, huma.Operation{
		OperationID: "getLookPicture", Method: http.MethodGet, Path: "/instances/{id}/look/{picture}", Tags: tags, Security: sessionSecurity,
		Summary: "A server's own banner or icon", Errors: []int{401, 403, 404}, Responses: picture,
	}, func(ctx context.Context, in *struct {
		ID      string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$" doc:"Instance ID"`
		Picture string `path:"picture" enum:"banner,icon"`
	}) (*pictureOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.View); err != nil {
			return nil, err
		}
		return s.lookPicture(ctx, in.ID, in.Picture)
	})
	huma.Register(api, huma.Operation{
		OperationID: "getJoinPagePicture", Method: http.MethodGet, Path: "/join/{token}/{picture}",
		Summary: "The banner or icon on the page players see", Tags: []string{"Players"}, Errors: []int{404, 429}, Responses: picture,
	}, func(ctx context.Context, in *struct {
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

// joinPage finds the server a player's link belongs to. Wrong links count
// towards a limit of their own: opening the page must not use up sign-in
// tries.
func (s *Server) joinPage(ctx context.Context, token string) (store.Instance, store.JoinPage, error) {
	key := "join:" + httpx.Info(ctx).IP
	if ok, wait := s.d.Limiter.Allow(key, key); !ok {
		return store.Instance{}, store.JoinPage{}, tooMany(wait)
	}
	page, err := s.d.Store.JoinPageByToken(ctx, token)
	if errors.Is(err, store.ErrNotFound) {
		s.d.Limiter.Failure(key)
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
