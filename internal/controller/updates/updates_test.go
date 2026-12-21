// SPDX-License-Identifier: AGPL-3.0-or-later

package updates

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"1.0.1", "1.0.0", true},
		{"1.0.0", "1.0.0", false},
		{"0.9.9", "1.0.0", false},
		{"1.10.0", "1.9.0", true},
		{"1.0.0", "1.0.0-rc.1", true},
		{"1.0.0-rc.2", "1.0.0-rc.1", true},
		{"1.0.0-rc.10", "1.0.0-rc.9", true},
		{"1.0.0-rc.9", "1.0.0-rc.10", false},
		{"1.0.0-rc.1", "1.0.0-beta.4", true},
		{"1.0.0-rc.1", "1.0.0", false},
		{"v2.0.0", "1.0.0", true},
		{"1.0.0", "dev", false},
		{"banana", "1.0.0", false},
	} {
		if got := Newer(c.a, c.b); got != c.want {
			t.Errorf("Newer(%q, %q) = %v", c.a, c.b, got)
		}
	}
}

func TestCheck(t *testing.T) {
	var path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		_, _ = io.WriteString(w, `{"tag_name":"v1.2.0","html_url":"https://github.com/o/r/releases/tag/v1.2.0"}`)
	}))
	defer srv.Close()
	c := &Checker{Repo: "o/r", Current: "1.1.0", BaseURL: srv.URL, Client: srv.Client(), Log: slog.New(slog.DiscardHandler)}
	if err := c.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	i := c.Info()
	if path != "/repos/o/r/releases/latest" || !i.Available || i.Latest != "1.2.0" || i.URL == "" || i.Current != "1.1.0" {
		t.Fatalf("path %q info %+v", path, i)
	}

	c.Current = "1.2.0"
	_ = c.Check(context.Background())
	if c.Info().Available {
		t.Fatal("same version reported as update")
	}
}

func TestCheckNoRelease(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	c := &Checker{Repo: "o/r", Current: "1.1.0", BaseURL: srv.URL, Client: srv.Client(), Log: slog.New(slog.DiscardHandler)}
	if err := c.Check(context.Background()); err == nil || c.Info().Err == "" || c.Info().Available {
		t.Fatalf("err %v info %+v", err, c.Info())
	}
}
