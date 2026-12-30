// SPDX-License-Identifier: AGPL-3.0-or-later

// Command hearthkeep-helper does the few jobs that need root for the
// Hearthkeep panel. systemd runs it; it is not meant to be run by hand.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/config"
	"github.com/azzzooiho/hearthkeep/internal/helper"
	"github.com/azzzooiho/hearthkeep/internal/netinfo"
)

const usage = `hearthkeep-helper runs as root for the Hearthkeep panel. systemd starts it:
  serve      answer the panel's requests (hearthkeep-helper.socket)
  apply      carry out a prepared update (hearthkeep-update.service)
  firewall   check, open or close a game port (hearthkeep-firewall.service)
  gate       load Hearthkeep's own firewall rules (hearthkeep-gate.service)
  open-gate  remove those rules, now and for good
  tailscale  install Tailscale (hearthkeep-tailscale.service)
`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) != 1 {
		fmt.Fprint(os.Stderr, usage)
		return fmt.Errorf("expected one command")
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	cfg, err := config.Load(config.DefaultPath)
	if err != nil {
		return err
	}
	h := helper.New(helper.StateDir, cfg.DataDir, helper.Debian{ConfigPath: config.DefaultPath}, log)
	h.OwnPorts = cfg.OwnPorts()
	switch args[0] {
	case "serve":
		ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
		defer stop()
		lis, err := helper.ActivationListener()
		if err != nil {
			return err
		}
		return h.Serve(ctx, lis, 5*time.Minute)
	case "apply":
		// Not tied to a signal: stopping half-way is worse than finishing.
		return h.Apply(context.Background())
	case "firewall":
		return h.ApplyFirewall(context.Background())
	case "gate":
		return h.ApplyGate(context.Background(), netinfo.ReadNeighbourhood())
	case "open-gate":
		return h.OpenGate(context.Background())
	case "tailscale":
		// Finish a package installation that has begun.
		return h.ApplyTailscale(context.Background())
	default:
		fmt.Fprint(os.Stderr, usage)
		return fmt.Errorf("unknown command %q", args[0])
	}
}
