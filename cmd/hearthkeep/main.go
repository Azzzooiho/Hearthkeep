// SPDX-License-Identifier: AGPL-3.0-or-later

// Command hearthkeep is the Hearthkeep game server panel.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/azzzooiho/hearthkeep/internal/agent/dockerx"
	"github.com/azzzooiho/hearthkeep/internal/app"
	"github.com/azzzooiho/hearthkeep/internal/backupdisk"
	"github.com/azzzooiho/hearthkeep/internal/config"
	"github.com/azzzooiho/hearthkeep/internal/container"
	"github.com/azzzooiho/hearthkeep/internal/controller/api"
	"github.com/azzzooiho/hearthkeep/internal/controller/auth"
	"github.com/azzzooiho/hearthkeep/internal/controller/gate"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/db"
	"github.com/azzzooiho/hearthkeep/internal/helper"
	"github.com/azzzooiho/hearthkeep/internal/logging"
	"github.com/azzzooiho/hearthkeep/internal/version"
	"github.com/azzzooiho/hearthkeep/internal/zram"
)

const usage = `Hearthkeep — self-hosted game server panel

Usage:
  hearthkeep <command> [flags]

Commands:
  serve          Run the panel (controller + local node agent)
  setup-token    Print the one-time token for the first-run setup wizard
  reset-password Set a new password for an account (reads it from stdin)
  reset-2fa      Turn off two-step login for an account that lost its phone
  backup-disk    Prepare a second disk for copies of backups (run with sudo)
  compressed-memory  Let games keep more in memory by compressing it (run with sudo)
  open-panel     Let every device reach the panel again, if you locked yourself out (run with sudo)
  uninstall      Remove panel-managed containers and, with --delete-game-data, all data
  version        Print version information
  healthcheck    Exit with an error unless the panel is up and ready
  openapi        Print the REST API's OpenAPI 3.1 document (JSON)

Run 'hearthkeep <command> -h' for the flags of a command.
`

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return errors.New("no command given")
	}
	cmd, rest := args[0], args[1:]
	if container.Active() {
		switch cmd {
		case "version", "--version", "-v", "openapi", "help", "-h", "--help", container.JobCommand:
		case "backup-disk":
			return errors.New("this does not work in a container; docs/docker.md explains how to connect a backup disk")
		case "compressed-memory":
			return errors.New("this does not work in a container; docs/compressed-memory.md has the commands for the machine itself")
		default:
			if err := container.Enter(); err != nil {
				return err
			}
		}
	}
	switch cmd {
	case "serve":
		return serve(rest, stderr)
	case "healthcheck":
		return helper.CheckReady(context.Background(), configPath())
	case container.UpdateCommand:
		return containerUpdate()
	case container.JobCommand:
		return container.RunJob(context.Background(), rest, stdout, slog.New(slog.NewTextHandler(stderr, nil)))
	case "setup-token":
		return setupToken(rest, stdout, stderr)
	case "reset-password":
		return resetPassword(rest, stdin, stdout, stderr)
	case "reset-2fa":
		return resetTwoFactor(rest, stdout, stderr)
	case "backup-disk":
		return backupDisk(rest, stdin, stdout, stderr)
	case "compressed-memory":
		return compressedMemory(rest, stdout, stderr)
	case "open-panel":
		return openPanel(rest, stdout, stderr)
	case "uninstall":
		return uninstall(rest, stdin, stdout, stderr)
	case "version", "--version", "-v":
		fmt.Fprintln(stdout, version.String())
		return nil
	case "openapi":
		spec, err := api.SpecJSON()
		if err != nil {
			return err
		}
		_, err = stdout.Write(spec)
		return err
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return nil
	default:
		fmt.Fprint(stderr, usage)
		return fmt.Errorf("unknown command %q", cmd)
	}
}

func configPath() string {
	if v := os.Getenv("HEARTHKEEP_CONFIG"); v != "" {
		return v
	}
	return config.DefaultPath
}

// containerUpdate replaces the panel's container; see internal/container.
func containerUpdate() error {
	cfg, err := config.Load(configPath())
	if err != nil {
		return err
	}
	dc, err := dockerx.New(cfg.Docker.Host)
	if err != nil {
		return err
	}
	defer func() { _ = dc.Close() }()
	// Not tied to a signal: stopping half-way is worse than finishing.
	return container.Apply(context.Background(), dc.API(), cfg, configPath(), logging.Setup(cfg.Log.Format, cfg.Log.Level))
}

// openContainerGate removes the panel's firewall rules with a helper
// container.
func openContainerGate(ctx context.Context, cfg config.Config) error {
	dc, err := dockerx.New(cfg.Docker.Host)
	if err != nil {
		return err
	}
	defer func() { _ = dc.Close() }()
	return container.NewJobs(container.NewSelf(dc.API()), cfg, "", slog.Default()).OpenGate(ctx)
}

func configFlag(fs *flag.FlagSet) *string {
	return fs.String("config", configPath(), "path to config.yaml (env HEARTHKEEP_CONFIG)")
}

func serve(args []string, stderr io.Writer) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	cfgPath := configFlag(fs)
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return err
	}
	log := logging.Setup(cfg.Log.Format, cfg.Log.Level)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	a, err := app.New(ctx, cfg, log, app.Options{})
	if err != nil {
		return err
	}
	defer a.Close()
	return a.Serve(ctx)
}

func setupToken(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("setup-token", flag.ContinueOnError)
	fs.SetOutput(stderr)
	cfgPath := configFlag(fs)
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return err
	}
	tok, err := auth.SetupToken{Path: cfg.SetupTokenPath()}.Read()
	switch {
	case err == nil:
		fmt.Fprintln(stdout, tok)
		return nil
	case errors.Is(err, os.ErrNotExist):
		return errors.New("no setup token: first-run setup is already complete, or the panel has not started yet (" + inPackage("systemctl status hearthkeep", "docker compose logs") + ")")
	case errors.Is(err, os.ErrPermission):
		return fmt.Errorf("cannot read %s: run this command with sudo", cfg.SetupTokenPath())
	default:
		return err
	}
}

func backupDisk(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("backup-disk", flag.ContinueOnError)
	fs.SetOutput(stderr)
	remove := fs.Bool("remove", false, "stop using the backup disk, so that it can be unplugged; its files stay on it")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: sudo hearthkeep backup-disk [--remove]")
		fmt.Fprintln(stderr, "Prepares an empty disk for second copies of all backups.")
		fmt.Fprintln(stderr, "It asks before it erases anything.")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		fs.Usage()
		return errors.New("backup-disk takes no names; it shows the disks to choose from")
	}
	if os.Geteuid() != 0 {
		return errors.New("this needs administrator rights. Run: sudo hearthkeep backup-disk")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	s := backupdisk.New(stdin, stdout)
	if *remove {
		return s.Remove(ctx)
	}
	return s.Prepare(ctx)
}

func compressedMemory(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("compressed-memory", flag.ContinueOnError)
	fs.SetOutput(stderr)
	remove := fs.Bool("remove", false, "turn compressed memory off again")
	start := fs.Bool("start", false, "turn it on until the next restart (used by the system service)")
	stop := fs.Bool("stop", false, "turn it off until the next restart (used by the system service)")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: sudo hearthkeep compressed-memory [--remove]")
		fmt.Fprintln(stderr, "Lets the system compress memory that games are not using right now.")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		fs.Usage()
		return errors.New("compressed-memory takes no names")
	}
	if os.Geteuid() != 0 {
		return errors.New("this needs administrator rights. Run: sudo hearthkeep compressed-memory")
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	s := zram.New(stdout)
	switch {
	case *start:
		return s.Start(ctx)
	case *stop:
		return s.Stop(ctx)
	case *remove:
		return s.Disable(ctx)
	}
	return s.Enable(ctx)
}

// inPackage picks the words for how the panel was installed.
func inPackage(pkg, docker string) string {
	if container.Active() {
		return docker
	}
	return pkg
}

const deleteConfirmation = "delete my game data"

func uninstall(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("uninstall", flag.ContinueOnError)
	fs.SetOutput(stderr)
	cfgPath := configFlag(fs)
	deleteData := fs.Bool("delete-game-data", false, "also delete ALL game data, backups and the panel database")
	yes := fs.Bool("yes", false, "do not ask for confirmation (for scripts; dangerous with --delete-game-data)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return err
	}

	fmt.Fprintln(stdout, "This removes every game server container managed by Hearthkeep.")
	if *deleteData {
		fmt.Fprintf(stdout, "It also PERMANENTLY DELETES all game data, backups and the panel database in %s.\n", cfg.DataDir)
	} else {
		fmt.Fprintf(stdout, "Game data and backups in %s are kept.\n", cfg.DataDir)
	}
	if !*yes {
		want := "yes"
		if *deleteData {
			want = deleteConfirmation
		}
		fmt.Fprintf(stdout, "Type %q to continue: ", want)
		line, _ := bufio.NewReader(stdin).ReadString('\n')
		if strings.TrimSpace(line) != want {
			return errors.New("aborted")
		}
	}

	ctx := context.Background()
	if container.Active() {
		if err := openContainerGate(ctx, cfg); err != nil {
			fmt.Fprintf(stderr, "warning: the panel's firewall rules stay until the machine restarts: %v\n", err)
		}
	}
	dc, err := dockerx.New(cfg.Docker.Host)
	if err == nil {
		n, rmErr := dc.RemoveManagedContainers(ctx)
		_ = dc.Close()
		if rmErr != nil {
			fmt.Fprintf(stderr, "warning: could not remove containers: %v\n", rmErr)
		} else {
			fmt.Fprintf(stdout, "Removed %d container(s).\n", n)
		}
	} else {
		fmt.Fprintf(stderr, "warning: Docker unavailable: %v\n", err)
	}

	if *deleteData {
		if err := removeDataDir(cfg.DataDir); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Deleted %s.\n", cfg.DataDir)
	}
	fmt.Fprintln(stdout, "Now remove the "+inPackage("package with: sudo apt remove hearthkeep", "panel with: docker compose down"))
	return nil
}

// removeDataDir deletes the data directory, refusing obviously wrong paths.
func removeDataDir(dir string) error {
	clean := filepath.Clean(dir)
	switch clean {
	case "/", "/var", "/var/lib", "/home", "/root", "/etc", "/usr", "/srv", "/opt":
		return fmt.Errorf("refusing to delete %s", clean)
	}
	if !filepath.IsAbs(clean) || strings.Count(clean, "/") < 2 {
		return fmt.Errorf("refusing to delete %s", clean)
	}
	if !container.Active() {
		return os.RemoveAll(clean)
	}
	// In a container the folder itself is a mount and has to stay.
	es, err := os.ReadDir(clean)
	for _, e := range es {
		err = errors.Join(err, os.RemoveAll(filepath.Join(clean, e.Name())))
	}
	return err
}

func resetPassword(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("reset-password", flag.ContinueOnError)
	fs.SetOutput(stderr)
	cfgPath := configFlag(fs)
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: sudo -u hearthkeep hearthkeep reset-password [--config FILE] USERNAME")
		fmt.Fprintln(stderr, "Reads the new password from the first line of standard input.")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		fs.Usage()
		return errors.New("give exactly one username")
	}
	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return err
	}
	// Writing the database as root would leave root-owned WAL files that the
	// service cannot open.
	if st, err := os.Stat(cfg.DBPath()); err == nil {
		if sys, ok := st.Sys().(*syscall.Stat_t); ok && os.Geteuid() == 0 && sys.Uid != 0 {
			return errors.New("run this as the service user: sudo -u hearthkeep hearthkeep reset-password " + fs.Arg(0))
		}
	} else {
		return fmt.Errorf("database not found at %s: %w", cfg.DBPath(), err)
	}

	fmt.Fprint(stderr, "New password: ")
	line, err := bufio.NewReader(stdin).ReadString('\n')
	if err != nil && line == "" {
		return errors.New("no password given on standard input")
	}
	pw := strings.TrimRight(line, "\r\n")
	fmt.Fprintln(stderr)
	if err := auth.ValidatePassword(pw); err != nil {
		return err
	}

	ctx := context.Background()
	database, err := db.Open(ctx, cfg.DBPath(), nil)
	if err != nil {
		return err
	}
	defer func() { _ = database.Close() }()
	st := store.New(database)
	u, err := st.UserByUsername(ctx, fs.Arg(0))
	if errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("no account named %q", fs.Arg(0))
	}
	if err != nil {
		return err
	}
	hash, err := auth.NewHasher(auth.DefaultParams, 1).Hash(ctx, pw)
	if err != nil {
		return err
	}
	if err := st.SetPasswordHash(ctx, u.ID, hash); err != nil {
		return err
	}
	if err := st.DeleteUserSessions(ctx, u.ID); err != nil {
		return err
	}
	uid := u.ID
	_ = st.Audit(ctx, store.AuditEntry{UserID: &uid, Username: u.Username, Action: "user.password_reset_cli", Target: "user:" + strconv.FormatInt(u.ID, 10)})
	fmt.Fprintf(stdout, "Password for %s changed; existing sessions were signed out.\n", u.Username)
	fmt.Fprintln(stdout, "If the account is locked out after failed logins, restart the panel: "+inPackage("sudo systemctl restart hearthkeep", "docker compose restart"))
	return nil
}

// openStoreAsServiceUser opens the panel database, refusing to run as root
// on a database the service user owns: root-owned WAL files would stop the
// service from opening it.
func openStoreAsServiceUser(ctx context.Context, cfgPath, command, username string) (*store.Store, func(), error) {
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return nil, nil, err
	}
	if st, err := os.Stat(cfg.DBPath()); err == nil {
		if sys, ok := st.Sys().(*syscall.Stat_t); ok && os.Geteuid() == 0 && sys.Uid != 0 {
			return nil, nil, fmt.Errorf("run this as the service user: sudo -u hearthkeep hearthkeep %s %s", command, username)
		}
	} else {
		return nil, nil, fmt.Errorf("database not found at %s: %w", cfg.DBPath(), err)
	}
	database, err := db.Open(ctx, cfg.DBPath(), nil)
	if err != nil {
		return nil, nil, err
	}
	return store.New(database), func() { _ = database.Close() }, nil
}

// openPanel is the way back in for someone the gate keeps out. The rules
// need root and the setting the panel's own user, so it runs itself twice.
func openPanel(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("open-panel", flag.ContinueOnError)
	fs.SetOutput(stderr)
	cfgPath := configFlag(fs)
	setting := fs.Bool("setting", false, "change only the panel's setting (used by this command itself)")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: "+inPackage("sudo hearthkeep open-panel", "docker compose exec hearthkeep hearthkeep open-panel"))
		fmt.Fprintln(stderr, "Lets every device reach the panel's sign-in page again, if you locked yourself out.")
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	ctx := context.Background()
	if *setting || container.Active() {
		st, closeDB, err := openStoreAsServiceUser(ctx, *cfgPath, "open-panel", "--setting")
		if err != nil {
			return err
		}
		defer closeDB()
		_ = st.Audit(ctx, store.AuditEntry{Username: "system", Action: "gate.panel_opened"})
		if err := st.SetSetting(ctx, gate.PanelSetting, "0"); err != nil || !container.Active() {
			return err
		}
		cfg, err := config.Load(*cfgPath)
		if err != nil {
			return err
		}
		if err := openContainerGate(ctx, cfg); err != nil {
			return err
		}
		fmt.Fprintln(stdout, "The panel answers every device again after a restart: docker compose restart")
		return nil
	}
	if os.Geteuid() != 0 {
		return errors.New("this needs administrator rights. Run: sudo hearthkeep open-panel")
	}
	for _, c := range [][]string{
		{"runuser", "-u", "hearthkeep", "--", "/usr/bin/hearthkeep", "open-panel", "--setting", "--config", *cfgPath},
		{"/usr/lib/hearthkeep/hearthkeep-helper", "open-gate"},
		{"systemctl", "restart", "hearthkeep.service"}, // it reads the setting and puts the fence back
	} {
		cmd := exec.CommandContext(ctx, c[0], c[1:]...) //nolint:gosec // fixed programs
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("%s: %w: %s", c[0], err, strings.TrimSpace(string(out)))
		}
	}
	fmt.Fprintln(stdout, "The panel answers every device again. Close it on the Safety check page when you are back in.")
	return nil
}

func resetTwoFactor(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("reset-2fa", flag.ContinueOnError)
	fs.SetOutput(stderr)
	cfgPath := configFlag(fs)
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: sudo -u hearthkeep hearthkeep reset-2fa [--config FILE] USERNAME")
		fmt.Fprintln(stderr, "Turns off two-step login and deletes the recovery codes; the account signs in with its password and sets it up again.")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		fs.Usage()
		return errors.New("give exactly one username")
	}
	ctx := context.Background()
	st, closeDB, err := openStoreAsServiceUser(ctx, *cfgPath, "reset-2fa", fs.Arg(0))
	if err != nil {
		return err
	}
	defer closeDB()
	u, err := st.UserByUsername(ctx, fs.Arg(0))
	if errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("no account named %q", fs.Arg(0))
	}
	if err != nil {
		return err
	}
	if err := st.DisableTOTP(ctx, u.ID); err != nil {
		return err
	}
	if err := st.DeleteUserSessions(ctx, u.ID); err != nil {
		return err
	}
	uid := u.ID
	_ = st.Audit(ctx, store.AuditEntry{UserID: &uid, Username: u.Username, Action: "user.two_factor_reset_cli", Target: "user:" + strconv.FormatInt(u.ID, 10)})
	fmt.Fprintf(stdout, "Two-step login for %s is off. Sign in with the password and turn it on again on the Your account page.\n", u.Username)
	return nil
}
