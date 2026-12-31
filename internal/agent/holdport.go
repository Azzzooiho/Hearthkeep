// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"sync"
	"time"

	"connectrpc.com/connect"

	"github.com/azzzooiho/hearthkeep/internal/agent/sleeper"
	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
)

// joinAnswerTime is how long a player who joins waits for the controller.
const joinAnswerTime = 15 * time.Second

// HoldPort implements AgentService.HoldPort.
func (a *Agent) HoldPort(ctx context.Context, stream *connect.BidiStream[agentv1.HoldPortRequest, agentv1.HoldPortResponse]) error {
	first, err := stream.Receive()
	if err != nil {
		return err
	}
	cfg := first.GetConfig()
	if cfg == nil || cfg.GetPort() < 1024 || cfg.GetPort() > 65535 {
		return connect.NewError(connect.CodeInvalidArgument, errors.New("the first message must be a configuration with a port from 1024"))
	}
	l, err := (&net.ListenConfig{}).Listen(ctx, "tcp", fmt.Sprintf(":%d", cfg.GetPort()))
	if err != nil {
		return connect.NewError(connect.CodeFailedPrecondition, err)
	}
	var (
		sendMu  sync.Mutex
		mu      sync.Mutex
		nextID  uint64
		waiting = map[uint64]chan string{}
	)
	send := func(m *agentv1.HoldPortResponse) error {
		sendMu.Lock()
		defer sendMu.Unlock()
		return stream.Send(m)
	}
	info := func(c *agentv1.HoldPortConfig) sleeper.Info {
		return sleeper.Info{MOTD: c.GetMotd(), MaxPlayers: int(c.GetMaxPlayers())}
	}
	srv := &sleeper.Server{ProxyProtocol: cfg.GetProxyProtocol(), SharedAddress: cfg.GetSharedAddress(), Join: func(ctx context.Context, name string, addr netip.Addr) string {
		ch := make(chan string, 1)
		mu.Lock()
		nextID++
		id := nextID
		waiting[id] = ch
		mu.Unlock()
		defer func() {
			mu.Lock()
			delete(waiting, id)
			mu.Unlock()
		}()
		const sorry = "The panel does not answer. Try again in a moment."
		if send(&agentv1.HoldPortResponse{Event: &agentv1.HoldPortResponse_Join{Join: &agentv1.JoinAttempt{Id: id, Name: name, Address: addr.String()}}}) != nil {
			return sorry
		}
		t := time.NewTimer(joinAnswerTime)
		defer t.Stop()
		select {
		case msg := <-ch:
			return msg
		case <-ctx.Done():
			// The answer may have come just before the end.
			select {
			case msg := <-ch:
				return msg
			default:
			}
		case <-t.C:
		}
		return sorry
	}}
	srv.SetInfo(info(cfg))

	ctx, cancel := context.WithCancel(ctx)
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ctx, l) }()
	// The port is free before the stream ends.
	defer func() {
		cancel()
		<-served //nolint:errcheck // only that it ended matters
	}()
	if err := send(&agentv1.HoldPortResponse{Event: &agentv1.HoldPortResponse_Listening{Listening: true}}); err != nil {
		return err
	}
	for {
		req, err := stream.Receive()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if c := req.GetConfig(); c != nil {
			srv.SetInfo(info(c))
		}
		if ans := req.GetAnswer(); ans != nil {
			mu.Lock()
			if ch := waiting[ans.GetId()]; ch != nil {
				select {
				case ch <- ans.GetMessage():
				default:
				}
			}
			mu.Unlock()
		}
	}
}
