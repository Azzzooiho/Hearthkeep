// SPDX-License-Identifier: AGPL-3.0-or-later

package helper

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/tailscale/tailscaletest"
)

func (s *fakeSys) StartTailscale(context.Context) error {
	s.calls = append(s.calls, "start tailscale")
	return nil
}

func tailscaleRig(t *testing.T, codename string) (rig, *tailscaletest.Service) {
	t.Helper()
	r, ts := newRig(t), tailscaletest.New(t)
	r.h.Tailscale, r.h.TailscaleWait, r.h.Root = ts.Client, 3*time.Second, t.TempDir()
	for _, d := range []string{"etc/apt/sources.list.d"} {
		if err := os.MkdirAll(filepath.Join(r.h.Root, d), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(r.h.Root, "etc/os-release"), []byte("ID=debian\nVERSION_CODENAME="+codename+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return r, ts
}

func TestTailscaleInstall(t *testing.T) {
	ctx := context.Background()
	r, ts := tailscaleRig(t, "trixie")
	source := filepath.Join(r.h.Root, tailscaleSource)
	var failOn string
	r.sys.command = func(_ context.Context, name string, args ...string) (string, error) {
		c := name + " " + strings.Join(args, " ")
		r.sys.calls = append(r.sys.calls, c)
		if failOn != "" && strings.HasPrefix(c, failOn) {
			return "", errors.New("exit status 100")
		}
		return "", nil
	}
	if err := r.h.ApplyTailscale(ctx); err != nil || len(r.sys.calls) != 0 {
		t.Fatalf("nobody asked: %v %v", err, r.sys.calls)
	}
	s, err := r.h.TailscaleDo(ctx, TailscaleRequest{Action: TailscaleInstall})
	if err != nil || !s.Installing || !slices.Equal(r.sys.calls, []string{"start tailscale"}) {
		t.Fatalf("%+v %v %v", s, err, r.sys.calls)
	}
	if _, err := r.h.TailscaleDo(ctx, TailscaleRequest{Action: TailscaleInstall}); err == nil {
		t.Error("two installations at once")
	}
	if _, err := r.h.Prepare(ctx, UpdateRequest{Version: "1.1.0"}); err == nil || !strings.Contains(err.Error(), "Tailscale is being installed") {
		t.Errorf("update during the installation: %v", err)
	}

	// The site cannot be reached: the machine's own updates must go on.
	failOn = "apt-get update"
	if err := r.h.ApplyTailscale(ctx); err == nil {
		t.Fatal("no error")
	}
	if _, err := os.Stat(source); !errors.Is(err, os.ErrNotExist) {
		t.Error("a broken package source was left behind")
	}
	if s, err = r.h.TailscaleStatus(); err != nil || s.Installing || !strings.Contains(s.Error, "could not be reached") {
		t.Fatalf("%+v %v", s, err)
	}

	failOn = ""
	r.sys.calls = nil
	if _, err := r.h.TailscaleDo(ctx, TailscaleRequest{Action: TailscaleInstall}); err != nil {
		t.Fatal(err)
	}
	if err := r.h.ApplyTailscale(ctx); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(source) //nolint:gosec // test file
	if err != nil || !strings.Contains(string(b), "signed-by="+tailscaleKeyring+"] https://pkgs.tailscale.com/stable/debian trixie main\n") {
		t.Errorf("source %q %v", b, err)
	}
	if b, _ := os.ReadFile(filepath.Join(r.h.Root, tailscaleKeyring)); string(b) != string(tailscaleKey) {
		t.Error("wrong key")
	}
	if last := r.sys.calls[len(r.sys.calls)-1]; last != "systemctl enable --now tailscaled.service" {
		t.Errorf("last step %q", last)
	}
	if s, err = r.h.TailscaleStatus(); err != nil || s.Installing || s.Error != "" {
		t.Fatalf("%+v %v", s, err)
	}

	// Another system.
	o, _ := tailscaleRig(t, "forky")
	o.sys.command = r.sys.command
	if _, err := o.h.TailscaleDo(ctx, TailscaleRequest{Action: TailscaleInstall}); err != nil {
		t.Fatal(err)
	}
	_ = o.h.ApplyTailscale(ctx)
	if s, _ := o.h.TailscaleStatus(); !strings.Contains(s.Error, "Debian 12 and 13") {
		t.Errorf("%+v", s)
	}
	_ = ts
}

func TestTailscaleConnect(t *testing.T) {
	ctx := context.Background()
	r, ts := tailscaleRig(t, "trixie")
	do := func(action string) error {
		_, err := r.h.TailscaleDo(ctx, TailscaleRequest{Action: action})
		return err
	}
	var calls []string
	r.sys.command = func(ctx context.Context, name string, args ...string) (string, error) {
		calls = append(calls, name+" "+strings.Join(args, " "))
		if args[0] == "up" {
			ts.Set(tailscaletest.Waiting)
			<-ctx.Done() // like the real one, until someone signs in
			return "", ctx.Err()
		}
		return "", nil
	}
	if err := do(TailscaleSignIn); err == nil || !strings.Contains(err.Error(), "not installed") {
		t.Fatal(err)
	}
	ts.Install(t)
	ts.Set(tailscaletest.SignedOut)
	begin := time.Now()
	if err := do(TailscaleSignIn); err != nil {
		t.Fatal(err)
	}
	if time.Since(begin) > 2*time.Second {
		t.Error("did not return as soon as the page was known")
	}
	if !slices.Equal(calls, []string{"tailscale up --accept-dns=false"}) {
		t.Errorf("%q", calls)
	}
	calls = nil
	for _, a := range []string{TailscalePause, TailscaleSignOut} {
		if err := do(a); err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(calls, []string{"tailscale down", "tailscale logout"}) {
		t.Errorf("%q", calls)
	}
	if err := do("up --ssh"); err == nil {
		t.Error("unknown action accepted")
	}
	r.sys.command = func(context.Context, string, ...string) (string, error) {
		return "", errors.New("changing settings via 'tailscale up' requires mentioning all non-default flags")
	}
	ts.Set(tailscaletest.SignedOut)
	if err := do(TailscaleSignIn); err == nil || !strings.Contains(err.Error(), "set up by hand") {
		t.Errorf("%v", err)
	}
}

// The key of Tailscale's package source, as published on
// pkgs.tailscale.com; its fingerprint is 2596A99EAAB33821893C0A79458CA832957F5868.
func TestTailscaleKeyIsTheRealOne(t *testing.T) {
	if got := fmt.Sprintf("%x", sha256.Sum256(tailscaleKey)); got != "3e03dacf222698c60b8e2f990b809ca1b3e104de127767864284e6c228f1fb39" {
		t.Errorf("the built-in key changed: %s", got)
	}
}
