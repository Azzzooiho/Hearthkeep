// SPDX-License-Identifier: AGPL-3.0-or-later

package assettoserver

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestResolve(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[{"tag_name":"v0.0.55-pre50","prerelease":true},{"tag_name":"v0.0.54"},{"tag_name":"v-test4"},{"tag_name":"v0.0.53","draft":true},{"tag_name":"v0.0.52"}]`))
	}))
	defer srv.Close()
	r := &Resolver{URL: srv.URL, Client: http.DefaultClient}
	ctx := context.Background()
	l, err := r.List(ctx)
	if err != nil || l.Latest != "0.0.54" {
		t.Fatalf("versions %+v %v", l, err)
	}
	var stable []string
	for _, v := range l.Versions {
		if !v.Experimental {
			stable = append(stable, v.ID)
		}
	}
	if !slices.Equal(stable, []string{"0.0.54", "0.0.52"}) || len(l.Versions) == len(stable) {
		t.Fatalf("want two stable versions and a pre-release: %+v", l.Versions)
	}
	for in, want := range map[string]string{"latest": "0.0.54", "": "0.0.54", "v0.0.52": "0.0.52", "0.0.55-pre50": "0.0.55-pre50"} {
		if got, err := r.Resolve(ctx, in); err != nil || got != want {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
	if _, err := r.Resolve(ctx, "0.0.54;latest"); err == nil {
		t.Error("bad version accepted")
	}
}
