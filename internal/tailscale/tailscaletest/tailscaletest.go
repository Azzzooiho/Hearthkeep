// SPDX-License-Identifier: AGPL-3.0-or-later

// Package tailscaletest is a pretend Tailscale service for tests.
package tailscaletest

import (
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/tailscale"
)

// Service answers with Status, a JSON document of `tailscale status --json`.
type Service struct {
	Client  *tailscale.Client
	program string

	mu     sync.Mutex
	status string
}

// Answers recorded from Tailscale 1.106.7 against its own test control
// server (names and addresses changed).
const (
	SignedOut = `{"BackendState":"NeedsLogin","AuthURL":"","TailscaleIPs":null,"Self":{"HostName":"vm","DNSName":"","Online":false},"Health":["Tailscale is stopped."],"CurrentTailnet":null}`
	Waiting   = `{"BackendState":"NeedsLogin","AuthURL":"https://login.tailscale.com/a/123abc","TailscaleIPs":null,"Self":{"HostName":"vm","DNSName":"","Online":false},"Health":["Tailscale is starting. Please wait."],"CurrentTailnet":null}`
	Connected = `{"BackendState":"Running","AuthURL":"","Self":{"HostName":"vm","DNSName":"games.tail1234.ts.net.","Online":true,"TailscaleIPs":["100.101.102.103","fd7a:115c:a1e0::1"],"KeyExpiry":"2027-06-20T10:00:00Z"},"Health":[],"CurrentTailnet":{"Name":"me@example.com","MagicDNSSuffix":"tail1234.ts.net"}}`
	Paused    = `{"BackendState":"Stopped","AuthURL":"","Self":{"HostName":"vm","DNSName":"games.tail1234.ts.net.","Online":false,"TailscaleIPs":["100.101.102.103"]},"Health":["Tailscale is stopped."],"CurrentTailnet":{"Name":"me@example.com"}}`
)

// New starts a service that is not installed yet.
func New(t *testing.T) *Service {
	t.Helper()
	dir, err := os.MkdirTemp("", "ts") // short: socket paths have a limit
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	s := &Service{program: filepath.Join(dir, "tailscale")}
	sock := filepath.Join(dir, "s")
	lis, err := (&net.ListenConfig{}).Listen(context.Background(), "unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{ReadHeaderTimeout: 5 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if r.Host != "local-tailscaled.sock" || r.URL.Path != "/localapi/v0/status" || s.status == "" {
			http.Error(w, "no", http.StatusForbidden)
			return
		}
		_, _ = w.Write([]byte(s.status))
	})}
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(func() { _ = srv.Close() })
	s.Client = tailscale.New(sock, s.program)
	return s
}

// Install makes the program exist.
func (s *Service) Install(t *testing.T) {
	t.Helper()
	if err := os.WriteFile(s.program, nil, 0o600); err != nil {
		t.Fatal(err)
	}
}

// Set changes the answer.
func (s *Service) Set(status string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.status = status
}
