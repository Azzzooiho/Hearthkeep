// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"bytes"
	"errors"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"
)

const notBuiltPage = `<!doctype html><html><head><meta charset="utf-8"><title>Hearthkeep</title></head>
<body style="font-family:sans-serif;max-width:40rem;margin:4rem auto">
<h1>Hearthkeep</h1><p>The web UI was not included in this build. Run <code>make web</code> and rebuild,
or install a release package. The API is available at <code>/api/v1</code>.</p></body></html>`

// spaHandler serves the embedded UI. Unknown paths that look like client
// routes get index.html so deep links work. Hashed assets are cached for a
// year; everything else is never cached so upgrades take effect immediately.
func spaHandler(files fs.FS) http.Handler {
	index, err := fs.ReadFile(files, "index.html")
	if err != nil {
		index = nil
	}
	modTime := time.Now()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if index == nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(notBuiltPage))
			return
		}
		p := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if p != "" && p != "index.html" {
			f, err := files.Open(p)
			if err == nil {
				st, statErr := f.Stat()
				_ = f.Close()
				if statErr == nil && !st.IsDir() {
					if strings.HasPrefix(p, "assets/") {
						w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
					} else {
						// Fixed names, such as sw.js: always ask for the current one.
						w.Header().Set("Cache-Control", "no-cache")
					}
					if path.Ext(p) == ".webmanifest" {
						w.Header().Set("Content-Type", "application/manifest+json")
					}
					http.ServeFileFS(w, r, files, p) //nolint:gosec // p is cleaned and files is an fs.FS, which rejects ".." paths
					return
				}
			} else if !errors.Is(err, fs.ErrNotExist) {
				http.Error(w, "internal error", http.StatusInternalServerError)
				return
			}
			// Missing file with an extension: a real 404, not the app.
			if path.Ext(p) != "" {
				http.NotFound(w, r)
				return
			}
		}
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		http.ServeContent(w, r, "index.html", modTime, bytes.NewReader(index))
	})
}
