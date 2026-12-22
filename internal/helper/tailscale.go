// SPDX-License-Identifier: AGPL-3.0-or-later

package helper

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/tailscale"
)

// Tailscale actions.
const (
	TailscaleInstall = "install"
	TailscaleSignIn  = "sign-in"
	TailscaleResume  = "resume"
	TailscalePause   = "pause"
	TailscaleSignOut = "sign-out"
)

// tailscaleKey is the public key Tailscale signs its Debian packages with
// (https://pkgs.tailscale.com/stable/debian/trixie.noarmor.gpg). It is
// built in, so the first download is already checked against it.
//
//go:embed tailscale-archive-keyring.gpg
var tailscaleKey []byte

// tailscaleReleases are the Debian releases the panel supports.
var tailscaleReleases = []string{"bookworm", "trixie"}

const (
	tailscaleKeyring = "/usr/share/keyrings/tailscale-archive-keyring.gpg"
	tailscaleSource  = "/etc/apt/sources.list.d/tailscale.list"
)

// TailscaleRequest asks for one of the fixed actions.
type TailscaleRequest struct {
	Action string `json:"action"`
}

// TailscaleState is the progress or result of the installation.
type TailscaleState struct {
	Installing bool      `json:"installing"`
	Error      string    `json:"error,omitempty"`
	StartedAt  time.Time `json:"startedAt,omitzero"`
}

// tailscaleTimeout is longer than any installation; after it the helper
// takes an installation without a result for one that was cut off.
const tailscaleTimeout = 20 * time.Minute

func (h *Helper) tailscaleStatePath() string { return filepath.Join(h.Dir, "tailscale.json") }

// TailscaleStatus returns the state of the installation.
func (h *Helper) TailscaleStatus() (TailscaleState, error) {
	var s TailscaleState
	b, err := os.ReadFile(h.tailscaleStatePath())
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal(b, &s); err != nil {
		return s, err
	}
	if s.Installing && time.Since(s.StartedAt) > tailscaleTimeout {
		s.Installing, s.Error = false, "the installation was cut off; try again"
	}
	return s, nil
}

func (h *Helper) writeTailscaleState(s TailscaleState) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return writeSynced(h.tailscaleStatePath(), b)
}

// TailscaleDo carries out one action. Installing continues in
// hearthkeep-tailscale.service, which may write to the system.
func (h *Helper) TailscaleDo(ctx context.Context, r TailscaleRequest) (TailscaleState, error) {
	var s TailscaleState
	if !slices.Contains([]string{TailscaleInstall, TailscaleSignIn, TailscaleResume, TailscalePause, TailscaleSignOut}, r.Action) {
		return s, userErrorf("unknown Tailscale action")
	}
	st, err := h.Tailscale.Status(ctx)
	if err != nil {
		return s, err
	}
	cur, err := h.TailscaleStatus()
	if err != nil {
		return s, err
	}
	if cur.Installing {
		return s, userErrorf("Tailscale is being installed right now")
	}
	if r.Action == TailscaleInstall {
		if up, err := h.readState(); err != nil {
			return s, err
		} else if up.Active() {
			return s, userErrorf("the panel is being updated right now; try again after that")
		}
		s = TailscaleState{Installing: true, StartedAt: time.Now()}
		if err := h.writeTailscaleState(s); err != nil {
			return s, err
		}
		if err := h.Sys.StartTailscale(ctx); err != nil {
			_ = h.writeTailscaleState(TailscaleState{Error: "the installation could not be started"})
			return TailscaleState{}, err
		}
		h.Log.Info("installing Tailscale")
		return s, nil
	}
	if !st.Installed {
		return s, userErrorf("Tailscale is not installed")
	}
	if st.State == "" {
		return s, userErrorf("the Tailscale service is not running on this machine (systemctl status tailscaled)")
	}
	h.Log.Info("tailscale", "action", r.Action)
	switch r.Action {
	case TailscaleSignIn, TailscaleResume:
		return s, h.tailscaleUp(ctx, st)
	case TailscalePause:
		_, err = h.Sys.Command(ctx, "tailscale", "down")
	case TailscaleSignOut:
		_, err = h.Sys.Command(ctx, "tailscale", "logout")
	}
	return s, err
}

// tailscaleUp connects the machine, or asks for a page to sign it in. The
// command would wait until that is done; the service goes on without it.
func (h *Helper) tailscaleUp(ctx context.Context, st tailscale.Status) error {
	args := []string{"up"}
	if st.State == tailscale.NeedsLogin {
		// Names of other machines are of no use to a server, so leave its
		// DNS settings alone.
		args = append(args, "--accept-dns=false")
	}
	ctx, cancel := context.WithTimeout(ctx, h.TailscaleWait)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := h.Sys.Command(ctx, "tailscale", args...)
		done <- err
	}()
	t := time.NewTicker(h.TailscaleWait / 60)
	defer t.Stop()
	for {
		select {
		case err := <-done:
			if err == nil || ctx.Err() != nil {
				return nil // the page shows how far it is
			}
			if strings.Contains(err.Error(), "non-default flags") {
				return userErrorf("Tailscale was set up by hand on this machine, with options the panel does not know. Run \"tailscale up\" on it once, as root")
			}
			return err
		case <-t.C:
			now, err := h.Tailscale.Status(ctx)
			if err == nil && (now.State == tailscale.Running || now.State == tailscale.NeedsApproval || now.AuthURL != "") {
				return nil
			}
		}
	}
}

// ApplyTailscale installs Tailscale from its official package source; it
// is what hearthkeep-tailscale.service runs.
func (h *Helper) ApplyTailscale(ctx context.Context) error {
	s, err := h.TailscaleStatus()
	if err != nil || !s.Installing {
		return err // nobody asked for it
	}
	err = h.installTailscale(ctx)
	s = TailscaleState{}
	if err != nil {
		h.Log.Error("install Tailscale", "err", err)
		s.Error = "Tailscale could not be installed: see journalctl -u hearthkeep-tailscale"
		var ue userError
		if errors.As(err, &ue) {
			s.Error = ue.msg
		}
	}
	return errors.Join(err, h.writeTailscaleState(s))
}

func (h *Helper) installTailscale(ctx context.Context) error {
	st, err := h.Tailscale.Status(ctx)
	if err != nil {
		return err
	}
	if !st.Installed {
		b, err := os.ReadFile(filepath.Join(h.Root, "/etc/os-release"))
		if err != nil {
			return err
		}
		codename := osRelease(string(b), "VERSION_CODENAME")
		if osRelease(string(b), "ID") != "debian" || !slices.Contains(tailscaleReleases, codename) {
			return userErrorf("the panel can install Tailscale only on Debian 12 and 13. On this system, follow tailscale.com/download/linux")
		}
		if err := h.addTailscaleSource(ctx, codename); err != nil {
			return err
		}
		install := []string{"install", "-y", "--no-install-recommends", "-o", "DPkg::Lock::Timeout=300", "tailscale", "tailscale-archive-keyring"}
		if _, err := h.Sys.Command(ctx, "apt-get", install...); err != nil {
			// The machine's own package lists may be old or missing.
			h.Log.Warn("first try failed; refreshing the package lists", "err", err)
			if _, err := h.Sys.Command(ctx, "apt-get", "update"); err != nil {
				h.Log.Warn("refresh the package lists", "err", err)
			}
			if _, err := h.Sys.Command(ctx, "apt-get", install...); err != nil {
				return err
			}
		}
	}
	_, err = h.Sys.Command(ctx, "systemctl", "enable", "--now", "tailscaled.service")
	return err
}

// addTailscaleSource sets up the package source as Tailscale's own
// installer does, except for the built-in key. Files that exist stay.
func (h *Helper) addTailscaleSource(ctx context.Context, codename string) error {
	source := filepath.Join(h.Root, tailscaleSource)
	if _, err := os.Stat(source); err == nil {
		return nil
	}
	keyring := filepath.Join(h.Root, tailscaleKeyring)
	if _, err := os.Stat(keyring); errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(filepath.Dir(keyring), 0o755); err != nil { //nolint:gosec // apt reads it as another user
			return err
		}
		if err := os.WriteFile(keyring, tailscaleKey, 0o644); err != nil { //nolint:gosec // apt reads it as another user
			return err
		}
	}
	line := "deb [signed-by=" + tailscaleKeyring + "] https://pkgs.tailscale.com/stable/debian " + codename + " main\n"
	if err := os.WriteFile(source, []byte("# Added by Hearthkeep\n"+line), 0o644); err != nil { //nolint:gosec // apt reads it as another user
		return err
	}
	// Refresh this source only, so a broken one elsewhere does not matter.
	_, err := h.Sys.Command(ctx, "apt-get", "update", "-o", "Dir::Etc::sourcelist="+tailscaleSource,
		"-o", "Dir::Etc::sourceparts=-", "-o", "APT::Get::List-Cleanup=0", "-o", "APT::Update::Error-Mode=any")
	if err != nil {
		_ = os.Remove(source) // or it would break the machine's updates
		h.Log.Error("read Tailscale's package source", "err", err)
		return userErrorf("Tailscale's download site could not be reached, or its packages are not signed as expected. Try again later")
	}
	return nil
}

// osRelease reads one value of /etc/os-release.
func osRelease(s, key string) string {
	for l := range strings.Lines(s) {
		if v, ok := strings.CutPrefix(strings.TrimSpace(l), key+"="); ok {
			return strings.Trim(v, `"'`)
		}
	}
	return ""
}
