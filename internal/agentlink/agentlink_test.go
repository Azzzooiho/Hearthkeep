// SPDX-License-Identifier: AGPL-3.0-or-later

package agentlink

import (
	"context"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"

	"github.com/azzzooiho/hearthkeep/internal/agent"
	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
)

func TestInProcessRoundTrip(t *testing.T) {
	link := InProcess(agent.New(agent.Options{NodeID: "local"}))
	t.Cleanup(func() { _ = link.Close(context.Background()) })

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Concurrent calls share one multiplexed HTTP/2 connection.
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := link.Agent.Ping(ctx, connect.NewRequest(&agentv1.PingRequest{}))
			if err != nil {
				t.Error(err)
				return
			}
			if res.Msg.GetNodeId() != "local" {
				t.Errorf("node id %q", res.Msg.GetNodeId())
			}
		}()
	}
	wg.Wait()

	res, err := link.Agent.GetHostInfo(ctx, connect.NewRequest(&agentv1.GetHostInfoRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	if res.Msg.GetHost().GetCpuCount() < 1 {
		t.Fatalf("cpu count %d", res.Msg.GetHost().GetCpuCount())
	}
	// No Docker client configured in this test, so Docker must be reported unreachable.
	if res.Msg.GetDocker().GetReachable() {
		t.Fatal("docker should be unreachable")
	}
}

func TestCallAfterCloseFails(t *testing.T) {
	link := InProcess(agent.New(agent.Options{NodeID: "local"}))
	_ = link.Close(context.Background())
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, err := link.Agent.Ping(ctx, connect.NewRequest(&agentv1.PingRequest{})); err == nil {
		t.Fatal("expected error after close")
	}
}
