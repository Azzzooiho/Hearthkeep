// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/azzzooiho/hearthkeep/internal/controller/api"
	"github.com/azzzooiho/hearthkeep/internal/controller/httpx"
)

const (
	// joinEntry is the join page in the built web UI.
	joinEntry = "join.html"
	// joinBody is far more than a name and a short message need.
	joinBody = 8 << 10
)

// joinSiteHandler is the public join page's website. It has its own page,
// the few files that page needs, and its own small API; every other address
// is unknown to it. The panel is not in here at all.
func joinSiteHandler(ui fs.FS, joinAPI http.Handler) http.Handler {
	r := chi.NewRouter()
	r.Use(
		// No proxy is trusted: visitors come straight to this port.
		httpx.Resolver{}.Middleware,
		httpx.SecurityHeaders,
		func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("X-Robots-Tag", "noindex, nofollow")
				r.Body = http.MaxBytesReader(w, r.Body, joinBody)
				next.ServeHTTP(w, r)
			})
		},
		middleware.Recoverer,
	)
	r.Route(api.Prefix, func(sr chi.Router) {
		sr.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Cache-Control", "no-store")
				next.ServeHTTP(w, r)
			})
		})
		sr.Mount("/", joinAPI)
	})
	built := time.Now()
	page, err := fs.ReadFile(ui, joinEntry)
	// An address without the code at the end is only half a link. It gets the
	// same page, which says so; it asks nothing and knows no server.
	for _, p := range []string{"/", "/join", "/join/"} {
		r.Get(p, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-cache")
			w.WriteHeader(http.StatusNotFound)
			if err != nil {
				_, _ = w.Write([]byte(notBuiltPage))
				return
			}
			_, _ = w.Write(page)
		})
	}
	r.Get("/join/{token}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if err != nil {
			_, _ = w.Write([]byte(notBuiltPage))
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeContent(w, r, joinEntry, built, bytes.NewReader(page))
	})
	for _, f := range joinFiles(ui) {
		r.Get("/"+f, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "public, max-age=86400")
			http.ServeFileFS(w, r, ui, f)
		})
	}
	return r
}

// joinFiles lists the files the join page loads, from the build's own list.
func joinFiles(ui fs.FS) []string {
	out := []string{"favicon.svg", "theme.js"}
	b, err := fs.ReadFile(ui, ".vite/manifest.json")
	if err != nil {
		return out
	}
	var list map[string]struct {
		File    string   `json:"file"`
		CSS     []string `json:"css"`
		Assets  []string `json:"assets"`
		Imports []string `json:"imports"`
		Dynamic []string `json:"dynamicImports"`
	}
	if json.Unmarshal(b, &list) != nil {
		return out
	}
	seen := map[string]bool{}
	var add func(key string)
	add = func(key string) {
		e, ok := list[key]
		if !ok || seen[key] {
			return
		}
		seen[key] = true
		out = append(append(append(out, e.File), e.CSS...), e.Assets...)
		for _, k := range append(e.Imports, e.Dynamic...) {
			add(k)
		}
	}
	add(joinEntry)
	return out
}
