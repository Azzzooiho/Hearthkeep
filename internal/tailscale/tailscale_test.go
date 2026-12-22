// SPDX-License-Identifier: AGPL-3.0-or-later

package tailscale_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/azzzooiho/hearthkeep/internal/tailscale"
	"github.com/azzzooiho/hearthkeep/internal/tailscale/tailscaletest"
)

func TestStatus(t *testing.T) {
	ctx := context.Background()
	s := tailscaletest.New(t)
	if st, err := s.Client.Status(ctx); err != nil || st.Installed {
		t.Fatalf("missing: %+v %v", st, err)
	}
	s.Install(t)
	if _, err := s.Client.Status(ctx); err == nil {
		t.Fatal("a refused request is an error")
	}
	s.Set(tailscaletest.Waiting)
	st, err := s.Client.Status(ctx)
	if err != nil || st.State != tailscale.NeedsLogin || st.AuthURL != "https://login.tailscale.com/a/123abc" || st.Name != "" || st.Problems != nil {
		t.Fatalf("waiting: %+v %v", st, err)
	}
	s.Set(tailscaletest.Connected)
	st, err = s.Client.Status(ctx)
	if err != nil || st.State != tailscale.Running || st.IP != "100.101.102.103" || st.Name != "games.tail1234.ts.net" ||
		st.Network != "me@example.com" || !st.Online || st.KeyExpiry == nil {
		t.Fatalf("connected: %+v %v", st, err)
	}
	s.Set(`{"BackendState":"NeedsLogin","AuthURL":"javascript:alert(1)"}`)
	if st, _ = s.Client.Status(ctx); st.AuthURL != "" {
		t.Fatalf("not a web page: %q", st.AuthURL)
	}

	// Installed, but the service is not running.
	prog := filepath.Join(t.TempDir(), "tailscale")
	if err := os.WriteFile(prog, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	st, err = tailscale.New(filepath.Join(t.TempDir(), "none"), prog).Status(ctx)
	if err != nil || !st.Installed || st.State != "" {
		t.Fatalf("off: %+v %v", st, err)
	}
}
