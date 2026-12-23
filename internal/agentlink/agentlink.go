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

	srv       *http.Server
	lis       *memListener
	transport *http.Transport
}

// closeGrace is how long running calls may take to finish on Close.
const closeGrace = 5 * time.Second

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

		transport: transport,
	}
}

// Close stops the in-memory server. Running calls get a moment to finish.
func (l *Link) Close(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, closeGrace)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- l.srv.Shutdown(ctx) }()
	// Shutdown never tells a connection to stop that was still being made
	// when it began, and would wait for it. The client can hang up on it as
	// soon as no call uses it.
	tick := time.NewTicker(5 * time.Millisecond)
	defer tick.Stop()
	var err error
	for waiting := true; waiting; {
		select {
		case err = <-done:
			waiting = false
		case <-tick.C:
			l.transport.CloseIdleConnections()
		}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		err = l.srv.Close()
	}
	if errors.Is(err, http.ErrServerClosed) {
		err = nil
	}
	return err
}
