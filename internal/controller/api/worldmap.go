// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"bytes"
	"context"
	"crypto/rand"
	_ "embed"
	"errors"
	"fmt"
	"net/http"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/chi/v5"

	"github.com/azzzooiho/hearthkeep/internal/controller/auth"
	"github.com/azzzooiho/hearthkeep/internal/controller/instances"
	"github.com/azzzooiho/hearthkeep/internal/controller/rbac"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
)

// The live map is a website made by a plugin, so the panel does not trust
// it: the browser shows it as if it came from another website ("sandbox"),
// without the panel's cookies and without access to the page around it.
// Such a frame sends no session either, so its address holds a ticket.

// MapPath is where the maps are, outside the API's own path so that a
// public link is short.
const MapPath = "/map/"

const (
	mapTicketAge = 12 * time.Hour
	maxTickets   = 2000
	mapScript    = "hk.js"
)

// mapCSP: 'self' is the panel's address. The website needs workers made
// from its own scripts (blob:) and styles in its elements.
const mapCSP = "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; " +
	"connect-src 'self'; font-src 'self'; worker-src blob:; manifest-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'self'; " +
	"sandbox allow-scripts allow-pointer-lock"

//go:embed mapframe.js
var mapFrame []byte

type mapTicket struct {
	instance string
	who      *auth.Current
	until    time.Time
}

type mapTickets struct {
	mu   sync.Mutex
	list map[string]mapTicket
}

func (t *mapTickets) add(instance string, who *auth.Current) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := time.Now()
	if t.list == nil {
		t.list = map[string]mapTicket{}
	}
	var oldest string
	for k, v := range t.list {
		if now.After(v.until) {
			delete(t.list, k)
		} else if oldest == "" || v.until.Before(t.list[oldest].until) {
			oldest = k
		}
	}
	if len(t.list) >= maxTickets {
		delete(t.list, oldest)
	}
	key := rand.Text()
	t.list[key] = mapTicket{instance: instance, who: who, until: now.Add(mapTicketAge)}
	return key
}

func (t *mapTickets) get(key string) (mapTicket, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	v, ok := t.list[key]
	return v, ok && time.Now().Before(v.until)
}

// MapView is what everyone who sees a server knows about its live map.
type MapView struct {
	Enabled bool   `json:"enabled"`
	Ready   bool   `json:"ready" doc:"There is something to see"`
	Path    string `json:"path,omitempty" doc:"Where to show the map from, for 12 hours. Show it in a sandboxed frame."`
}

// MapSettingsView is the owner's side of the live map.
type MapSettingsView struct {
	Tool        ToolView `json:"tool"`
	Enabled     bool     `json:"enabled"`
	IdleOnly    bool     `json:"idleOnly" doc:"Only draw while nobody plays"`
	ShowPlayers bool     `json:"showPlayers"`
	Hidden      []string `json:"hidden" doc:"Account IDs of players who are not shown"`
	PublicPath  string   `json:"publicPath,omitempty" doc:"The public link, after the panel's address; absent while it is off"`
	DiskBytes   int64    `json:"diskBytes" doc:"What the map takes now"`
	ExpectBytes int64    `json:"expectBytes" doc:"What a map of everything explored so far takes, about"`
	FreeBytes   int64    `json:"freeBytes"`
}

type mapSettingsOutput struct{ Body MapSettingsView }

type mapSettingsInput struct {
	ID   string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$" doc:"Instance ID"`
	Body struct {
		Enabled     bool     `json:"enabled"`
		IdleOnly    bool     `json:"idleOnly"`
		ShowPlayers bool     `json:"showPlayers"`
		Hidden      []string `json:"hidden" maxItems:"500"`
		Public      bool     `json:"public" doc:"Anyone with the link who can reach the panel may see the map"`
		NewLink     bool     `json:"newLink,omitempty" doc:"Replace the public link, so that the old one stops working"`
		Accept      bool     `json:"accept,omitempty" doc:"Agree to downloading Minecraft's textures from Mojang; needed to turn the map on"`
	}
}

func (s *Server) mapSettingsNow(ctx context.Context, id string) (*mapSettingsOutput, error) {
	st, err := s.d.Instances.Map(ctx, id)
	if err != nil {
		return nil, s.instErr(err)
	}
	v := MapSettingsView{
		Tool: toolView(st.Tool), Enabled: st.Enabled, IdleOnly: st.IdleOnly, ShowPlayers: st.ShowPlayers, Hidden: st.Hidden,
		DiskBytes: st.DiskBytes, ExpectBytes: st.ExpectBytes, FreeBytes: st.FreeBytes,
	}
	if st.Token != "" {
		v.PublicPath = MapPath + st.Token + "/"
	}
	return &mapSettingsOutput{Body: v}, nil
}

func (s *Server) registerWorldMap(api huma.API, r chi.Router) {
	tags := []string{"Instances"}
	op := func(id, method, p, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: "/instances/{id}/map" + p, Tags: tags, Security: sessionSecurity, Summary: summary, Errors: []int{401, 403, 404, 409, 422, 502}}
	}
	m := s.d.Instances

	huma.Register(api, op("getMap", http.MethodGet, "", "The live map of a server's world"),
		func(ctx context.Context, in *idPath) (*struct{ Body MapView }, error) {
			cur, _, err := s.authorize(ctx, in.ID, rbac.View)
			if err != nil {
				return nil, err
			}
			on, ready, err := m.MapReady(ctx, in.ID)
			if err != nil {
				return nil, s.instErr(err)
			}
			out := &struct{ Body MapView }{MapView{Enabled: on, Ready: ready}}
			if ready {
				out.Body.Path = MapPath + s.tickets.add(in.ID, cur) + "/"
			}
			return out, nil
		})
	huma.Register(api, op("getMapSettings", http.MethodGet, "/settings", "Settings of the live map"),
		func(ctx context.Context, in *idPath) (*mapSettingsOutput, error) {
			if _, _, err := s.authorize(ctx, in.ID, rbac.Performance); err != nil {
				return nil, err
			}
			return s.mapSettingsNow(ctx, in.ID)
		})
	huma.Register(api, op("setMapSettings", http.MethodPut, "/settings", "Change the live map, or turn it on or off"),
		func(ctx context.Context, in *mapSettingsInput) (*mapSettingsOutput, error) {
			cur, _, err := s.authorize(ctx, in.ID, rbac.Performance)
			if err != nil {
				return nil, err
			}
			b := in.Body
			if err := m.SetMap(ctx, in.ID, instances.MapSettings{
				Enabled: b.Enabled, IdleOnly: b.IdleOnly, ShowPlayers: b.ShowPlayers, Hidden: b.Hidden, Public: b.Public, Renew: b.NewLink, Accept: b.Accept,
			}, cur.User.Username); err != nil {
				return nil, s.modErr(err)
			}
			s.audit(ctx, "map.settings", "instance:"+in.ID, map[string]any{"on": b.Enabled, "public": b.Enabled && b.Public})
			return s.mapSettingsNow(ctx, in.ID)
		})
	huma.Register(api, op("deleteMap", http.MethodDelete, "", "Delete the drawn map from the disk"),
		func(ctx context.Context, in *idPath) (*mapSettingsOutput, error) {
			if _, _, err := s.authorize(ctx, in.ID, rbac.Performance); err != nil {
				return nil, err
			}
			if err := m.DeleteMap(ctx, in.ID); err != nil {
				return nil, s.instErr(err)
			}
			s.audit(ctx, "map.delete", "instance:"+in.ID, nil)
			return s.mapSettingsNow(ctx, in.ID)
		})
	r.Get(MapPath+"{ticket}/*", s.serveMap)
}

// mapOf finds the server behind the ticket or public link in an address.
func (s *Server) mapOf(ctx context.Context, key string) (string, error) {
	if t, ok := s.tickets.get(key); ok {
		// Signing out or losing access closes the map too.
		if !s.stillCan(ctx, t.who, t.instance, rbac.View) {
			return "", store.ErrNotFound
		}
		on, _, err := s.d.Instances.MapReady(ctx, t.instance)
		if err == nil && !on {
			err = store.ErrNotFound
		}
		return t.instance, err
	}
	return s.d.Instances.MapByToken(ctx, key)
}

const maxMapIndex = 1 << 20

var mapTypes = map[string]string{
	".html": "text/html; charset=utf-8", ".js": "text/javascript; charset=utf-8", ".css": "text/css; charset=utf-8",
	".json": "application/json", ".png": "image/png", ".jpg": "image/jpeg", ".webp": "image/webp", ".svg": "image/svg+xml",
	".ttf": "font/ttf", ".woff": "font/woff", ".woff2": "font/woff2",
}

func (s *Server) serveMap(w http.ResponseWriter, r *http.Request) {
	ctx, h := r.Context(), w.Header()
	h.Set("Content-Security-Policy", mapCSP)
	h.Set("X-Frame-Options", "SAMEORIGIN")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Robots-Tag", "noindex")
	h.Set("Cache-Control", "private, no-cache")
	// The sandbox makes the page a stranger to its own files.
	h.Set("Access-Control-Allow-Origin", "*")
	id, err := s.mapOf(ctx, chi.URLParam(r, "ticket"))
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) && !errors.Is(err, instances.ErrNotFound) {
			s.d.Log.Error("live map", "err", err)
		}
		http.Error(w, "This map is not available. Open it again from the panel, or ask for a new link.", http.StatusNotFound)
		return
	}
	name := chi.URLParam(r, "*")
	switch name {
	case "":
		name = "index.html"
	case mapScript:
		h.Set("Content-Type", mapTypes[".js"])
		_, _ = w.Write(mapFrame)
		return
	}
	if rest, ok := strings.CutPrefix(name, "maps/"); ok {
		// The file on the disk is old and has the hidden players.
		if mapID, rest, _ := strings.Cut(rest, "/"); strings.HasPrefix(rest, "live/players") {
			b, err := s.d.Instances.MapPlayers(ctx, id, mapID)
			if err != nil {
				http.Error(w, "not available", http.StatusBadGateway)
				return
			}
			h.Set("Cache-Control", "no-store")
			h.Set("Content-Type", "application/json")
			_, _ = w.Write(b) //nolint:gosec // JSON, in the map's sandbox
			return
		}
	}
	f, err := s.d.Instances.FindMapFile(ctx, id, name)
	if err != nil {
		if strings.Contains(name, "/tiles/") {
			w.WriteHeader(http.StatusNoContent) // not drawn yet
			return
		}
		http.NotFound(w, r)
		return
	}
	ct, ok := mapTypes[path.Ext(name)]
	if !ok {
		ct = "application/octet-stream"
	}
	h.Set("Content-Type", ct)
	etag := fmt.Sprintf(`"%x-%x"`, f.ModTime.UnixNano(), f.Size)
	h.Set("ETag", etag)
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	if f.Gzip {
		h.Set("Content-Encoding", "gzip")
	}
	if name == "index.html" {
		// It is read into memory, and a plugin could have written it.
		if f.Size > maxMapIndex {
			http.Error(w, "not available", http.StatusBadGateway)
			return
		}
		var buf bytes.Buffer
		if err := s.d.Instances.SendMapFile(ctx, id, f, &buf); err != nil {
			http.Error(w, "not available", http.StatusBadGateway)
			return
		}
		_, _ = w.Write(bytes.Replace(buf.Bytes(), []byte("<head>"), []byte(`<head><script src="`+mapScript+`"></script>`), 1))
		return
	}
	if err := s.d.Instances.SendMapFile(ctx, id, f, w); err != nil {
		s.d.Log.Debug("live map", "instance", id, "file", name, "err", err)
		// Part of the file may be out already; do not pretend it is whole.
		panic(http.ErrAbortHandler)
	}
}
