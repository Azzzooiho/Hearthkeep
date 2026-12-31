// SPDX-License-Identifier: AGPL-3.0-or-later

package files

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

// OpenRegular opens a file that a game may have made. A pipe would make an
// ordinary open wait for its other end for ever, so nothing is waited for,
// and only regular files are accepted.
func OpenRegular(root *os.Root, p string, flags int, perm fs.FileMode) (*os.File, error) {
	return openKind(root, p, flags, perm, false)
}

// OpenFolder opens a folder for listing, in the same way.
func OpenFolder(root *os.Root, p string) (*os.File, error) {
	return openKind(root, p, os.O_RDONLY, 0, true)
}

func openKind(root *os.Root, p string, flags int, perm fs.FileMode, dir bool) (*os.File, error) {
	f, err := root.OpenFile(p, flags|syscall.O_NONBLOCK, perm)
	if errors.Is(err, syscall.ENXIO) {
		return nil, notRegular(p) // a pipe nobody reads, or a socket
	}
	if err != nil {
		return nil, err
	}
	fi, err := f.Stat()
	if err == nil && (dir && !fi.IsDir() || !dir && !fi.Mode().IsRegular()) {
		err = notRegular(p)
		if dir {
			err = fmt.Errorf("%s is not a folder", p)
		}
	}
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

func notRegular(p string) error { return fmt.Errorf("%s is not a regular file", p) }

// safeFS is a root's file system that opens like OpenRegular.
type safeFS struct {
	fs.ReadDirFS
	stat fs.StatFS
	root *os.Root
}

// SafeFS returns the root's files for walking and reading.
func SafeFS(root *os.Root) fs.FS {
	f := root.FS()
	return safeFS{f.(fs.ReadDirFS), f.(fs.StatFS), root}
}

// Stat implements fs.StatFS.
func (s safeFS) Stat(p string) (fs.FileInfo, error) { return s.stat.Stat(p) }

// Open implements fs.FS.
func (s safeFS) Open(p string) (fs.File, error) {
	if !fs.ValidPath(p) {
		return nil, &fs.PathError{Op: "open", Path: p, Err: fs.ErrInvalid}
	}
	f, err := s.root.OpenFile(p, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	fi, err := f.Stat()
	if err == nil && !fi.IsDir() && !fi.Mode().IsRegular() {
		err = notRegular(p)
	}
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

// ErrDiskFull means that writing more would leave too little for the panel
// and for running worlds. A full disk stops everything and damages worlds.
var ErrDiskFull = errors.New("the disk is almost full")

const (
	reserve = 2 << 30
	// checkEvery is how much is written between two looks at the disk.
	checkEvery = 64 << 20
)

// Room keeps a part of the disk free while something big is written.
type Room struct {
	dir  string
	left int64
	// stat is replaced by tests.
	stat func(dir string) (total, free uint64, err error)
}

// NewRoom watches the disk that holds dir.
func NewRoom(dir string) *Room { return &Room{dir: dir, stat: diskSpace} }

func diskSpace(dir string) (total, free uint64, err error) {
	var st unix.Statfs_t
	if err := unix.Statfs(dir, &st); err != nil {
		return 0, 0, err
	}
	bs := uint64(st.Bsize) //nolint:gosec // block size is never negative
	return st.Blocks * bs, st.Bavail * bs, nil
}

// Take asks for room for n more bytes.
func (r *Room) Take(n int64) error {
	if r == nil {
		return nil
	}
	if r.left < n {
		total, free, err := r.stat(r.dir)
		if err != nil {
			return nil //nolint:nilerr // unknown is not full; the write itself still fails when it is
		}
		// A small disk keeps a twentieth free instead.
		usable := int64(min(free, math.MaxInt64)) - min(reserve, int64(total/20)) //nolint:gosec // disk sizes fit
		if usable < n {
			return ErrDiskFull
		}
		r.left = min(usable, max(n, checkEvery))
	}
	r.left -= n
	return nil
}

// Writer makes w ask for room first.
func (r *Room) Writer(w io.Writer) io.Writer { return roomWriter{w, r} }

type roomWriter struct {
	w io.Writer
	r *Room
}

func (w roomWriter) Write(p []byte) (int, error) {
	if err := w.r.Take(int64(len(p))); err != nil {
		return 0, err
	}
	return w.w.Write(p)
}
