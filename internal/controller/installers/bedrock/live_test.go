// SPDX-License-Identifier: AGPL-3.0-or-later

//go:build integration

package bedrock

import (
	"context"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/version"
)

// TestLiveResolve checks Mojang's real download links.
// Run with: HEARTHKEEP_LIVE=1 go test -tags integration -run Live ./internal/controller/installers/bedrock/
func TestLiveResolve(t *testing.T) {
	if os.Getenv("HEARTHKEEP_LIVE") == "" {
		t.Skip("set HEARTHKEEP_LIVE=1 to run")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	r := NewResolver()
	for _, v := range []string{"latest", "preview"} {
		ver, u, err := r.Resolve(ctx, v)
		if err != nil {
			t.Fatalf("%s: %v", v, err)
		}
		req, _ := http.NewRequestWithContext(ctx, http.MethodHead, u, nil)
		req.Header.Set("User-Agent", version.UserAgent())
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", v, u, err)
		}
		_ = res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Errorf("%s %s: HTTP %d", v, u, res.StatusCode)
		}
		t.Logf("%s = %s (%s, %d bytes)", v, ver, u, res.ContentLength)
	}
}
