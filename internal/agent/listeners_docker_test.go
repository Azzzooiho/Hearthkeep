// SPDX-License-Identifier: AGPL-3.0-or-later

//go:build integration

package agent

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
)

func TestDockerListeners(t *testing.T) {
	rt, _ := dockerRuntime(t)
	ctx := context.Background()
	id := "ls" + strings.ToLower(time.Now().Format("150405"))
	t.Cleanup(func() { _ = rt.Remove(context.Background(), id, true) })
	if _, err := rt.Start(ctx, &agentv1.InstanceSpec{
		InstanceId: id, Image: testImage,
		Command: []string{"sh", "-c", "nc -lk -p 25565 & nc -lk -s 127.0.0.1 -p 25575 & nc -lu -p 19132 & sleep 60"},
	}); err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"PROTOCOL_TCP 25565": false, "PROTOCOL_TCP 25575": true, "PROTOCOL_UDP 19132": false}
	deadline := time.Now().Add(20 * time.Second)
	for {
		ls, err := rt.Listeners(ctx, id)
		ok := 0
		for _, l := range ls {
			if lo, known := want[l.Protocol.String()+" "+strconv.Itoa(int(l.Port))]; known && lo == l.LoopbackOnly {
				ok++
			}
		}
		if ok == len(want) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("listeners: %v, %v", ls, err)
		}
		time.Sleep(200 * time.Millisecond)
	}
}
