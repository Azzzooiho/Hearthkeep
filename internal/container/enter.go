// SPDX-License-Identifier: AGPL-3.0-or-later

package container

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"syscall"

	"golang.org/x/sys/unix"

	"github.com/azzzooiho/hearthkeep/internal/config"
)

// defaultID is the user the panel becomes when nothing else is said; it is
// the first user of most Linux systems.
const defaultID = 1000

// exampleConfig is the config.yaml the image brings along.
const exampleConfig = "/usr/share/hearthkeep/config.yaml"

// Enter gives up root. The container starts as root only to hand new, empty
// folders to the panel's user and to join the Docker socket's group; then
// this program starts again as that user. It returns at once when the
// process is not root, which is also how the second start gets past it.
func Enter() error {
	if os.Geteuid() != 0 {
		return firstConfig()
	}
	data := config.Default().DataDir
	if v := os.Getenv("HEARTHKEEP_DATA_DIR"); v != "" {
		data = v
	}
	uid, gid, err := pickUser(data, os.Getenv("PUID"), os.Getenv("PGID"))
	if err != nil {
		return err
	}
	for _, dir := range []string{data, filepath.Dir(config.DefaultPath)} {
		if err := handOver(dir, uid, gid); err != nil {
			return err
		}
	}
	copies := filepath.Join(config.BackupDiskMount, filepath.Base(config.CopiesDir))
	if NewSelf(nil).OwnDisk(config.BackupDiskMount) {
		if err := os.Mkdir(copies, 0o700); err == nil {
			err = os.Chown(copies, uid, gid) //nolint:gosec // just made, below a fixed path
			if err != nil {
				return err
			}
		}
	}
	var groups []int
	if st, err := os.Stat(SocketPath); err == nil {
		if sys, ok := st.Sys().(*syscall.Stat_t); ok {
			groups = append(groups, int(sys.Gid))
		}
	}
	return become(uid, gid, groups)
}

func number(name, v string) (int, error) {
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("%s has to be a number, not %q", name, v)
	}
	return n, nil
}

// pickUser decides who the panel runs as: PUID and PGID, else the owner of
// the data folder, else 1000.
func pickUser(data, puid, pgid string) (uid, gid int, err error) {
	st, err := os.Stat(data) //nolint:gosec // set by whoever starts the container
	if errors.Is(err, fs.ErrNotExist) {
		return 0, 0, fmt.Errorf("%s is missing: compose.yaml has to list it under volumes", data)
	}
	if err != nil {
		return 0, 0, err
	}
	sys, ok := st.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, 0, errors.New("could not read the owner of " + data)
	}
	owner, group := int(sys.Uid), int(sys.Gid)
	uid = owner
	if puid != "" {
		if uid, err = number("PUID", puid); err != nil {
			return 0, 0, err
		}
		if uid == 0 {
			return 0, 0, errors.New("PUID 0 is root, and game servers must not run as root; use another number")
		}
	}
	if uid == 0 {
		uid = defaultID
	}
	if owner != 0 && owner != uid {
		return 0, 0, fmt.Errorf("the data folder belongs to user %d, but PUID is %d: remove PUID, or give the folder and everything in it to user %d", owner, uid, uid)
	}
	gid = group
	if pgid != "" {
		if gid, err = number("PGID", pgid); err != nil {
			return 0, 0, err
		}
	}
	if gid == 0 {
		gid = uid
	}
	return uid, gid, nil
}

// handOver gives a folder that Docker just made (it belongs to root) to the
// panel's user. Anything else keeps its owner.
func handOver(dir string, uid, gid int) error {
	st, err := os.Stat(dir) //nolint:gosec // as above
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%s is missing: compose.yaml has to list it under volumes", dir)
	}
	if err != nil {
		return err
	}
	if sys, ok := st.Sys().(*syscall.Stat_t); !ok || sys.Uid != 0 || sys.Gid != 0 {
		return nil
	}
	if err := os.Chown(dir, uid, gid); err != nil { //nolint:gosec // as above
		return fmt.Errorf("give %s to user %d: %w", dir, uid, err)
	}
	return nil
}

// become switches to the user and starts this program again. Of root's
// rights it keeps one, if the container has it: using ports below 1024.
func become(uid, gid int, groups []int) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	syscall.Umask(0o027)
	if err := syscall.Setgroups(groups); err != nil {
		return fmt.Errorf("switch group: %w", err)
	}
	if err := syscall.Setgid(gid); err != nil {
		return fmt.Errorf("switch group: %w", err)
	}
	keep := unix.Prctl(unix.PR_SET_KEEPCAPS, 1, 0, 0, 0) == nil
	if err := syscall.Setuid(uid); err != nil {
		return fmt.Errorf("switch user: %w", err)
	}
	if keep {
		keepLowPorts()
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return syscall.Exec(exe, os.Args, os.Environ()) //nolint:gosec // this same program
}

// keepLowPorts drops every capability of this thread but one, and makes
// that one survive the next exec.
func keepLowPorts() {
	hdr := unix.CapUserHeader{Version: unix.LINUX_CAPABILITY_VERSION_3}
	var cur, want [2]unix.CapUserData
	const bit = uint32(1) << unix.CAP_NET_BIND_SERVICE
	if unix.Capget(&hdr, &cur[0]) == nil && cur[0].Permitted&bit != 0 {
		want[0] = unix.CapUserData{Effective: bit, Permitted: bit, Inheritable: bit}
	}
	if unix.Capset(&hdr, &want[0]) == nil && want[0].Permitted != 0 {
		_ = unix.Prctl(unix.PR_CAP_AMBIENT, unix.PR_CAP_AMBIENT_RAISE, unix.CAP_NET_BIND_SERVICE, 0, 0)
	}
}

// firstConfig puts the commented example settings into a new config folder.
func firstConfig() error {
	b, err := os.ReadFile(exampleConfig)
	if err != nil {
		return nil //nolint:nilerr // only the image has it; the defaults work too
	}
	f, err := os.OpenFile(config.DefaultPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o640) //nolint:gosec // like the package: the group may read it
	if err != nil {
		return nil //nolint:nilerr // it is there already, or the folder is read-only
	}
	_, err = f.Write(b)
	return errors.Join(err, f.Close())
}
