// SPDX-License-Identifier: AGPL-3.0-or-later

package mods

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGeyserMC(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/projects/Floodgate/versions":
			_, _ = w.Write([]byte(`{"result":[{"platformDependencies":{"PAPER":["26.1.2","26.2"]}}]}`))
		case "/v2/projects/floodgate/versions/latest/builds/latest":
			_, _ = w.Write([]byte(`{"project_id":"floodgate","version":"2.2.5","build":140,"time":"2026-12-01T00:00:00.000Z","channel":"default","downloads":{"spigot":{"name":"floodgate-spigot.jar","sha256":"AB12"}}}`))
		case "/v2/projects/floodgate/versions/2.2.5":
			_, _ = w.Write([]byte(`{"version":"2.2.5","builds":[138,139,140]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	s := NewGeyserMC(srv.URL, srv.URL, srv.Client())
	ctx := context.Background()
	paper := Target{GameVersion: "26.2", ModrinthLoaders: []string{"paper", "spigot", "bukkit"}}
	vs, err := s.Versions(ctx, "floodgate", paper)
	if err != nil || len(vs) != 3 {
		t.Fatalf("%+v %v", vs, err)
	}
	v, ok := Latest(vs)
	if !ok || v.ID != "2.2.5-b140" || v.File.SHA256 != "ab12" || v.File.URL != srv.URL+"/v2/projects/floodgate/versions/2.2.5/builds/140/downloads/spigot" {
		t.Fatalf("%+v", v)
	}
	if vs[1].ID != "2.2.5-b139" {
		t.Errorf("older builds: %+v", vs[1])
	}
	paper.GameVersion = "26.9"
	if vs, err := s.Versions(ctx, "floodgate", paper); err != nil || len(vs) != 0 {
		t.Errorf("a version that is not listed: %+v %v", vs, err)
	}
	if vs, err := s.Versions(ctx, "floodgate", Target{ModrinthLoaders: []string{"fabric"}}); err != nil || len(vs) != 0 {
		t.Errorf("fabric: %+v %v", vs, err)
	}
	if _, err := s.Versions(ctx, "../x", paper); err == nil {
		t.Error("unknown project accepted")
	}
}
