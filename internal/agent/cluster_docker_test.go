// SPDX-License-Identifier: AGPL-3.0-or-later

//go:build integration

package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
)

func TestDockerClusterFolderIsShared(t *testing.T) {
	rt, _ := dockerRuntime(t)
	rt.clusterDir = filepath.Join(t.TempDir(), "clusters")
	ctx := context.Background()
	id := "cl" + strings.ToLower(time.Now().Format("150405"))
	t.Cleanup(func() { _ = rt.Remove(context.Background(), id, true) })
	if _, err := rt.Start(ctx, &agentv1.InstanceSpec{
		InstanceId: id, Image: testImage, Cluster: "friends",
		Command: []string{"sh", "-c", "echo from-" + id + " > /cluster/hello && sleep 30"},
	}); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(rt.clusterDir, "friends", "hello")
	deadline := time.Now().Add(20 * time.Second)
	for {
		b, err := os.ReadFile(want)
		if err == nil && strings.Contains(string(b), "from-"+id) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("cluster file not written: %v", err)
		}
		time.Sleep(200 * time.Millisecond)
	}
}
