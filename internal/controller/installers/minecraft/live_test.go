// SPDX-License-Identifier: AGPL-3.0-or-later

//go:build integration

package minecraft

import (
	"context"
	"os"
	"testing"
	"time"
)

// TestLiveResolvers checks every server type against the real services.
// Run with: HEARTHKEEP_LIVE=1 go test -tags integration -run Live ./internal/controller/installers/minecraft/
func TestLiveResolvers(t *testing.T) {
	if os.Getenv("HEARTHKEEP_LIVE") == "" {
		t.Skip("set HEARTHKEEP_LIVE=1 to run")
	}
	r := NewResolver()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	for _, tc := range []struct{ flavor, mc string }{
		{"vanilla", "latest"}, {"vanilla", "1.20.1"},
		{"paper", "latest"}, {"purpur", "latest"},
		{"fabric", "latest"}, {"forge", "1.20.1"}, {"neoforge", "latest"}, {"neoforge", "1.20.1"},
	} {
		res, err := r.Resolve(ctx, tc.flavor, tc.mc, "")
		if err != nil {
			t.Errorf("%s %s: %v", tc.flavor, tc.mc, err)
			continue
		}
		t.Logf("%s %s -> mc=%s build=%s java=%d urls=%v sha1=%t sha256=%t note=%q",
			tc.flavor, tc.mc, res.MCVersion, res.Build, res.Java, res.DownloadURLs, res.SHA1 != "", res.SHA256 != "", res.Note)
		vs, err := r.Versions(ctx, tc.flavor)
		if err != nil || len(vs) == 0 {
			t.Errorf("%s versions: %v (%d)", tc.flavor, err, len(vs))
		}
	}
}
