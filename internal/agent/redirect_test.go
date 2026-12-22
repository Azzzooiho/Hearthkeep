// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"net/http"
	"strings"
	"testing"
)

func TestDownloadsStaySecure(t *testing.T) {
	req := func(u string) *http.Request {
		r, err := http.NewRequestWithContext(t.Context(), http.MethodGet, u, nil)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	safe, plain := req("https://a.test/x"), req("http://b.test/x")
	if err := httpClient.CheckRedirect(plain, []*http.Request{safe}); err == nil || !strings.Contains(err.Error(), "insecure") {
		t.Errorf("https to http: %v", err)
	}
	if err := httpClient.CheckRedirect(req("https://b.test/x"), []*http.Request{safe}); err != nil {
		t.Errorf("https to https: %v", err)
	}
	if err := httpClient.CheckRedirect(safe, make([]*http.Request, 10)); err == nil {
		t.Error("endless redirects")
	}
}
