// SPDX-License-Identifier: AGPL-3.0-or-later

//go:build integration

package agent

import (
	"context"
	"encoding/json"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// The real program with a made-up key: it starts, playit.gg refuses the key,
// and nothing about it is more than it needs. The key must not be found in
// what Docker knows about it.
func TestDockerTunnel(t *testing.T) {
	rt, _ := dockerRuntime(t)
	ctx := context.Background()
	const key = "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff"
	t.Cleanup(func() { _ = rt.StopTunnel(context.Background(), "playit") })
	host, err := rt.PrepareTunnel(ctx, "playit")
	if err != nil {
		t.Fatal(err)
	}
	if err := rt.StartTunnel(ctx, "playit", key); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("docker", "inspect", tunnelName("playit")).Output()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), key) {
		t.Error("docker inspect shows the key")
	}
	var c []struct {
		Config     struct{ User string }
		HostConfig struct {
			Privileged, ReadonlyRootfs bool
			CapDrop, CapAdd, Binds     []string
			SecurityOpt                []string
			NetworkMode                string
			Memory                     int64
		}
		Mounts          []any
		NetworkSettings struct {
			Ports    map[string]any
			Networks map[string]struct{ Gateway string }
		}
	}
	if err := json.Unmarshal(out, &c); err != nil {
		t.Fatal(err)
	}
	h := c[0].HostConfig
	if h.Privileged || !h.ReadonlyRootfs || strings.Join(h.CapDrop, "") != "ALL" || len(h.CapAdd)+len(h.Binds)+len(c[0].Mounts) != 0 ||
		h.Memory == 0 || strings.HasPrefix(c[0].Config.User, "0") || c[0].Config.User == "" || len(c[0].NetworkSettings.Ports) != 0 {
		t.Errorf("too many rights: %+v", c[0])
	}
	if g := c[0].NetworkSettings.Networks[tunnelName("playit")].Gateway; g != host {
		t.Errorf("host address %q, gateway %q", host, g)
	}
	if out, err := exec.Command("ip", "-br", "link", "show", "hkt-playit").CombinedOutput(); err != nil {
		t.Errorf("the firewall's name for it: %s", out)
	}
	deadline := time.Now().Add(40 * time.Second)
	for {
		st, err := rt.Tunnel(ctx, "playit")
		if err != nil {
			t.Fatal(err)
		}
		log := strings.Join(st.GetLog(), "\n")
		if strings.Contains(log, key) {
			t.Fatal("the key is in the log")
		}
		if len(st.GetLog()) > 0 {
			t.Logf("running %v, it says:\n%s", st.GetRunning(), log)
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("it said nothing: %+v", st)
		}
		time.Sleep(500 * time.Millisecond)
	}
	if err := rt.StopTunnel(ctx, "playit"); err != nil {
		t.Fatal(err)
	}
	if st, err := rt.Tunnel(ctx, "playit"); err != nil || st.GetRunning() || st.GetStartedAtUnix() != 0 {
		t.Errorf("after stopping: %+v %v", st, err)
	}
	if out, err := exec.Command("docker", "network", "inspect", tunnelName("playit")).CombinedOutput(); err == nil {
		t.Errorf("the network was left: %s", out)
	}
}
