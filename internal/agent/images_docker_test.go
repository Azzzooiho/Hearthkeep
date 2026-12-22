// SPDX-License-Identifier: AGPL-3.0-or-later

//go:build integration

package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/azzzooiho/hearthkeep/images"
	"github.com/azzzooiho/hearthkeep/internal/agent/console"
)

// TestDockerRuntimeImages builds the native, Wine and Proton images and runs a
// Windows command in each, as a task runs: non-root, read-only root file
// system, no capabilities. Building needs Debian's mirrors and GitHub
// (Proton), so it only runs with HEARTHKEEP_E2E_IMAGES=1. To test images
// that are already built, set HEARTHKEEP_IMAGE_WINE or
// HEARTHKEEP_IMAGE_PROTON to their names.
func TestDockerRuntimeImages(t *testing.T) {
	if os.Getenv("HEARTHKEEP_E2E_IMAGES") == "" {
		t.Skip("set HEARTHKEEP_E2E_IMAGES=1 to run")
	}
	for _, tc := range []struct {
		name, env string
		command   []string
	}{
		{"steamlinux", "HEARTHKEEP_IMAGE_STEAMLINUX", []string{"sh", "-c", "ldconfig -p | grep libSDL2-2.0.so.0 && echo hello-from-windows"}},
		{"wine", "HEARTHKEEP_IMAGE_WINE", []string{"cmd", "/c", "echo", "hello-from-windows"}},
		// Proton does not pass a console program's output on, so the
		// command writes a file instead (Z: is the root file system).
		{"proton", "HEARTHKEEP_IMAGE_PROTON", []string{"cmd.exe", "/c", `echo hello-from-windows>Z:\data\hello.txt`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt, _ := dockerRuntime(t)
			ctx, cancel := context.WithTimeout(context.Background(), 40*time.Minute)
			defer cancel()
			ref := os.Getenv(tc.env)
			if ref == "" {
				img, ok := images.Get(tc.name)
				if !ok {
					t.Fatalf("no built-in image %s", tc.name)
				}
				if err := rt.Build(ctx, img, func(l string) { t.Log(l) }); err != nil {
					t.Fatal(err)
				}
				ref = img.Ref
			}
			id := tc.name + strings.ToLower(time.Now().Format("150405"))
			t.Cleanup(func() { _ = rt.Remove(context.Background(), id, true) })
			var (
				mu  sync.Mutex
				out []string
			)
			code, err := rt.RunTask(ctx, TaskSpec{
				InstanceID: id, Image: ref, Command: tc.command, Memory: 2 << 30, Timeout: 10 * time.Minute,
			}, func(ls []console.Line) {
				mu.Lock()
				defer mu.Unlock()
				for _, l := range ls {
					out = append(out, l.Text)
				}
			})
			mu.Lock()
			text := strings.Join(out, "\n")
			mu.Unlock()
			if dir, derr := rt.DataDir(id); derr == nil {
				if b, rerr := os.ReadFile(filepath.Join(dir, "hello.txt")); rerr == nil {
					text += "\n" + string(b)
				}
			}
			if err != nil || code != 0 || !strings.Contains(text, "hello-from-windows") {
				t.Fatalf("exit %d, %v, output:\n%s", code, err, text)
			}
		})
	}
}
