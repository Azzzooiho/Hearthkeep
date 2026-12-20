// SPDX-License-Identifier: AGPL-3.0-or-later

//go:build integration

package agent

// These tests need a Docker daemon and must run as a user that is not
// root but can use Docker (the agent refuses to run game containers as
// root). Run them with: make test-integration

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/moby/moby/client"

	"github.com/azzzooiho/hearthkeep/images"
	"github.com/azzzooiho/hearthkeep/internal/agent/console"
	"github.com/azzzooiho/hearthkeep/internal/agent/dockerx"
	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
)

const testImage = "busybox:1.37"

// fakeGame prints a ready line, echoes input and stops on "stop".
const fakeGame = `echo "Starting fake game"
echo 'Done (0.42s)! For help, type "help"'
while read -r line; do
  echo "got: $line"
  if [ "$line" = stop ]; then echo "Saving and stopping"; exit 0; fi
done`

func dockerRuntime(t *testing.T) (*Runtime, *client.Client) {
	t.Helper()
	if os.Getuid() == 0 {
		t.Skip("run as a non-root user in the docker group")
	}
	dc, err := dockerx.New("")
	if err != nil {
		t.Skip("no Docker:", err)
	}
	ctx := context.Background()
	if !dc.Info(ctx).Reachable {
		t.Skip("Docker not reachable")
	}
	dir := t.TempDir()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	rt := NewRuntime(dc.API(), dir, "test", log)
	if err := rt.Pull(ctx, testImage, nil); err != nil {
		t.Fatal(err)
	}
	return rt, dc.API()
}

func waitLine(t *testing.T, live <-chan []console.Line, want string) {
	t.Helper()
	deadline := time.After(20 * time.Second)
	for {
		select {
		case ls := <-live:
			for _, l := range ls {
				if strings.Contains(l.Text, want) {
					return
				}
			}
		case <-deadline:
			t.Fatalf("timed out waiting for %q", want)
		}
	}
}

func freeHostPort(t *testing.T) uint32 {
	t.Helper()
	l, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	return uint32(l.Addr().(*net.TCPAddr).Port) //nolint:gosec // port
}

func TestDockerLifecycle(t *testing.T) {
	rt, api := dockerRuntime(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go rt.Run(ctx)
	id := "it" + strings.ToLower(time.Now().Format("150405"))
	t.Cleanup(func() { _ = rt.Remove(context.Background(), id, true) })

	events, stopWatch := rt.Watch()
	defer stopWatch()
	hist, live, unsub := rt.Console(id).Subscribe(0)
	defer unsub()
	_ = hist

	port := freeHostPort(t)
	spec := &agentv1.InstanceSpec{
		InstanceId: id, Image: testImage, Command: []string{"sh", "-c", fakeGame},
		Ports: []*agentv1.PortBinding{
			{Name: "game", Protocol: agentv1.Protocol_PROTOCOL_TCP, HostPort: port, ContainerPort: port},
			{Name: "rcon", Protocol: agentv1.Protocol_PROTOCOL_TCP, ContainerPort: 25575},
		},
		MemoryBytes: 64 << 20, PidsLimit: 64,
	}
	r, err := rt.Start(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	if r.GetState() != agentv1.ContainerState_CONTAINER_STATE_RUNNING || r.GetIpAddress() == "" {
		t.Fatalf("after start: %v", r)
	}
	waitLine(t, live, "Done (0.42s)")

	// The container is locked down.
	ins, err := api.ContainerInspect(ctx, r.GetContainerId(), client.ContainerInspectOptions{})
	if err != nil {
		t.Fatal(err)
	}
	c := ins.Container
	hc := c.HostConfig
	if c.Config.User != rt.runAs || c.Config.User == "0:0" {
		t.Errorf("user: %q", c.Config.User)
	}
	if hc.Privileged || !hc.ReadonlyRootfs || len(hc.CapDrop) == 0 || hc.CapDrop[0] != "ALL" {
		t.Errorf("hardening: privileged=%v readonly=%v capdrop=%v", hc.Privileged, hc.ReadonlyRootfs, hc.CapDrop)
	}
	if !strings.Contains(strings.Join(hc.SecurityOpt, ","), "no-new-privileges") {
		t.Errorf("security opts: %v", hc.SecurityOpt)
	}
	if hc.Memory != 64<<20 || hc.PidsLimit == nil || *hc.PidsLimit != 64 {
		t.Errorf("limits: memory=%d pids=%v", hc.Memory, hc.PidsLimit)
	}
	for _, m := range hc.Mounts {
		if strings.Contains(m.Source, "docker.sock") {
			t.Error("the Docker socket must never be mounted")
		}
	}
	if len(hc.PortBindings) != 1 {
		t.Errorf("only the public port may be published: %v", hc.PortBindings)
	}
	for p := range hc.PortBindings {
		if p.Num() != uint16(port) {
			t.Errorf("published %v, want %d", p, port)
		}
	}

	// Console input reaches the game.
	if err := rt.SendInput(id, "hello there"); err != nil {
		t.Fatal(err)
	}
	waitLine(t, live, "got: hello there")

	// Start events reach watchers.
	gotStart := false
	for !gotStart {
		select {
		case ev := <-events:
			gotStart = ev.GetEvent() == "start" && ev.GetRuntime().GetInstanceId() == id
		case <-time.After(10 * time.Second):
			t.Fatal("no start event")
		}
	}

	// Stats appear while running.
	deadline := time.Now().Add(20 * time.Second)
	for {
		found := false
		for _, s := range rt.Stats() {
			found = found || (s.GetInstanceId() == id && s.GetMemoryBytes() > 0)
		}
		if found {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no stats")
		}
		time.Sleep(500 * time.Millisecond)
	}

	// A new runtime (the panel restarted) adopts the running container and
	// can still send input.
	rt2 := NewRuntime(api, rt.instancesDir, "test", rt.log)
	ctx2, cancel2 := context.WithCancel(ctx)
	go rt2.Run(ctx2)
	deadline = time.Now().Add(10 * time.Second)
	for {
		st, err := rt2.Status(ctx, id)
		if err == nil && st.GetState() == agentv1.ContainerState_CONTAINER_STATE_RUNNING && rt2.SendInput(id, "after restart") == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("not adopted: %v %v", st, err)
		}
		time.Sleep(200 * time.Millisecond)
	}
	waitLine(t, live, "got: after restart")
	cancel2()

	// Graceful stop through the console.
	r, killed, err := rt.Stop(ctx, id, "stop", 20*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if killed || r.GetState() != agentv1.ContainerState_CONTAINER_STATE_EXITED || r.GetExitCode() != 0 {
		t.Fatalf("stop: killed=%v %v", killed, r)
	}
	waitLine(t, live, "Saving and stopping")

	// A game that ignores the stop command is stopped after the timeout.
	if _, err := rt.Start(ctx, spec); err != nil {
		t.Fatal(err)
	}
	waitLine(t, live, "Done (0.42s)")
	start := time.Now()
	_, killed, err = rt.Stop(ctx, id, "please", 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if !killed || time.Since(start) > 30*time.Second {
		t.Fatalf("stop timeout: killed=%v after %s", killed, time.Since(start))
	}
}

func TestDockerTaskWritesAsPanelUser(t *testing.T) {
	rt, _ := dockerRuntime(t)
	ctx := context.Background()
	id := "task" + strings.ToLower(time.Now().Format("150405"))
	t.Cleanup(func() { _ = rt.Remove(context.Background(), id, true) })
	var out []string
	code, err := rt.RunTask(ctx, TaskSpec{
		InstanceID: id, Image: testImage,
		Command: []string{"sh", "-c", "id -u; echo made-by-task > /data/task.txt; touch /etc/x 2>/dev/null || echo rootfs-readonly"},
	}, func(ls []console.Line) {
		for _, l := range ls {
			out = append(out, l.Text)
		}
	})
	if err != nil || code != 0 {
		t.Fatalf("task: %d %v %v", code, err, out)
	}
	joined := strings.Join(out, "\n")
	if !strings.Contains(joined, "rootfs-readonly") {
		t.Errorf("the root filesystem must be read-only: %s", joined)
	}
	dir, _ := rt.DataDir(id)
	fi, err := os.Stat(filepath.Join(dir, "task.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); !ok || int(st.Uid) != os.Getuid() {
		t.Errorf("file owner: %v, want %d", fi.Sys(), os.Getuid())
	}
	// No task containers are left behind.
	all, err := rt.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range all {
		if r.GetInstanceId() == id && r.GetState() == agentv1.ContainerState_CONTAINER_STATE_RUNNING {
			t.Errorf("task container still running: %v", r)
		}
	}
}

func TestDockerBuildsOwnImage(t *testing.T) {
	rt, api := dockerRuntime(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	df := []byte("FROM " + testImage + "\nRUN echo built > /built\n")
	_ = tw.WriteHeader(&tar.Header{Name: "Dockerfile", Mode: 0o644, Size: int64(len(df))})
	_, _ = tw.Write(df)
	_ = tw.Close()
	img := images.Image{Name: "test", Ref: "hearthkeep/test:" + strconv.FormatInt(time.Now().UnixNano(), 16), Context: buf.Bytes()}
	t.Cleanup(func() { _, _ = api.ImageRemove(context.Background(), img.Ref, client.ImageRemoveOptions{Force: true}) })
	var lines []string
	if err := rt.Build(ctx, img, func(l string) { lines = append(lines, l) }); err != nil {
		t.Fatal(err)
	}
	if !rt.HasImage(ctx, img.Ref) || len(lines) == 0 {
		t.Fatalf("image missing or no output: %v", lines)
	}
	bad := images.Image{Name: "bad", Ref: "hearthkeep/bad:1", Context: tarOf(t, "FROM "+testImage+"\nRUN false\n")}
	if err := rt.Build(ctx, bad, nil); err == nil {
		t.Fatal("a failing build succeeded")
	}
}

func tarOf(t *testing.T, dockerfile string) []byte {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	if err := tw.WriteHeader(&tar.Header{Name: "Dockerfile", Mode: 0o644, Size: int64(len(dockerfile))}); err != nil {
		t.Fatal(err)
	}
	_, _ = tw.Write([]byte(dockerfile))
	_ = tw.Close()
	return buf.Bytes()
}

func TestDockerTaskTakesInputAndHidesSecrets(t *testing.T) {
	rt, _ := dockerRuntime(t)
	rt.steamDir = t.TempDir()
	ctx := context.Background()
	id := "input" + strings.ToLower(time.Now().Format("150405"))
	t.Cleanup(func() { _ = rt.Remove(context.Background(), id, true) })
	// Like SteamCMD: a prompt without a newline, then it echoes what it read.
	script := `printf 'Steam>'; read cmd; echo "you typed: $cmd"; printf 'Steam Guard code:'; read code; echo "code $code"; echo "home=$HOME"; echo cached > "$HOME/token"`
	var (
		mu  sync.Mutex
		out []string
	)
	lines := func() string {
		mu.Lock()
		defer mu.Unlock()
		return strings.Join(out, "\n")
	}
	done := make(chan error, 1)
	go func() {
		code, err := rt.RunTask(ctx, TaskSpec{
			InstanceID: id, Image: testImage, Stdin: true, SteamProfile: "acct-7",
			Command: []string{"sh", "-c", script},
			Redact:  []string{"s3cret"},
		}, func(ls []console.Line) {
			mu.Lock()
			for _, l := range ls {
				out = append(out, l.Text)
			}
			mu.Unlock()
		})
		if err == nil && code != 0 {
			err = fmt.Errorf("exit %d", code)
		}
		done <- err
	}()
	waitFor := func(s string) {
		t.Helper()
		deadline := time.Now().Add(20 * time.Second)
		for !strings.Contains(lines(), s) {
			if time.Now().After(deadline) {
				t.Fatalf("never saw %q in:\n%s", s, lines())
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	waitFor("Steam>")
	if err := rt.SendTaskInput(id, "login bob s3cret", nil); err != nil {
		t.Fatal(err)
	}
	waitFor("Steam Guard code:")
	if err := rt.SendTaskInput(id, "AB12C", []string{"AB12C"}); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatalf("%v\n%s", err, lines())
	}
	all := lines()
	if strings.Contains(all, "s3cret") || strings.Contains(all, "AB12C") {
		t.Fatalf("a secret reached the output:\n%s", all)
	}
	if !strings.Contains(all, "you typed: login bob ********") || !strings.Contains(all, "home=/steam") {
		t.Fatalf("unexpected output:\n%s", all)
	}
	if b, err := os.ReadFile(filepath.Join(rt.steamDir, "acct-7", "token")); err != nil || string(b) != "cached\n" {
		t.Fatalf("steam profile not kept: %q %v", b, err)
	}
	if err := rt.SendTaskInput(id, "late", nil); !errors.Is(err, ErrNoTask) {
		t.Fatalf("input after the task ended: %v", err)
	}
	if _, err := rt.steamProfileDir("../etc"); err == nil {
		t.Fatal("accepted a path as a profile name")
	}
}
