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
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/azzzooiho/free-amp/internal/agent/dockerx"
	"github.com/azzzooiho/free-amp/internal/app"
	"github.com/azzzooiho/free-amp/internal/config"
	"github.com/azzzooiho/free-amp/internal/controller/api"
	"github.com/azzzooiho/free-amp/internal/controller/auth"
	"github.com/azzzooiho/free-amp/internal/logging"
	"github.com/azzzooiho/free-amp/internal/version"
)

const usage = `Hearthkeep — self-hosted game server panel

Usage:
  hearthkeep <command> [flags]

Commands:
  serve          Run the panel (controller + local node agent)
  setup-token    Print the one-time token for the first-run setup wizard
  uninstall      Remove panel-managed containers and, with --delete-game-data, all data
  version        Print version information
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
	switch cmd {
	case "serve":
		return serve(rest, stderr)
	case "setup-token":
		return setupToken(rest, stdout, stderr)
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

func configFlag(fs *flag.FlagSet) *string {
	def := config.DefaultPath
	if v := os.Getenv("HEARTHKEEP_CONFIG"); v != "" {
		def = v
	}
	return fs.String("config", def, "path to config.yaml (env HEARTHKEEP_CONFIG)")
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
		return errors.New("no setup token: first-run setup is already complete, or the panel has not started yet (systemctl status hearthkeep)")
	case errors.Is(err, os.ErrPermission):
		return fmt.Errorf("cannot read %s: run this command with sudo", cfg.SetupTokenPath())
	default:
		return err
	}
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
	fmt.Fprintln(stdout, "Now remove the package with: sudo apt remove hearthkeep")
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
	return os.RemoveAll(clean)
}
