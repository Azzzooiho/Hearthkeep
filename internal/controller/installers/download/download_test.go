// SPDX-License-Identifier: AGPL-3.0-or-later

package download

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
)

const sum = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

const releases = `[
 {"tag_name":"v3.0-beta","prerelease":true,"assets":[{"name":"srv.linux","browser_download_url":"https://github.com/x/3","digest":"sha256:` + sum + `"}]},
 {"tag_name":"v2.1","assets":[{"name":"srv.exe","browser_download_url":"https://github.com/x/w","digest":"sha256:` + sum + `"}]},
 {"tag_name":"v2.0","assets":[{"name":"srv.linux.sig","browser_download_url":"https://github.com/x/s"},{"name":"srv.linux","browser_download_url":"https://github.com/x/2","digest":"sha256:` + sum + `"}]},
 {"tag_name":"v1.0","assets":[{"name":"srv.linux","browser_download_url":"https://github.com/x/1","digest":null}]},
 {"tag_name":"v0.9","draft":true}]`

func TestGitHub(t *testing.T) {
	asked := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		if r.URL.Path != "/repos/o/r/releases" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(releases))
	}))
	defer srv.Close()
	r := &Resolver{GitHub: srv.URL, Client: http.DefaultClient}
	ctx := context.Background()
	d := &templates.Download{GitHub: &templates.DownloadGitHub{Repo: "o/r", Asset: `srv\.linux`}}
	l, err := r.List(ctx, d)
	if err != nil || l.Latest != "v2.0" || len(l.Versions) != 4 || !l.Versions[0].Experimental ||
		!strings.Contains(l.Versions[1].Unsupported, "no server for this system") || !strings.Contains(l.Versions[3].Unsupported, "no checksum") {
		t.Fatalf("%+v %v", l, err)
	}
	f, err := r.Resolve(ctx, d, "latest")
	if err != nil || f.URL != "https://github.com/x/2" || f.SHA256 != sum {
		t.Fatalf("%+v %v", f, err)
	}
	if f, err = r.Resolve(ctx, d, "v3.0-beta"); err != nil || f.URL != "https://github.com/x/3" {
		t.Fatalf("%+v %v", f, err)
	}
	for _, v := range []string{"v1.0", "v9"} {
		if _, err := r.Resolve(ctx, d, v); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: %v", v, err)
		}
	}
	if asked != 1 {
		t.Errorf("asked GitHub %d times", asked)
	}
	if _, err := r.List(ctx, &templates.Download{GitHub: &templates.DownloadGitHub{Repo: "o/none", Asset: "x"}}); err == nil {
		t.Error("missing repository")
	}
}

type fakeOps struct {
	steps []string
	files int
}

func (o *fakeOps) Download(_ context.Context, url, path, _, sha256 string) error {
	o.steps = append(o.steps, "get "+url+" "+path+" "+sha256[:4])
	return nil
}

func (o *fakeOps) ExtractFrom(_ context.Context, archive, from, dest string, keep []string) (int, error) {
	o.steps = append(o.steps, "unpack "+archive+" "+from+" "+dest+" "+strings.Join(keep, ","))
	return o.files, nil
}

func (o *fakeOps) SetExecutable(_ context.Context, p ...string) error {
	o.steps = append(o.steps, "run "+strings.Join(p, ","))
	return nil
}

func (o *fakeOps) Delete(_ context.Context, p ...string) error {
	o.steps = append(o.steps, "rm "+strings.Join(p, ","))
	return nil
}
func (o *fakeOps) Log(string) {}

func TestInstall(t *testing.T) {
	ctx := context.Background()
	d := &templates.Download{
		Versions: []templates.DownloadVersion{{ID: "2", URL: "https://x.test/a/srv-2.zip?x=1", SHA256: sum}, {ID: "1", URL: "https://x.test/srv", SHA256: sum}},
		Path:     "bin/srv", Keep: []string{"c.txt"}, Executable: []string{"bin/srv"},
	}
	r := &Resolver{}
	f, err := r.Resolve(ctx, d, "")
	if err != nil || f.Name != "srv-2.zip" {
		t.Fatalf("%+v %v", f, err)
	}
	o := &fakeOps{files: 3}
	if err := Install(ctx, o, d, f, "2/Linux"); err != nil {
		t.Fatal(err)
	}
	if want := []string{"get https://x.test/a/srv-2.zip?x=1 .hearthkeep/download-srv-2.zip aaaa", "unpack .hearthkeep/download-srv-2.zip 2/Linux . c.txt",
		"rm .hearthkeep/download-srv-2.zip", "run bin/srv"}; !slices.Equal(o.steps, want) {
		t.Errorf("%q", o.steps)
	}
	f, _ = r.Resolve(ctx, d, "1")
	o = &fakeOps{}
	if err := Install(ctx, o, d, f, ""); err != nil || !slices.Equal(o.steps, []string{"get https://x.test/srv bin/srv aaaa", "run bin/srv"}) {
		t.Errorf("%q %v", o.steps, err)
	}
	f, _ = r.Resolve(ctx, d, "2")
	if err := Install(ctx, &fakeOps{}, d, f, "wrong"); err == nil {
		t.Error("an empty folder is an error")
	}
}
