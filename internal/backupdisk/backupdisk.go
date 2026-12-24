// SPDX-License-Identifier: AGPL-3.0-or-later

// Package backupdisk prepares a disk for second copies of backups. It runs
// in the terminal, as root, by the machine's owner. The panel itself has no
// way to do any of this.
package backupdisk

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/azzzooiho/hearthkeep/internal/config"
)

// Label marks a disk this command prepared, so that it can be used again
// without erasing it, also on another machine.
const Label = "hearthkeep"

const (
	unitName = "mnt-hearthkeep.mount" // systemd wants the path in the name
	unitDir  = "/etc/systemd/system"
	owner    = "hearthkeep"
	minSize  = 1 << 30
)

// Setup talks to the person at the terminal and to the system.
type Setup struct {
	in  *bufio.Reader
	out io.Writer

	// Replaced in tests.
	run     func(ctx context.Context, name string, args ...string) ([]byte, error)
	inUse   func(path string) error
	makeDir func() error
	unitDir string
	mount   string
}

// New returns a Setup for this machine.
func New(in io.Reader, out io.Writer) *Setup {
	return &Setup{in: bufio.NewReader(in), out: out, run: run, inUse: inUse, makeDir: makeDir, unitDir: unitDir, mount: config.BackupDiskMount}
}

func run(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...) //nolint:gosec // fixed programs; disks come from lsblk
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if errors.Is(err, exec.ErrNotFound) {
		return nil, fmt.Errorf("the program %s is missing. Install it with: apt install util-linux e2fsprogs", name)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w: %s", name, err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

// inUse asks the kernel for the disk alone, which it refuses while any part
// of the disk is mounted or belongs to something else.
func inUse(path string) error {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_EXCL|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	return unix.Close(fd)
}

func makeDir() error {
	u, err := user.Lookup(owner)
	if err != nil {
		return fmt.Errorf("the panel is not installed on this machine: %w", err)
	}
	uid, err1 := strconv.Atoi(u.Uid)
	gid, err2 := strconv.Atoi(u.Gid)
	if err := errors.Join(err1, err2); err != nil {
		return err
	}
	// The disk may come from another machine, where the numbers differ. The
	// panel can write here, so its files are only touched through a root
	// that no link leads out of.
	root, err := os.OpenRoot(config.BackupDiskMount)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	return ownCopies(root, uid, gid)
}

// ownCopies makes the folder for the copies and gives everything in it to
// the panel.
func ownCopies(root *os.Root, uid, gid int) error {
	const dir = "copies"
	if err := root.Mkdir(dir, 0o750); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	if fi, err := root.Lstat(dir); err != nil {
		return err
	} else if !fi.IsDir() {
		return errors.New("the disk holds something else named “copies”. Rename it and run the command again")
	}
	return fs.WalkDir(root.FS(), dir, func(p string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		return root.Lchown(p, uid, gid)
	})
}

// Disk is a disk or partition as lsblk shows it.
type Disk struct {
	Path        string    `json:"path"`
	Type        string    `json:"type"`
	Size        int64     `json:"size"`
	FSType      string    `json:"fstype"`
	Label       string    `json:"label"`
	UUID        string    `json:"uuid"`
	MountPoints []*string `json:"mountpoints"`
	Model       string    `json:"model"`
	Tran        string    `json:"tran"`
	RO          bool      `json:"ro"`
	Children    []Disk    `json:"children"`
}

// free says whether nothing uses the disk or a part of it.
func (d *Disk) free() bool {
	for _, m := range d.MountPoints {
		if m != nil && *m != "" {
			return false
		}
	}
	// Disks that belong to a bigger whole are left alone, also when that is
	// not running now.
	if strings.HasSuffix(d.FSType, "_member") || strings.HasPrefix(d.FSType, "crypto_") {
		return false
	}
	for i := range d.Children {
		if d.Children[i].Type != "part" || !d.Children[i].free() {
			return false
		}
	}
	return true
}

// ours returns the part of the disk that holds copies already, or nil.
func (d *Disk) ours() *Disk {
	if d.FSType == "ext4" && d.Label == Label && d.UUID != "" {
		return d
	}
	for i := range d.Children {
		if o := d.Children[i].ours(); o != nil {
			return o
		}
	}
	return nil
}

func (d *Disk) contents() string {
	if d.ours() != nil {
		return "is a Hearthkeep backup disk already"
	}
	var parts []string
	for _, p := range append([]Disk{*d}, d.Children...) {
		if p.FSType == "" {
			continue
		}
		s := p.FSType
		if p.Label != "" {
			s += " “" + clean(p.Label) + "”"
		}
		parts = append(parts, s)
	}
	switch {
	case len(parts) > 0:
		return "has files or an old system on it (" + strings.Join(parts, ", ") + ")"
	case len(d.Children) > 0:
		return "is divided into parts, so there may be something on it"
	}
	return "looks empty"
}

func (d *Disk) title() string {
	name := clean(d.Model)
	if name == "" {
		name = "Disk"
	}
	if d.Tran == "usb" {
		name += " (USB)"
	}
	return fmt.Sprintf("%s, %s, %s", name, size(d.Size), filepath.Base(d.Path))
}

// clean keeps what a disk says about itself from playing with the terminal.
func clean(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if !strconv.IsPrint(r) {
			return -1
		}
		return r
	}, s))
}

func size(n int64) string {
	if n >= 1e12 {
		return fmt.Sprintf("%.1f TB", float64(n)/1e12)
	}
	return fmt.Sprintf("%.0f GB", float64(n)/1e9)
}

// disks lists the disks that may be used.
func (s *Setup) disks(ctx context.Context) ([]Disk, error) {
	out, err := s.run(ctx, "lsblk", "--json", "--bytes", "--output", "PATH,TYPE,SIZE,FSTYPE,LABEL,UUID,MOUNTPOINTS,MODEL,TRAN,RO")
	if err != nil {
		return nil, err
	}
	var l struct {
		Disks []Disk `json:"blockdevices"`
	}
	if err := json.Unmarshal(out, &l); err != nil {
		return nil, fmt.Errorf("read the list of disks: %w", err)
	}
	return slices.DeleteFunc(l.Disks, func(d Disk) bool {
		return d.Type != "disk" || d.RO || d.Size < minSize || !strings.HasPrefix(d.Path, "/dev/") ||
			strings.HasPrefix(d.Path, "/dev/zram") || !d.free() || s.inUse(d.Path) != nil
	}), nil
}

func (s *Setup) say(format string, args ...any) { _, _ = fmt.Fprintf(s.out, format+"\n", args...) }

func (s *Setup) ask(question string) (string, error) {
	_, _ = fmt.Fprint(s.out, question)
	line, err := s.in.ReadString('\n')
	if err != nil && line == "" {
		return "", errors.New("stopped; nothing was changed")
	}
	return strings.TrimSpace(line), nil
}

// ErrStopped is returned when the person did not confirm.
var ErrStopped = errors.New("stopped; nothing was changed")

// Prepare lets the person choose a disk, erases it when they confirm, and
// connects it. A disk that was prepared before is only connected.
func (s *Setup) Prepare(ctx context.Context) error {
	if _, err := os.Stat(filepath.Join(s.unitDir, unitName)); err == nil {
		if _, err := s.run(ctx, "systemctl", "is-active", "--quiet", unitName); err == nil {
			s.say("A backup disk is already connected. To use another one, run this first:\n  hearthkeep backup-disk --remove")
			return nil
		}
	}
	list, err := s.disks(ctx)
	if err != nil {
		return err
	}
	if len(list) == 0 {
		s.say("No second disk was found. Disks that are in use are not shown.")
		s.say("If this is a virtual machine, first pass the disk on to it. The Backup disk page in the panel shows how.")
		return errors.New("no disk to use")
	}
	s.say("Disks that can be used:\n")
	for i := range list {
		s.say("  %d) %s\n     It %s.", i+1, list[i].title(), list[i].contents())
	}
	answer, err := s.ask("\nType the number of the disk for your backups, or press Enter to stop: ")
	if err != nil {
		return err
	}
	n, err := strconv.Atoi(answer)
	if err != nil || n < 1 || n > len(list) {
		return ErrStopped
	}
	d := &list[n-1]
	uuid := ""
	if o := d.ours(); o != nil {
		s.say("\nThis disk already holds Hearthkeep backups. They stay as they are.")
		uuid = o.UUID
	} else if uuid, err = s.erase(ctx, d); err != nil {
		return err
	}
	if err := s.connect(ctx, uuid); err != nil {
		return err
	}
	s.say("\nDone. The backup disk is ready.")
	s.say("The panel starts copying your backups to it within 5 minutes.")
	s.say("You can follow it on the Backup disk page.")
	return nil
}

func (s *Setup) erase(ctx context.Context, d *Disk) (string, error) {
	word := "erase " + filepath.Base(d.Path)
	s.say("\nEVERYTHING on this disk will be deleted, and that cannot be undone:")
	s.say("  %s", d.title())
	answer, err := s.ask("Type “" + word + "” to go on, or press Enter to stop: ")
	if err != nil {
		return "", err
	}
	if answer != word {
		return "", ErrStopped
	}
	// Someone may have plugged disks in and out while the question waited.
	now, err := s.disks(ctx)
	if err != nil {
		return "", err
	}
	if !slices.ContainsFunc(now, func(x Disk) bool {
		return x.Path == d.Path && x.Size == d.Size && x.Model == d.Model && x.contents() == d.contents() && x.UUID == d.UUID
	}) {
		return "", errors.New("the disks changed in the meantime, so nothing was erased. Run the command again")
	}
	uuid, err := newUUID()
	if err != nil {
		return "", err
	}
	s.say("Preparing the disk. This can take a few minutes…")
	if _, err := s.run(ctx, "wipefs", "--all", "--quiet", d.Path); err != nil {
		return "", err
	}
	if _, err := s.run(ctx, "mkfs.ext4", "-q", "-F", "-m", "0", "-L", Label, "-U", uuid, d.Path); err != nil {
		return "", err
	}
	return uuid, nil
}

func newUUID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:]), nil
}

// Unit is the systemd unit that mounts the disk whenever it is plugged in.
// Nothing waits for the disk, so the machine starts without it, too.
// Programs on the disk cannot be run.
func Unit(uuid, mount string) string {
	dev := "dev-disk-by\\x2duuid-" + strings.ReplaceAll(uuid, "-", "\\x2d")
	return `# Written by "hearthkeep backup-disk". Remove it with "hearthkeep backup-disk --remove".
[Unit]
Description=Hearthkeep backup disk
Wants=systemd-fsck@` + dev + `.service
After=systemd-fsck@` + dev + `.service

[Mount]
What=/dev/disk/by-uuid/` + uuid + `
Where=` + mount + `
Type=ext4
Options=noexec,nosuid,nodev,noatime,errors=remount-ro

[Install]
WantedBy=` + dev + `.device
`
}

func validUUID(s string) bool {
	return len(s) == 36 && strings.Trim(s, "0123456789abcdef-") == ""
}

func (s *Setup) connect(ctx context.Context, uuid string) error {
	if !validUUID(uuid) {
		return errors.New("the disk has an unusual ID, so it was not connected")
	}
	// The folder belongs to root: without the disk nobody can write there.
	if err := os.MkdirAll(s.mount, 0o755); err != nil { //nolint:gosec // everyone may look into an empty folder
		return err
	}
	_, _ = s.run(ctx, "systemctl", "disable", "--now", unitName)                                                 // an older disk
	if err := os.WriteFile(filepath.Join(s.unitDir, unitName), []byte(Unit(uuid, s.mount)), 0o644); err != nil { //nolint:gosec // units are public
		return err
	}
	// Let the system notice the new disk before it is asked for.
	_, _ = s.run(ctx, "udevadm", "trigger", "--subsystem-match=block", "--settle")
	for _, args := range [][]string{{"daemon-reload"}, {"enable", "--quiet", unitName}, {"start", unitName}} {
		if _, err := s.run(ctx, "systemctl", args...); err != nil {
			return fmt.Errorf("connect the disk: %w", err)
		}
	}
	return s.makeDir()
}

// Remove disconnects the disk. Its files stay on it.
func (s *Setup) Remove(ctx context.Context) error {
	file := filepath.Join(s.unitDir, unitName)
	if _, err := os.Stat(file); errors.Is(err, os.ErrNotExist) {
		s.say("No backup disk is set up.")
		return nil
	}
	if _, err := s.run(ctx, "systemctl", "disable", "--now", unitName); err != nil {
		return fmt.Errorf("the disk is busy, perhaps with a copy. Try again in a few minutes: %w", err)
	}
	if err := os.Remove(file); err != nil {
		return err
	}
	if _, err := s.run(ctx, "systemctl", "daemon-reload"); err != nil {
		return err
	}
	s.say("You can unplug the disk now. The backups on it stay as they are.")
	s.say("Turn copying off on the Backup disk page, or the panel will tell you that the disk is missing.")
	return nil
}
