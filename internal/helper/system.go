// SPDX-License-Identifier: AGPL-3.0-or-later

package helper

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/config"
)

// Unit names.
const (
	panelUnit  = "hearthkeep.service"
	updateUnit = "hearthkeep-update.service"
	fwUnit     = "hearthkeep-firewall.service"
	gateUnit   = "hearthkeep-gate.service"
	tsUnit     = "hearthkeep-tailscale.service"
	pkgName    = "hearthkeep"
)

// System is what the helper needs from the machine; tests replace it.
type System interface {
	// Installed is the installed package's Debian version.
	Installed(ctx context.Context) (string, error)
	// PackageInfo reads a .deb's name, version and architecture.
	PackageInfo(ctx context.Context, deb string) (name, version, arch string, err error)
	// Older reports whether Debian version a sorts before b.
	Older(ctx context.Context, a, b string) bool
	// Install installs a .deb, up or down.
	Install(ctx context.Context, deb string) error
	// Repair finishes a package installation that was cut off.
	Repair(ctx context.Context)
	StopPanel(ctx context.Context) error
	StartPanel(ctx context.Context) error
	// Healthy reports whether the panel is up and says it is ready.
	Healthy(ctx context.Context) error
	// Crashes is how often systemd restarted the panel since it was
	// last started on purpose.
	Crashes(ctx context.Context) int
	// PanelLog is the end of the panel's log since a time.
	PanelLog(ctx context.Context, since time.Time) string
	// StartUpdate starts the update unit and returns at once.
	StartUpdate(ctx context.Context) error
	// RunFirewall runs the firewall unit and waits for it.
	RunFirewall(ctx context.Context) error
	// RunGate runs the gate unit and waits for it.
	RunGate(ctx context.Context) error
	// StartTailscale starts the unit that installs Tailscale and returns
	// at once.
	StartTailscale(ctx context.Context) error
	// Command runs a fixed program with arguments the helper made.
	Command(ctx context.Context, name string, args ...string) (string, error)
}

// Undoer is a System that keeps the previous version by itself, so going
// back needs no package of it.
type Undoer interface {
	// Undo puts the previous version back, stopped.
	Undo(ctx context.Context) error
	// Commit forgets the previous version: the new one works.
	Commit(ctx context.Context) error
}

// Debian is the real System.
type Debian struct{ ConfigPath string }

func run(ctx context.Context, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...) //nolint:gosec // fixed programs; arguments are paths and versions the helper made or validated
	cmd.Env = []string{
		"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin",
		"DEBIAN_FRONTEND=noninteractive", "LC_ALL=C.UTF-8", "HOME=/root",
	}
	out, err := cmd.CombinedOutput()
	s := strings.TrimSpace(string(out))
	if err != nil {
		return s, fmt.Errorf("%s: %w: %s", name, err, tail(s, 2000))
	}
	return s, nil
}

func tail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return "…" + strings.ToValidUTF8(s[len(s)-n:], "")
}

// Installed implements System.
func (Debian) Installed(ctx context.Context) (string, error) {
	return run(ctx, "dpkg-query", "-W", "-f", "${Version}", pkgName)
}

// PackageInfo implements System.
func (Debian) PackageInfo(ctx context.Context, deb string) (name, version, arch string, err error) {
	out, err := run(ctx, "dpkg-deb", "-W", "--showformat", "${Package}\n${Version}\n${Architecture}", deb)
	if err != nil {
		return "", "", "", err
	}
	f := strings.Split(out, "\n")
	if len(f) != 3 {
		return "", "", "", fmt.Errorf("unexpected package details %q", out)
	}
	return f[0], f[1], f[2], nil
}

// Older implements System.
func (Debian) Older(ctx context.Context, a, b string) bool {
	_, err := run(ctx, "dpkg", "--compare-versions", a, "lt", b)
	return err == nil
}

// Install implements System. apt waits for its lock (unattended-upgrades
// may hold it) and resolves new dependencies; config files that were
// edited are kept.
func (Debian) Install(ctx context.Context, deb string) error {
	_, err := run(ctx, "apt-get", "install", "-y", "--no-install-recommends", "--allow-downgrades", "--reinstall",
		"-o", "DPkg::Lock::Timeout=300", "-o", "Dpkg::Options::=--force-confdef", "-o", "Dpkg::Options::=--force-confold", deb)
	return err
}

// Repair implements System.
func (Debian) Repair(ctx context.Context) {
	_, _ = run(ctx, "dpkg", "--force-confold", "--configure", "-a")
}

// StopPanel implements System.
func (Debian) StopPanel(ctx context.Context) error {
	_, err := run(ctx, "systemctl", "stop", panelUnit)
	return err
}

// StartPanel implements System.
func (Debian) StartPanel(ctx context.Context) error {
	_, _ = run(ctx, "systemctl", "reset-failed", panelUnit)
	_, err := run(ctx, "systemctl", "start", panelUnit)
	return err
}

// StartUpdate implements System.
func (Debian) StartUpdate(ctx context.Context) error {
	_, _ = run(ctx, "systemctl", "reset-failed", updateUnit)
	_, err := run(ctx, "systemctl", "start", "--no-block", updateUnit)
	return err
}

// RunFirewall implements System.
func (Debian) RunFirewall(ctx context.Context) error {
	_, _ = run(ctx, "systemctl", "reset-failed", fwUnit)
	_, err := run(ctx, "systemctl", "start", fwUnit)
	return err
}

// RunGate implements System. The unit counts as started since the machine
// started, so it has to be restarted to run again.
func (Debian) RunGate(ctx context.Context) error {
	_, _ = run(ctx, "systemctl", "reset-failed", gateUnit)
	_, err := run(ctx, "systemctl", "restart", gateUnit)
	return err
}

// StartTailscale implements System.
func (Debian) StartTailscale(ctx context.Context) error {
	_, _ = run(ctx, "systemctl", "reset-failed", tsUnit)
	_, err := run(ctx, "systemctl", "start", "--no-block", tsUnit)
	return err
}

// Command implements System.
func (Debian) Command(ctx context.Context, name string, args ...string) (string, error) {
	return run(ctx, name, args...)
}

// PanelLog implements System.
func (Debian) PanelLog(ctx context.Context, since time.Time) string {
	out, err := run(ctx, "journalctl", "-u", panelUnit, "--no-pager", "-o", "cat", "-n", "30",
		"--since", fmt.Sprintf("@%d", since.Unix()))
	if err != nil {
		return ""
	}
	return tail(out, 4000)
}

// Crashes implements System.
func (Debian) Crashes(ctx context.Context) int {
	out, err := run(ctx, "systemctl", "show", "-p", "NRestarts", "--value", panelUnit)
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(out)
	return n
}

// Healthy implements System.
func (d Debian) Healthy(ctx context.Context) error {
	if _, err := run(ctx, "systemctl", "is-active", "--quiet", panelUnit); err != nil {
		return fmt.Errorf("the panel is not running")
	}
	return CheckReady(ctx, d.ConfigPath)
}

// CheckReady asks the panel of this machine whether it is ready.
func CheckReady(ctx context.Context, configPath string) error {
	cfg, err := config.Load(configPath)
	if err != nil {
		return err
	}
	addr, err := cfg.ResolveListen()
	if err != nil {
		return err
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	switch host {
	case "", "0.0.0.0":
		host = "127.0.0.1"
	case "::":
		host = "::1"
	}
	scheme := "http"
	tc := &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12} //nolint:gosec // a health check of this machine's own panel; nothing is sent
	if cfg.TLS.Mode != config.TLSNone {
		scheme = "https"
		if len(cfg.TLS.Domains) > 0 {
			tc.ServerName = cfg.TLS.Domains[0]
		}
	}
	cl := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{TLSClientConfig: tc, DisableKeepAlives: true}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, scheme+"://"+net.JoinHostPort(host, port)+"/readyz", nil)
	if err != nil {
		return err
	}
	resp, err := cl.Do(req) //nolint:gosec // the panel's own address from its root-owned config
	if err != nil {
		return fmt.Errorf("the panel does not answer: %w", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("the panel says it is not ready (%s)", resp.Status)
	}
	return nil
}

func isRoot() bool { return os.Geteuid() == 0 }
