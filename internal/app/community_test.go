// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/azzzooiho/hearthkeep/internal/controller/community"
)

const communityYAML = `apiVersion: hearthkeep/v1
id: ID
name: My Game
category: Other
icon: box
installer: download
download:
  path: server
  executable: [server]
  versions:
    - {id: "1.0", url: "https://example.com/server", sha256: "` + "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" + `"}
runtime:
  image: debian:bookworm-slim
  network: "NETWORK"
console: {input: stdin}
ports:
  - {name: game, label: Game, protocol: udp, default: 27000, public: true}
start:
  command: ./server --port {{ .Ports.game }}
`

// fakeRepo is a GitHub repository with one state per commit.
type fakeRepo struct {
	mu      sync.Mutex
	head    string
	commits map[string]map[string]string
}

func (f *fakeRepo) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p := r.URL.Path
	switch {
	case p == "/repos/some/games/commits/HEAD":
		_, _ = fmt.Fprintf(w, `{"sha":%q,"commit":{"committer":{"date":"2026-12-01T00:00:00Z"}}}`, f.head)
	case p == "/repos/some/games/git/trees/"+f.head:
		var e []string
		for name := range f.commits[f.head] {
			e = append(e, fmt.Sprintf(`{"path":%q,"mode":"100644","type":"blob"}`, name))
		}
		_, _ = fmt.Fprintf(w, `{"tree":[%s]}`, strings.Join(e, ","))
	case strings.HasPrefix(p, "/some/games/"):
		commit, name, _ := strings.Cut(strings.TrimPrefix(p, "/some/games/"), "/")
		if c, ok := f.commits[commit][name]; ok {
			_, _ = w.Write([]byte(c))
			return
		}
		http.NotFound(w, r)
	default:
		http.NotFound(w, r)
	}
}

func (f *fakeRepo) push(commit string, files map[string]string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.head = strings.Repeat(commit, 40)
	f.commits[f.head] = files
}

func gameYAML(id, network string) string {
	return strings.NewReplacer("ID", id, "NETWORK", network).Replace(communityYAML)
}

func TestCommunityTemplates(t *testing.T) {
	repo := &fakeRepo{commits: map[string]map[string]string{}}
	repo.push("a", map[string]string{
		"my-game/template.yaml": gameYAML("my-game", ""), "host/template.yaml": gameYAML("host-game", "host"),
		"broken/template.yaml": "id: [", "mc/template.yaml": gameYAML("minecraft-java", ""), "README.md": "hi",
	})
	gh := httptest.NewServer(repo)
	defer gh.Close()
	p := adminPanel(t, func(o *Options) {
		o.Community = func(s *community.Service) { s.API, s.Raw = gh.URL, gh.URL }
	})
	const base = "/api/v1/community-templates"
	check := func() map[string]map[string]any {
		out := map[string]map[string]any{}
		b := p.mustDo(200, "POST", base+"/check", map[string]any{"repo": "https://github.com/some/games/"})
		for _, x := range b["templates"].([]any) {
			m := x.(map[string]any)
			m["commit"] = b["commit"]
			out[m["path"].(string)] = m
		}
		return out
	}
	install := func(code int, m map[string]any, more ...string) map[string]any {
		body := map[string]any{"repo": "some/games", "commit": m["commit"], "path": m["path"], "hash": m["hash"]}
		if len(more) > 0 {
			body[more[0]] = true
		}
		return p.mustDo(code, "POST", base, body)
	}
	found := check()
	if len(found) != 4 {
		t.Fatalf("%v", found)
	}
	for path, want := range map[string]string{"broken/template.yaml": "template.yaml", "mc/template.yaml": "already has a template"} {
		if s := fmt.Sprint(found[path]["problem"]); !strings.Contains(s, want) {
			t.Errorf("%s: %q", path, s)
		}
		install(422, found[path])
	}
	good := found["my-game/template.yaml"]
	rev := good["review"].(map[string]any)
	if good["status"] != "new" || rev["image"] != "debian:bookworm-slim" || rev["hostNetwork"] != false ||
		!strings.Contains(fmt.Sprint(rev["downloads"]), "https://example.com/server") || !strings.Contains(fmt.Sprint(rev["warnings"]), "not pinned") {
		t.Errorf("%v", good)
	}

	// Only the reviewed text, and host networking only when agreed to.
	bad := map[string]any{"commit": good["commit"], "path": good["path"], "hash": strings.Repeat("b", 64)}
	install(409, bad)
	host := found["host/template.yaml"]
	if s := fmt.Sprint(install(409, host)["detail"]); !strings.Contains(s, "separate confirmation") {
		t.Errorf("%q", s)
	}
	install(204, host, "acceptHostNetwork")
	install(204, good)

	id := p.mustDo(201, "POST", "/api/v1/instances", map[string]any{"name": "Mine", "templateId": "my-game"})["id"].(string)
	list := p.mustDo(200, "GET", base, nil)["templates"].([]any)
	if len(list) != 2 || list[1].(map[string]any)["servers"] != float64(1) || list[1].(map[string]any)["name"] != "My Game" {
		t.Errorf("%v", list)
	}
	if s := fmt.Sprint(p.mustDo(409, "DELETE", base+"/my-game", nil)["detail"]); !strings.Contains(s, "Mine") {
		t.Errorf("%q", s)
	}

	// A change in the repository does nothing by itself, and shows up.
	repo.push("b", map[string]string{"my-game/template.yaml": strings.Replace(gameYAML("my-game", ""), "--port", "--evil --port", 1)})
	reg := p.app.Instances.Templates()
	if tpl, _ := reg.Get("my-game"); strings.Contains(tpl.Start.Command, "evil") {
		t.Error("changed without a review")
	}
	up := check()["my-game/template.yaml"]
	if up["status"] != "update" || !strings.Contains(fmt.Sprint(up["changes"]), "--evil") {
		t.Errorf("%v", up)
	}
	install(204, up)
	if tpl, _ := reg.Get("my-game"); !strings.Contains(tpl.Start.Command, "evil") || !strings.HasSuffix(tpl.Source, "@bbbbbbbbbb") {
		t.Errorf("%+v", tpl)
	}
	if check()["my-game/template.yaml"]["status"] != "installed" {
		t.Error("not installed")
	}

	friend := p.invite(map[string]any{"instanceId": id, "roleId": p.roleID("Manager")}, "friend")
	friend.mustDo(403, "GET", base, nil)
	friend.mustDo(403, "POST", base+"/check", map[string]any{"repo": "some/games"})
	p.mustDo(422, "POST", base+"/check", map[string]any{"repo": "some/games/../../x"})
	p.mustDo(502, "POST", base+"/check", map[string]any{"repo": "some/none"})
	p.mustDo(204, "DELETE", base+"/host-game", nil)
	p.mustDo(404, "DELETE", base+"/host-game", nil)
	p.mustDo(404, "DELETE", base+"/minecraft-java", nil)

	// After a restart the panel still has it.
	fresh := community.New(p.app.Store, reg, p.app.Log)
	reg.Remove("my-game")
	if err := fresh.Load(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, ok := reg.Get("my-game"); !ok {
		t.Error("lost")
	}
}
