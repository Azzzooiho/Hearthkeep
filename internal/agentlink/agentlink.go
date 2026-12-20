// SPDX-License-Identifier: AGPL-3.0-or-later

// Package agentlink connects the controller to a node agent.
//
// In v1 the agent runs in the same process. InProcess serves the agent's
// Connect handler over an in-memory HTTP/2 (h2c) pipe, so every call goes
// through real serialisation and the same code path a remote agent will
// use. A remote transport (TCP + mTLS) can be added later without changing
// controller code.
package agentlink

import (
	"context"
	"errors"
	"net/http"
	"time"

	"connectrpc.com/connect"

	"github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1/agentv1connect"
)

// baseURL is a placeholder host; the in-memory dialer ignores it.
const baseURL = "http://agent.local"

// Link is a connection to one node agent.
type Link struct {
	Agent agentv1connect.AgentServiceClient

	srv *http.Server
	lis *memListener
}

// InProcess serves handler in-memory and returns a client for it.
func InProcess(handler agentv1connect.AgentServiceHandler, opts ...connect.HandlerOption) *Link {
	mux := http.NewServeMux()
	path, h := agentv1connect.NewAgentServiceHandler(handler, opts...)
	mux.Handle(path, h)

	lis := newMemListener()
	protocols := new(http.Protocols)
	protocols.SetUnencryptedHTTP2(true)
	srv := &http.Server{Handler: mux, Protocols: protocols, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = srv.Serve(lis) }()

	clientProtocols := new(http.Protocols)
	clientProtocols.SetUnencryptedHTTP2(true)
	transport := &http.Transport{
		Protocols:   clientProtocols,
		DialContext: lis.DialContext,
		// Streams are multiplexed over one connection; keep it around.
		IdleConnTimeout: 0,
	}
	httpClient := &http.Client{Transport: transport}
	return &Link{
		Agent: agentv1connect.NewAgentServiceClient(httpClient, baseURL, connect.WithGRPC()),
		srv:   srv,
		lis:   lis,
	}
}

// Close stops the in-memory server.
func (l *Link) Close(ctx context.Context) error {
	err := l.srv.Shutdown(ctx)
	if errors.Is(err, http.ErrServerClosed) {
		err = nil
	}
	return err
}
