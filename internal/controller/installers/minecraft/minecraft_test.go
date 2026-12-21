// SPDX-License-Identifier: AGPL-3.0-or-later

package minecraft

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/azzzooiho/hearthkeep/internal/controller/installers/gameversion"
)

// fakeAPIs serves small responses shaped like the real APIs (see the
// package comment for the sources).
func fakeAPIs(t *testing.T) *Resolver {
	t.Helper()
	mux := http.NewServeMux()
	var srv *httptest.Server
	j := func(path, body string) {
		mux.HandleFunc(path, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprint(w, strings.ReplaceAll(body, "{{base}}", srv.URL))
		})
	}
	j("/mojang/manifest", `{"latest":{"release":"1.21.4","snapshot":"25w01a"},"versions":[
		{"id":"25w01a","type":"snapshot","url":"{{base}}/mojang/25w01a.json"},
		{"id":"26.1","type":"release","url":"{{base}}/mojang/26.1.json"},
		{"id":"1.21.10","type":"release","url":"{{base}}/mojang/1.21.10.json"},
		{"id":"1.21.4","type":"release","url":"{{base}}/mojang/1.21.4.json"},
		{"id":"1.21.1","type":"release","url":"{{base}}/mojang/1.21.1.json"},
		{"id":"1.20.1","type":"release","url":"{{base}}/mojang/1.20.1.json"},
		{"id":"1.16.5","type":"release","url":"{{base}}/mojang/1.16.5.json"},
		{"id":"1.2.4","type":"release","url":"{{base}}/mojang/1.2.4.json"},
		{"id":"b1.8","type":"old_beta","url":"{{base}}/mojang/b1.8.json"}]}`)
	j("/mojang/1.21.4.json", `{"downloads":{"server":{"url":"https://piston-data.example/1214/server.jar","sha1":"abc"}},"javaVersion":{"majorVersion":21}}`)
	j("/mojang/26.1.json", `{"downloads":{"server":{"url":"https://piston-data.example/261/server.jar","sha1":"jkl"}},"javaVersion":{"majorVersion":25}}`)
	j("/mojang/1.21.10.json", `{"downloads":{"server":{"url":"https://piston-data.example/12110/server.jar","sha1":"mno"}},"javaVersion":{"majorVersion":21}}`)
	j("/mojang/1.21.1.json", `{"downloads":{"server":{"url":"https://piston-data.example/1211/server.jar","sha1":"pqr"}},"javaVersion":{"majorVersion":21}}`)
	j("/mojang/1.20.1.json", `{"downloads":{"server":{"url":"https://piston-data.example/1201/server.jar","sha1":"def"}},"javaVersion":{"majorVersion":17}}`)
	j("/mojang/1.16.5.json", `{"downloads":{"server":{"url":"https://piston-data.example/1165/server.jar","sha1":"ghi"}},"javaVersion":{"majorVersion":8}}`)

	j("/paper/v3/projects/paper/versions", `{"versions":[
		{"version":{"id":"1.21.5","java":{"version":{"minimum":21}}},"builds":[3,2,1]},
		{"version":{"id":"1.21.4","java":{"version":{"minimum":21}}},"builds":[232,231]},
		{"version":{"id":"1.8.8","java":{"version":{"minimum":8}}},"builds":[]}]}`)
	j("/paper/v3/projects/paper/versions/1.21.5/builds/latest", `{"id":3,"channel":"ALPHA","downloads":{"server:default":{"name":"paper-1.21.5-3.jar","url":"https://fill-data.example/p3.jar","checksums":{"sha256":"aa"}}}}`)
	j("/paper/v3/projects/paper/versions/1.21.4/builds/latest", `{"id":232,"channel":"STABLE","downloads":{"server:default":{"name":"paper-1.21.4-232.jar","url":"https://fill-data.example/p232.jar","checksums":{"sha256":"bb"}}}}`)

	j("/purpur/v2/purpur", `{"project":"purpur","versions":["1.20.1","1.21.4","1.21.10","1.21.3"]}`)
	j("/purpur/v2/purpur/1.21.10", `{"builds":{"latest":"2400","all":["2399","2400"]}}`)

	j("/fabric/v2/versions/game", `[{"version":"25w01a","stable":false},{"version":"1.21.4","stable":true},{"version":"1.20.1","stable":true}]`)
	j("/fabric/v2/versions/loader/1.21.4", `[{"loader":{"version":"0.17.0-beta.1","stable":false}},{"loader":{"version":"0.16.10","stable":true}},{"loader":{"version":"0.16.9","stable":true}}]`)
	j("/fabric/v2/versions/installer", `[{"version":"1.1.0","stable":true},{"version":"1.0.1","stable":true}]`)

	j("/forge/promotions_slim.json", `{"homepage":"x","promos":{"1.20.1-latest":"47.4.1","1.20.1-recommended":"47.3.0","1.21.4-latest":"54.0.12","1.9-latest":"12.16.1.1938"}}`)

	mux.HandleFunc("/neo/net/neoforged/neoforge/maven-metadata.xml", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, `<?xml version="1.0"?><metadata><versioning><versions>
			<version>20.4.237</version><version>21.1.77</version><version>21.1.80</version>
			<version>21.4.0-beta</version><version>21.4.10-beta</version>
			<version>26.1.0.5-beta</version><version>26.1.0.7</version><version>26.1.0.0-alpha.15+pre-3</version>
			</versions></versioning></metadata>`)
	})
	mux.HandleFunc("/neo/net/neoforged/forge/maven-metadata.xml", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, `<metadata><versioning><versions><version>1.20.1-47.1.3</version><version>1.20.1-47.1.106</version></versions></versioning></metadata>`)
	})
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return &Resolver{
		Client: srv.Client(),
		EP: Endpoints{
			MojangManifest: srv.URL + "/mojang/manifest",
			Paper:          srv.URL + "/paper",
			Purpur:         srv.URL + "/purpur",
			Fabric:         srv.URL + "/fabric",
			ForgePromos:    srv.URL + "/forge/promotions_slim.json",
			ForgeMaven:     "https://maven.forge.example",
			NeoForgeMaven:  srv.URL + "/neo",
		},
	}
}

func TestResolve(t *testing.T) {
	r := fakeAPIs(t)
	ctx := context.Background()
	cases := []struct {
		flavor, mc, loader string
		wantMC, wantBuild  string
		wantJava           int
		wantURL, wantNote  string
	}{
		{"vanilla", "latest", "", "1.21.4", "", 21, "https://piston-data.example/1214/server.jar", ""},
		{"vanilla", "1.16.5", "", "1.16.5", "", 8, "https://piston-data.example/1165/server.jar", ""},
		// Newest Paper version is still alpha: "latest" skips to 1.21.4.
		{"paper", "latest", "", "1.21.4", "232", 21, "https://fill-data.example/p232.jar", ""},
		{"paper", "1.21.5", "", "1.21.5", "3", 21, "https://fill-data.example/p3.jar", "experimental"},
		{"purpur", "latest", "", "1.21.10", "2400", 21, "/v2/purpur/1.21.10/2400/download", ""},
		{"fabric", "latest", "", "1.21.4", "0.16.10", 21, "/v2/versions/loader/1.21.4/0.16.10/1.1.0/server/jar", ""},
		{"forge", "latest", "", "1.21.4", "54.0.12", 21, "/forge-1.21.4-54.0.12-installer.jar", ""},
		{"forge", "1.20.1", "", "1.20.1", "47.3.0", 17, "/forge-1.20.1-47.3.0-installer.jar", ""},
		{"neoforge", "latest", "", "26.1", "26.1.0.7", 25, "/neoforge/26.1.0.7/neoforge-26.1.0.7-installer.jar", ""},
		{"neoforge", "1.21.1", "", "1.21.1", "21.1.80", 21, "/neoforge-21.1.80-installer.jar", ""},
		{"neoforge", "1.21.4", "", "1.21.4", "21.4.10-beta", 21, "/neoforge-21.4.10-beta-installer.jar", "beta"},
		{"neoforge", "1.20.1", "", "1.20.1", "1.20.1-47.1.106", 17, "/net/neoforged/forge/1.20.1-47.1.106/forge-1.20.1-47.1.106-installer.jar", ""},
	}
	for _, c := range cases {
		name := c.flavor + "/" + c.mc
		res, err := r.Resolve(ctx, c.flavor, c.mc, c.loader)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if res.MCVersion != c.wantMC || res.Build != c.wantBuild || res.Java != c.wantJava {
			t.Errorf("%s: got mc=%s build=%s java=%d", name, res.MCVersion, res.Build, res.Java)
		}
		if !strings.HasSuffix(res.DownloadURLs[0], c.wantURL) {
			t.Errorf("%s: url %s", name, res.DownloadURLs[0])
		}
		if (c.wantNote == "") != (res.Note == "") || !strings.Contains(res.Note, c.wantNote) {
			t.Errorf("%s: note %q", name, res.Note)
		}
	}
	for _, bad := range [][3]string{{"paper", "1.7.10", ""}, {"vanilla", "9.9", ""}, {"fabric", "1.21.4", "0.0.1"}, {"forge", "1.12.2", ""}, {"neoforge", "1.21.1", "26.1.0.7"}, {"bukkit", "latest", ""}} {
		if _, err := r.Resolve(ctx, bad[0], bad[1], bad[2]); err == nil {
			t.Errorf("%v: no error", bad)
		}
	}
}

func TestVersions(t *testing.T) {
	r := fakeAPIs(t)
	got, err := r.Versions(context.Background(), "neoforge")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"26.1", "1.21.1", "1.20.4", "1.20.1"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("neoforge versions %v want %v", got, want)
	}
	got, _ = r.Versions(context.Background(), "purpur")
	if got[0] != "1.21.10" || got[len(got)-1] != "1.20.1" {
		t.Fatalf("purpur order %v", got)
	}
	got, _ = r.Versions(context.Background(), "vanilla")
	if slices.Contains(got, "25w01a") {
		t.Fatal("snapshots listed")
	}
}

func TestList(t *testing.T) {
	r := fakeAPIs(t)
	ctx := context.Background()
	find := func(l *gameversion.VersionList, id string) *gameversion.GameVersion {
		for i := range l.Versions {
			if l.Versions[i].ID == id {
				return &l.Versions[i]
			}
		}
		return nil
	}
	l, err := r.List(ctx, "vanilla")
	if err != nil {
		t.Fatal(err)
	}
	if l.Latest != "1.21.4" || !find(l, "25w01a").Experimental || find(l, "25w01a").Group != "Snapshots" || find(l, "26.1").Group != "26.1" {
		t.Fatalf("vanilla: %+v", l)
	}
	if v := find(l, "1.2.4"); v == nil || v.Unsupported == "" {
		t.Fatalf("a release without a server download is offered: %+v", v)
	}

	l, err = r.List(ctx, "paper")
	if err != nil {
		t.Fatal(err)
	}
	// 1.21.5 is not in the manifest and only has an alpha build.
	ids := make([]string, 0, len(l.Versions))
	for _, v := range l.Versions {
		ids = append(ids, v.ID)
	}
	if want := []string{"26.1", "1.21.10", "1.21.5", "1.21.4", "1.21.1", "1.20.1", "1.16.5", "1.2.4"}; !slices.Equal(ids, want) {
		t.Fatalf("paper order %v want %v", ids, want)
	}
	if l.Latest != "1.21.4" || !find(l, "1.21.5").Experimental || find(l, "1.21.4").Experimental || find(l, "1.21.4").Unsupported != "" {
		t.Fatalf("paper: %+v", l)
	}
	if v := find(l, "26.1"); !strings.Contains(v.Unsupported, "yet") {
		t.Fatalf("newer: %+v", v)
	}
	if v := find(l, "1.20.1"); !strings.Contains(v.Unsupported, "never") {
		t.Fatalf("older: %+v", v)
	}

	for flavor, want := range map[string]string{"purpur": "1.21.10", "fabric": "1.21.4", "forge": "1.21.4", "neoforge": "26.1"} {
		l, err := r.List(ctx, flavor)
		if err != nil || l.Latest != want {
			t.Errorf("%s: %v latest %+v want %s", flavor, err, l, want)
			continue
		}
		// The picker's promise: "latest" installs what the list says.
		res, err := r.Resolve(ctx, flavor, "latest", "")
		if err == nil && res.MCVersion != want {
			t.Errorf("%s: latest resolves to %s", flavor, res.MCVersion)
		}
	}
	l, _ = r.List(ctx, "neoforge")
	if v := find(l, "1.21.4"); v == nil || !v.Experimental {
		t.Fatalf("beta-only version: %+v", v)
	}
	if _, err := r.List(ctx, "spigot"); err == nil {
		t.Fatal("unknown type accepted")
	}
}

func TestOlder(t *testing.T) {
	r := fakeAPIs(t)
	ctx := context.Background()
	for _, tc := range []struct {
		a, b string
		want bool
	}{
		{"1.21.4", "26.1", true}, {"26.1", "1.21.4", false}, {"1.21.4", "1.21.4", false},
		{"26.1", "25w01a", true}, // by the manifest's order
		{"1.21.4", "1.21.5", true}, {"99.1", "1.21.4", false},
	} {
		if got := r.Older(ctx, tc.a, tc.b); got != tc.want {
			t.Errorf("Older(%s, %s) = %t", tc.a, tc.b, got)
		}
	}
}

func TestCompareVersions(t *testing.T) {
	ordered := []string{"1.8.9", "1.9", "1.16.5", "1.20", "1.20.1", "1.21-rc1", "1.21", "1.21.4", "1.21.10", "26.1"}
	for i := 1; i < len(ordered); i++ {
		if CompareVersions(ordered[i-1], ordered[i]) >= 0 || CompareVersions(ordered[i], ordered[i-1]) <= 0 {
			t.Errorf("%s should sort before %s", ordered[i-1], ordered[i])
		}
	}
	if CompareVersions("1.21", "1.21") != 0 {
		t.Error("equal versions")
	}
}

func TestJavaImageVersion(t *testing.T) {
	for in, want := range map[int]int{8: 8, 16: 17, 17: 17, 21: 21, 22: 25, 25: 25, 27: 27} {
		if got := JavaImageVersion(in); got != want {
			t.Errorf("JavaImageVersion(%d) = %d, want %d", in, got, want)
		}
	}
}

func TestNeoForgeMinecraft(t *testing.T) {
	cases := map[string][2]string{
		"21.1.80":       {"1.21.1", "release"},
		"20.4.237":      {"1.20.4", "release"},
		"21.0.5-beta":   {"1.21", "beta"},
		"26.1.0.7":      {"26.1", "release"},
		"26.1.2.7-beta": {"26.1.2", "beta"},
	}
	for v, want := range cases {
		mc, rel, beta, ok := NeoForgeMinecraft(v)
		kind := "other"
		if rel {
			kind = "release"
		} else if beta {
			kind = "beta"
		}
		if !ok || mc != want[0] || kind != want[1] {
			t.Errorf("%s: %s %s %v", v, mc, kind, ok)
		}
	}
	if _, _, _, ok := NeoForgeMinecraft("1.20.1-47.1.3"); ok {
		t.Error("forge-style version accepted")
	}
}

type fakeOps struct {
	files     map[string]bool
	downloads []string
	ran       [][]string
	java      int
	exit      int
	missing   map[string]bool
	afterRun  []string
	logs      []string
}

func (f *fakeOps) Download(_ context.Context, url, p, _, _ string) error {
	f.downloads = append(f.downloads, url)
	if f.missing[url] {
		return errors.New("download: HTTP 404 Not Found")
	}
	f.files[p] = true
	return nil
}

func (f *fakeOps) RunJava(_ context.Context, java int, args []string) (int, error) {
	f.java = java
	f.ran = append(f.ran, args)
	for _, p := range f.afterRun {
		f.files[p] = true
	}
	return f.exit, nil
}

func (f *fakeOps) Exists(_ context.Context, p string) (bool, error) { return f.files[p], nil }

func (f *fakeOps) List(context.Context, string) ([]string, error) {
	var out []string
	for p := range f.files {
		if !strings.Contains(p, "/") {
			out = append(out, p)
		}
	}
	slices.Sort(out)
	return out, nil
}

func (f *fakeOps) Delete(_ context.Context, paths ...string) error {
	for _, p := range paths {
		delete(f.files, p)
	}
	return nil
}

func (f *fakeOps) Log(m string) { f.logs = append(f.logs, m) }

func TestInstallPaper(t *testing.T) {
	r := fakeAPIs(t)
	ops := &fakeOps{files: map[string]bool{}}
	res, err := Install(context.Background(), r, ops, Request{Flavor: "paper", Version: "latest"})
	if err != nil {
		t.Fatal(err)
	}
	want := Result{"flavor": "paper", "version": "1.21.4", "build": "232", "java": "21", "launch": "-jar server.jar"}
	if !reflect.DeepEqual(res, want) {
		t.Fatalf("result %v", res)
	}
	if !ops.files["server.jar"] {
		t.Fatal("jar not downloaded")
	}
}

func TestInstallForgeFallsBackAndFindsArgsFile(t *testing.T) {
	r := fakeAPIs(t)
	first := "https://maven.forge.example/net/minecraftforge/forge/1.20.1-47.3.0/forge-1.20.1-47.3.0-installer.jar"
	ops := &fakeOps{
		files:    map[string]bool{},
		missing:  map[string]bool{first: true},
		afterRun: []string{"libraries/net/minecraftforge/forge/1.20.1-47.3.0/unix_args.txt", "run.sh"},
	}
	res, err := Install(context.Background(), r, ops, Request{Flavor: "forge", Version: "1.20.1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(ops.downloads) != 2 {
		t.Fatalf("expected a retry with the next naming scheme: %v", ops.downloads)
	}
	if res["launch"] != "@libraries/net/minecraftforge/forge/1.20.1-47.3.0/unix_args.txt" || ops.java != 17 {
		t.Fatalf("launch %q java %d", res["launch"], ops.java)
	}
	if !reflect.DeepEqual(ops.ran[0], []string{"-jar", installerJar, "--installServer"}) {
		t.Fatalf("installer args %v", ops.ran[0])
	}
	if ops.files[installerJar] {
		t.Fatal("installer jar not cleaned up")
	}
}

func TestInstallOldForgeUsesJar(t *testing.T) {
	r := fakeAPIs(t)
	ops := &fakeOps{files: map[string]bool{}, afterRun: []string{"forge-1.20.1-47.3.0.jar", "minecraft_server.1.20.1.jar"}}
	res, err := Install(context.Background(), r, ops, Request{Flavor: "forge", Version: "1.20.1"})
	if err != nil {
		t.Fatal(err)
	}
	if res["launch"] != "-jar forge-1.20.1-47.3.0.jar" {
		t.Fatalf("launch %q", res["launch"])
	}
	ops = &fakeOps{files: map[string]bool{}, exit: 1}
	if _, err := Install(context.Background(), r, ops, Request{Flavor: "forge", Version: "1.20.1"}); err == nil {
		t.Fatal("failed installer not reported")
	}
}

// When Mojang's metadata is unreachable the Java version is unknown for
// mod loaders; the install must fail rather than guess Java 8.
func TestResolveDoesNotGuessJava(t *testing.T) {
	r := fakeAPIs(t)
	r.EP.MojangManifest = "http://127.0.0.1:1/manifest"
	_, err := r.Resolve(t.Context(), "neoforge", "1.21.1", "")
	if err == nil || !strings.Contains(err.Error(), "Java version") {
		t.Fatalf("err = %v, want a Java version error", err)
	}
	// Paper reports its own minimum, so it still resolves.
	res, err := r.Resolve(t.Context(), "paper", "1.21.4", "")
	if err != nil || res.Java != 21 {
		t.Fatalf("paper: %+v, %v", res, err)
	}
}
