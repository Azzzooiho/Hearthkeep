// SPDX-License-Identifier: AGPL-3.0-or-later

package mods

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// serve answers each path prefix with a fixed body and records requests.
func serve(t *testing.T, routes map[string]string) (*httptest.Server, *[]*http.Request) {
	t.Helper()
	var reqs []*http.Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(strings.NewReader(string(body)))
		reqs = append(reqs, r)
		best := ""
		for p := range routes {
			if strings.HasPrefix(r.URL.Path, p) && len(p) > len(best) {
				best = p
			}
		}
		if best == "" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(routes[best]))
	}))
	t.Cleanup(srv.Close)
	return srv, &reqs
}

// Trimmed from live answers (December 2026).
const modrinthSearch = `{"hits":[{"project_id":"gvQqBUqZ","project_type":"mod","slug":"lithium","author":"jellysquid3",
"title":"Lithium","description":"No-compromises game logic optimization mod","downloads":153114002,
"icon_url":"https://cdn.modrinth.com/data/gvQqBUqZ/icon.webp"}],"offset":0,"limit":2,"total_hits":17}`

const modrinthVersions = `[{"game_versions":["1.21.1"],"loaders":["fabric","quilt"],"id":"OLD","project_id":"gvQqBUqZ",
"name":"Lithium 0.15.3","version_number":"mc1.21.1-0.15.3-fabric","date_published":"2026-05-01T00:00:00Z","version_type":"release",
"files":[{"hashes":{"sha1":"aa","sha512":"bb"},"url":"https://cdn.modrinth.com/old.jar","filename":"old.jar","primary":true,"size":1}],"dependencies":[]},
{"game_versions":["1.21.1"],"loaders":["fabric","quilt"],"id":"N08Z8wog","project_id":"gvQqBUqZ","name":"Lithium 0.15.4 for Fabric",
"version_number":"mc1.21.1-0.15.4-fabric","date_published":"2026-06-27T17:11:51.297165Z","version_type":"release",
"files":[{"id":"5xthAQGD","hashes":{"sha1":"7d82a004403b7780d4443d8e40361a55cfd0ae63","sha512":"182064b0"},
"url":"https://cdn.modrinth.com/data/gvQqBUqZ/versions/N08Z8wog/lithium-fabric-0.15.4%2Bmc1.21.1.jar",
"filename":"lithium-fabric-0.15.4+mc1.21.1.jar","primary":true,"size":797454,"file_type":null}],
"dependencies":[{"project_id":"P7dR8mSH","version_id":null,"dependency_type":"required"},{"project_id":"X","dependency_type":"incompatible"}]}]`

func TestModrinth(t *testing.T) {
	srv, reqs := serve(t, map[string]string{"/v2/search": modrinthSearch, "/v2/project/gvQqBUqZ/version": modrinthVersions})
	s := NewModrinth(srv.URL, nil)
	tg := Target{GameVersion: "1.21.1", ModrinthType: "mod", ModrinthLoaders: []string{"fabric"}}
	ps, total, err := s.Search(context.Background(), "lithium", tg, 0, 20)
	if err != nil || total != 17 || len(ps) != 1 || ps[0].ID != "gvQqBUqZ" || ps[0].PageURL != "https://modrinth.com/mod/lithium" {
		t.Fatalf("search: %v %d %+v", err, total, ps)
	}
	var facets [][]string
	if err := json.Unmarshal([]byte((*reqs)[0].URL.Query().Get("facets")), &facets); err != nil {
		t.Fatal(err)
	}
	if want := `[["project_type:mod"],["categories:fabric"],["versions:1.21.1"],["server_side:required","server_side:optional"]]`; mustJSON(facets) != want {
		t.Fatalf("facets %s", mustJSON(facets))
	}
	if !strings.Contains((*reqs)[0].Header.Get("User-Agent"), "Hearthkeep/") {
		t.Fatalf("user agent %q", (*reqs)[0].Header.Get("User-Agent"))
	}
	vs, err := s.Versions(context.Background(), "gvQqBUqZ", tg)
	if err != nil || len(vs) != 2 {
		t.Fatalf("versions: %v %+v", err, vs)
	}
	v := vs[0] // newest first
	if v.ID != "N08Z8wog" || v.File.Name != "lithium-fabric-0.15.4+mc1.21.1.jar" || v.File.SHA512 != "182064b0" || v.Name != "mc1.21.1-0.15.4-fabric" {
		t.Fatalf("version %+v", v)
	}
	if len(v.Deps) != 1 || v.Deps[0] != (Dependency{ProjectID: "P7dR8mSH", Required: true}) {
		t.Fatalf("deps %+v", v.Deps)
	}
	q := (*reqs)[1].URL.Query()
	if q.Get("loaders") != `["fabric"]` || q.Get("game_versions") != `["1.21.1"]` {
		t.Fatalf("version query %v", q)
	}
}

// TestModrinthBestBuild: BlueMap's Spigot build came a minute after the one
// for Paper.
func TestModrinthBestBuild(t *testing.T) {
	one := func(id, at, loaders string) string {
		return `{"id":"` + id + `","version_number":"` + id + `","version_type":"release","date_published":"` + at + `","loaders":[` + loaders + `],"files":[{"url":"u","filename":"f","hashes":{"sha512":"x"}}]}`
	}
	srv, _ := serve(t, map[string]string{"/v2/project/p/version": "[" + strings.Join([]string{
		one("5.31-spigot", "2026-12-09T12:31:51Z", `"spigot"`),
		one("5.31-paper", "2026-12-09T12:30:27Z", `"folia","paper","purpur"`),
		one("5.30-paper", "2026-12-02T17:35:51Z", `"paper"`),
	}, ",") + "]"})
	for want, loaders := range map[string][]string{"5.31-paper": {"purpur", "paper", "spigot", "bukkit"}, "5.31-spigot": {"spigot", "paper"}} {
		vs, err := NewModrinth(srv.URL, nil).Versions(context.Background(), "p", Target{ModrinthLoaders: loaders})
		if err != nil || len(vs) != 3 || vs[0].ID != want || vs[2].ID != "5.30-paper" {
			t.Errorf("%v: %v %+v", loaders, err, vs)
		}
	}
}

const hangarVersions = `{"pagination":{"count":2},"result":[
{"id":36000,"projectId":31,"name":"5.13.2","createdAt":"2026-12-01T00:00:00Z","channel":{"name":"Release"},
"downloads":{"PAPER":{"fileInfo":{"name":"ViaVersion-5.13.2.jar","sizeBytes":6623521,"sha256Hash":"e4e5"},"externalUrl":null,
"downloadUrl":"https://hangarcdn.papermc.io/plugins/ViaVersion/ViaVersion/versions/5.13.2/PAPER/ViaVersion-5.13.2.jar"}},
"pluginDependencies":{"PAPER":[{"name":"ViaBackwards","projectId":12,"required":false,"externalUrl":null},{"name":"Ext","projectId":null,"required":true}]}},
{"id":35000,"projectId":31,"name":"5.13.1","createdAt":"2026-11-01T00:00:00Z","channel":{"name":"Snapshot"},
"downloads":{"PAPER":{"fileInfo":null,"externalUrl":"https://example.org/v.jar","downloadUrl":null}}}]}`

func TestHangar(t *testing.T) {
	srv, reqs := serve(t, map[string]string{"/api/v1/projects/31/versions": hangarVersions})
	s := NewHangar(srv.URL, nil)
	vs, err := s.Versions(context.Background(), "31", Target{GameVersion: "1.21.4", HangarPlatform: "PAPER"})
	if err != nil || len(vs) != 2 {
		t.Fatalf("%v %+v", err, vs)
	}
	if vs[0].File.SHA256 != "e4e5" || vs[0].Channel != "release" || vs[0].Unavailable != "" || len(vs[0].Deps) != 1 {
		t.Fatalf("%+v", vs[0])
	}
	if vs[1].Unavailable == "" || vs[1].Channel != "beta" {
		t.Fatalf("external version: %+v", vs[1])
	}
	if q := (*reqs)[0].URL.Query(); q.Get("platform") != "PAPER" || q.Get("platformVersion") != "1.21.4" {
		t.Fatalf("query %v", q)
	}
	if v, ok := Latest(vs); !ok || v.ID != "36000" {
		t.Fatalf("latest %+v", v)
	}
}

func TestCurseForgeNeedsKey(t *testing.T) {
	s := NewCurseForge("http://127.0.0.1:1", nil, func(context.Context) (string, error) { return "", nil })
	if _, _, err := s.Search(context.Background(), "x", Target{}, 0, 10); !errors.Is(err, ErrNoKey) {
		t.Fatalf("got %v", err)
	}
}

func TestCurseForge(t *testing.T) {
	srv, reqs := serve(t, map[string]string{
		"/v1/mods/238222/files": `{"data":[{"id":5,"modId":238222,"displayName":"JEI 19","fileName":"jei.jar","fileDate":"2026-10-01T00:00:00Z",
"releaseType":1,"fileLength":10,"downloadUrl":"https://edge.forgecdn.net/files/5/jei.jar","hashes":[{"value":"md5x","algo":2},{"value":"sha1x","algo":1}],
"dependencies":[{"modId":7,"relationType":3}]},{"id":4,"modId":238222,"displayName":"JEI 18","fileName":"jei18.jar",
"fileDate":"2026-09-01T00:00:00Z","releaseType":2,"downloadUrl":null,"hashes":[]}]}`,
		"/v1/mods": `{"data":[{"id":928708,"name":"Cybers Structures","slug":"cs","summary":"s","downloadCount":5.0,"links":{"websiteUrl":"https://www.curseforge.com/ark-survival-ascended/mods/cs"}}]}`,
	})
	s := NewCurseForge(srv.URL, nil, func(context.Context) (string, error) { return "k", nil })
	vs, err := s.Versions(context.Background(), "238222", Target{GameVersion: "1.21.1", CurseForgeLoader: 6})
	if err != nil || len(vs) != 2 || vs[0].File.SHA1 != "sha1x" || vs[0].File.URL == "" || vs[1].Unavailable == "" {
		t.Fatalf("%v %+v", err, vs)
	}
	if (*reqs)[0].Header.Get("x-api-key") != "k" {
		t.Fatal("no key header")
	}
	ps, err := s.Projects(context.Background(), []int64{928708})
	if err != nil || len(ps) != 1 || ps[0].Name != "Cybers Structures" {
		t.Fatalf("%v %+v", err, ps)
	}
	if body, _ := io.ReadAll((*reqs)[1].Body); string(body) != `{"modIds":[928708]}` || (*reqs)[1].Method != http.MethodPost {
		t.Fatalf("projects request %s %s", (*reqs)[1].Method, body)
	}
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
