// SPDX-License-Identifier: AGPL-3.0-or-later

// Package zram turns on compressed memory: swap space that Linux keeps in
// memory itself, made smaller. It runs in the terminal and at the start of
// the machine, as root. The panel itself has no way to do any of this; it
// only reads how much is in use.
package zram

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// Unit is the systemd service that turns it on at every start.
const Unit = "hearthkeep-zram.service"

const (
	control = "sys/class/zram-control"
	// state remembers which device is ours, so that nobody else's is
	// turned off. It is gone after a restart, like the device.
	state = "run/hearthkeep-zram"
	// priority puts it before swap space on a disk, which is far slower.
	priority = "100"
)

var errRefused = errors.New("this machine does not allow it. In a Proxmox container (LXC) only the Proxmox machine itself can turn it on")

// Setup talks to the person at the terminal and to the system.
type Setup struct {
	out io.Writer

	// Replaced in tests.
	root string
	run  func(ctx context.Context, name string, args ...string) error
	put  func(path, value string) error
	wait time.Duration
}

// New returns a Setup for this machine.
func New(out io.Writer) *Setup {
	return &Setup{out: out, root: "/", run: run, put: put, wait: 250 * time.Millisecond}
}

func run(ctx context.Context, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...) //nolint:gosec // fixed programs, and a device number from the kernel
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%s: %w: %s", name, err, strings.TrimSpace(string(out)))
	}
	return nil
}

func (s *Setup) path(p string) string { return filepath.Join(s.root, p) }

func (s *Setup) read(p string) (string, error) {
	b, err := os.ReadFile(s.path(p))
	return strings.TrimSpace(string(b)), err
}

func (s *Setup) write(p, v string) error { return s.put(s.path(p), v) }

func put(path, value string) error {
	return os.WriteFile(path, []byte(value), 0o644) //nolint:gosec // kernel settings and a device number, nothing secret
}

// Enable turns it on now and at every start of the machine.
func (s *Setup) Enable(ctx context.Context) error {
	// Here first, so that a problem is explained in this terminal.
	if err := s.Start(ctx); err != nil {
		return err
	}
	if err := s.run(ctx, "systemctl", "enable", "--now", "--quiet", Unit); err != nil {
		return fmt.Errorf("compressed memory is on, but would be off after a restart: %w", err)
	}
	fmt.Fprintln(s.out, "It stays on after a restart of the machine.")
	fmt.Fprintln(s.out, "Now switch on “Compressed memory” on your server's Overview page, and restart that server.")
	return nil
}

// Disable turns it off, now and for good.
func (s *Setup) Disable(ctx context.Context) error {
	if err := s.Stop(ctx); err != nil {
		return err
	}
	if err := s.run(ctx, "systemctl", "disable", "--now", "--quiet", Unit); err != nil {
		return err
	}
	fmt.Fprintln(s.out, "Compressed memory is off.")
	return nil
}

// Start makes the space, half as large as the machine's memory. It leaves
// everything alone when there is such space already, whoever made it.
func (s *Setup) Start(ctx context.Context) (err error) {
	swaps, err := s.read("proc/swaps")
	if err != nil {
		return err
	}
	if len(Active(swaps)) > 0 {
		fmt.Fprintln(s.out, "Compressed memory is on.")
		return nil
	}
	mem, err := s.read("proc/meminfo")
	if err != nil {
		return err
	}
	size, err := halfMemory(mem)
	if err != nil {
		return err
	}
	if _, err := os.Stat(s.path(control)); err != nil {
		if err := s.run(ctx, "modprobe", "zram"); err != nil {
			return fmt.Errorf("%w (%w)", errRefused, err)
		}
	}
	id, err := s.read(control + "/hot_add") // reading makes a new device
	if err != nil {
		return fmt.Errorf("%w (%w)", errRefused, err)
	}
	if _, err := strconv.ParseUint(id, 10, 16); err != nil {
		return fmt.Errorf("unexpected answer from the system: %q", id)
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, s.drop(id))
		}
	}()
	block, dev := "sys/block/zram"+id, "/dev/zram"+id
	// zstd squeezes hardest. A kernel without it keeps its own choice.
	_ = s.write(block+"/comp_algorithm", "zstd")
	if err := s.write(block+"/disksize", strconv.FormatInt(size, 10)); err != nil {
		return err
	}
	if err := s.run(ctx, "mkswap", "--label", "hearthkeep", dev); err != nil {
		return err
	}
	if err := s.write(state, id); err != nil {
		return err
	}
	if err := s.run(ctx, "swapon", "--priority", priority, dev); err != nil {
		return errors.Join(err, os.Remove(s.path(state)))
	}
	fmt.Fprintf(s.out, "Compressed memory is on: room for %.1f GB.\n", float64(size)/(1<<30))
	return nil
}

// Stop puts everything back into normal memory and removes the space.
func (s *Setup) Stop(ctx context.Context) error {
	id, err := s.read(state)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := strconv.ParseUint(id, 10, 16); err != nil {
		return fmt.Errorf("%s holds %q instead of a number", s.path(state), id)
	}
	swaps, err := s.read("proc/swaps")
	if err != nil {
		return err
	}
	if _, on := Active(swaps)["zram"+id]; on {
		if err := s.run(ctx, "swapoff", "/dev/zram"+id); err != nil {
			return fmt.Errorf("there is not enough free memory to turn it off. Stop a game server and try again (%w)", err)
		}
	}
	if err := s.drop(id); err != nil {
		return err
	}
	return os.Remove(s.path(state))
}

// drop removes a device. The system may look at a disk for a moment after it
// changed, and refuses this meanwhile.
func (s *Setup) drop(id string) error {
	var err error
	for range 20 {
		if err = s.write("sys/block/zram"+id+"/reset", "1"); err == nil {
			err = s.write(control+"/hot_remove", id)
		}
		if !errors.Is(err, unix.EBUSY) {
			return err
		}
		time.Sleep(s.wait)
	}
	return err
}

// State says whether the machine compresses memory, and whether it was us who
// set that up. root is put before system paths; it is empty outside tests.
func State(root string) (on, ours bool, err error) {
	s := &Setup{root: filepath.Join("/", root)}
	swaps, err := s.read("proc/swaps")
	if err != nil {
		return false, false, err
	}
	active := Active(swaps)
	id, err := s.read(state)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, false, err
	}
	_, ours = active["zram"+id]
	return len(active) > 0, ours, nil
}

// Active reads /proc/swaps: the size in bytes of each compressed device in use,
// by name (zram1). Linux leaves out /dev when the program that turned a device
// on had its own view of the disks, so only the last part of the path counts.
func Active(swaps string) map[string]uint64 {
	on := map[string]uint64{}
	for line := range strings.Lines(swaps) {
		f := strings.Fields(line)
		if len(f) < 3 || f[1] != "partition" {
			continue
		}
		name := path.Base(f[0])
		n, ok := strings.CutPrefix(name, "zram")
		if _, err := strconv.ParseUint(n, 10, 16); !ok || err != nil {
			continue
		}
		if kb, err := strconv.ParseUint(f[2], 10, 64); err == nil {
			on[name] = kb * 1024
		}
	}
	return on
}

func halfMemory(meminfo string) (int64, error) {
	for line := range strings.Lines(meminfo) {
		if f := strings.Fields(line); len(f) >= 2 && f[0] == "MemTotal:" {
			kb, err := strconv.ParseInt(f[1], 10, 64)
			if err != nil || kb <= 0 {
				break
			}
			return kb * 1024 / 2 &^ (1<<20 - 1), nil
		}
	}
	return 0, errors.New("cannot read how much memory this machine has")
}
