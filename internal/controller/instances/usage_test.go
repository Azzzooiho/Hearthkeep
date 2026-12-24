// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"testing"
	"time"

	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
)

func TestLiveUsageLeavesOutOldAndStopped(t *testing.T) {
	up := &agentv1.InstanceRuntime{State: agentv1.ContainerState_CONTAINER_STATE_RUNNING}
	down := &agentv1.InstanceRuntime{State: agentv1.ContainerState_CONTAINER_STATE_EXITED}
	now := &Usage{MemoryBytes: 7, At: time.Now()}
	m := New(Deps{})
	m.live = map[string]*live{
		"up":    {rt: up, usage: now},
		"new":   {rt: up},
		"stale": {rt: up, usage: &Usage{MemoryBytes: 7, At: time.Now().Add(-time.Minute)}},
		"down":  {rt: down, usage: now},
	}
	got := m.LiveUsage()
	if len(got) != 1 || got["up"].MemoryBytes != 7 {
		t.Fatalf("live usage: %v", got)
	}
}
