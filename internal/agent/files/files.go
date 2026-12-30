// SPDX-License-Identifier: AGPL-3.0-or-later

// Package files implements the file manager inside one instance's data
// directory. Every operation goes through an os.Root, so no path can leave
// the directory: ".." is refused and symbolic links that point outside are
// not followed.
package files

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
	"time"
)

// ErrInvalidPath is returned for absolute paths, paths with "..", and other
// paths that cannot name something inside the directory.
var ErrInvalidPath = errors.New("invalid path")

// ErrIsRoot is returned when an operation would delete or move the data
// directory itself.
var ErrIsRoot = errors.New("not allowed on the instance's top folder")

// Info describes a file or directory.
type Info struct {
	Name      string
	Path      string
	IsDir     bool
	IsSymlink bool
	Size      int64
	ModTime   time.Time
	Mode      fs.FileMode
}

// Dir is an instance's data directory.
type Dir struct {
	root *os.Root
}

// Open opens a data directory.
func Open(dir string) (*Dir, error) {
	r, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	return &Dir{root: r}, nil
}

// Close releases the directory.
func (d *Dir) Close() error { return d.root.Close() }

// Root exposes the underlying root for callers in this module.
func (d *Dir) Root() *os.Root { return d.root }

// Clean turns a user path ("/world/../x", "x/", "") into a clean relative
// path ("." for the top folder). It refuses paths that escape.
func Clean(p string) (string, error) {
	if strings.ContainsRune(p, 0) || strings.Contains(p, `\`) {
		return "", ErrInvalidPath
	}
	// Cleaning from "/" would quietly drop ".." elements; refuse input that
	// tries to climb instead, so mistakes are visible.
	if slices.Contains(strings.Split(p, "/"), "..") {
		return "", ErrInvalidPath
	}
	c := path.Clean("/" + p)[1:]
	if c == "" {
		return ".", nil
	}
	return c, nil
}

func info(p string, fi fs.FileInfo) Info {
	name := fi.Name()
	if p == "." {
		name = ""
	}
	return Info{
		Name:      name,
		Path:      p,
		IsDir:     fi.IsDir(),
		IsSymlink: fi.Mode()&fs.ModeSymlink != 0,
		Size:      fi.Size(),
		ModTime:   fi.ModTime(),
		Mode:      fi.Mode(),
	}
}

// Stat describes a path (following symbolic links inside the directory).
func (d *Dir) Stat(p string) (Info, error) {
	c, err := Clean(p)
	if err != nil {
		return Info{}, err
	}
	fi, err := d.root.Stat(c)
	if err != nil {
		return Info{}, err
	}
	return info(c, fi), nil
}

// List lists a directory, folders first, then by name.
func (d *Dir) List(p string) ([]Info, error) {
	c, err := Clean(p)
	if err != nil {
		return nil, err
	}
	f, err := OpenFolder(d.root, c)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	ents, err := f.ReadDir(-1)
	if err != nil {
		return nil, err
	}
	out := make([]Info, 0, len(ents))
	for _, e := range ents {
		fi, err := e.Info()
		if err != nil {
			continue // removed while listing
		}
		ip := path.Join(c, e.Name())
		in := info(ip, fi)
		if in.IsSymlink {
			// Show what the link points at, when it stays inside.
			if t, err := d.root.Stat(ip); err == nil {
				in.IsDir, in.Size = t.IsDir(), t.Size()
			}
		}
		out = append(out, in)
	}
	slices.SortFunc(out, func(a, b Info) int {
		if a.IsDir != b.IsDir {
			if a.IsDir {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return out, nil
}

// maxSearched bounds how many files one search looks at.
const maxSearched = 200_000

// Search finds up to limit files and folders whose name contains query,
// ignoring case; a query with a "/" is looked for in the whole path. Those
// nearest to the top come first. Links to folders are not followed.
func (d *Dir) Search(ctx context.Context, query string, limit int) ([]Info, error) {
	query = strings.ToLower(query)
	byPath := strings.Contains(query, "/")
	var out []Info
	seen := 0
	for queue := []string{"."}; len(queue) > 0; queue = queue[1:] {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		f, err := OpenFolder(d.root, queue[0])
		if err != nil {
			continue // removed while searching, or not readable
		}
		ents, _ := f.ReadDir(-1)
		_ = f.Close()
		slices.SortFunc(ents, func(a, b fs.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
		for _, e := range ents {
			if seen++; seen > maxSearched {
				return out, nil
			}
			p := path.Join(queue[0], e.Name())
			if e.IsDir() {
				queue = append(queue, p)
			}
			in := e.Name()
			if byPath {
				in = p
			}
			if !strings.Contains(strings.ToLower(in), query) {
				continue
			}
			fi, err := e.Info()
			if err != nil {
				continue
			}
			if out = append(out, info(p, fi)); len(out) >= limit {
				return out, nil
			}
		}
	}
	return out, nil
}

// Room watches the disk this directory is on.
func (d *Dir) Room() *Room { return NewRoom(d.root.Name()) }

// ErrTooLarge is returned by OpenRead when the file exceeds the limit.
var ErrTooLarge = errors.New("file is too large")

// OpenRead opens a regular file for reading. maxSize 0 means no limit.
func (d *Dir) OpenRead(p string, maxSize int64) (*os.File, Info, error) {
	c, err := Clean(p)
	if err != nil {
		return nil, Info{}, err
	}
	f, err := OpenRegular(d.root, c, os.O_RDONLY, 0)
	if err != nil {
		return nil, Info{}, err
	}
	fi, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, Info{}, err
	}
	if maxSize > 0 && fi.Size() > maxSize {
		_ = f.Close()
		return nil, Info{}, fmt.Errorf("%w: %d bytes, limit %d", ErrTooLarge, fi.Size(), maxSize)
	}
	return f, info(c, fi), nil
}

// ReadFile reads a whole file, up to maxSize bytes (0 means no limit).
func (d *Dir) ReadFile(p string, maxSize int64) ([]byte, error) {
	f, _, err := d.OpenRead(p, maxSize)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return io.ReadAll(f)
}

// partName is the temporary file an upload is written to.
func partName(c string) string {
	dir, base := path.Split(c)
	return path.Join(dir, "."+base+".hkpart")
}

// ErrOffset is returned when a chunk does not continue the upload.
var ErrOffset = errors.New("chunk offset does not match the upload; start again from offset 0")

// WriteChunk writes one chunk of an upload. Offset zero starts a new
// upload. With final set, the upload replaces the target atomically. It
// returns the number of bytes received so far.
func (d *Dir) WriteChunk(p string, offset int64, data []byte, final bool) (int64, error) {
	c, err := Clean(p)
	if err != nil {
		return 0, err
	}
	if c == "." {
		return 0, ErrIsRoot
	}
	if fi, err := d.root.Stat(c); err == nil && fi.IsDir() {
		return 0, fmt.Errorf("%s is a folder", c)
	}
	// Settings may still be saved when an upload has no room.
	if offset > 0 || !final || len(data) > 1<<20 {
		if err := d.Room().Take(int64(len(data))); err != nil {
			return 0, err
		}
	}
	if dir := path.Dir(c); dir != "." {
		if err := d.root.MkdirAll(dir, 0o755); err != nil {
			return 0, err
		}
	}
	part := partName(c)
	flags := os.O_WRONLY
	if offset == 0 {
		flags |= os.O_CREATE | os.O_TRUNC
	}
	f, err := OpenRegular(d.root, part, flags, 0o644)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return 0, ErrOffset
		}
		return 0, err
	}
	fi, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return 0, err
	}
	if fi.Size() != offset {
		_ = f.Close()
		return fi.Size(), ErrOffset
	}
	if _, err := f.WriteAt(data, offset); err != nil {
		_ = f.Close()
		return 0, err
	}
	size := offset + int64(len(data))
	if final {
		if err := f.Sync(); err != nil {
			_ = f.Close()
			return 0, err
		}
	}
	if err := f.Close(); err != nil {
		return 0, err
	}
	if final {
		if err := d.root.Rename(part, c); err != nil {
			return 0, err
		}
	}
	return size, nil
}

// Create opens a temporary file for p. Calling commit renames it over p;
// calling abort (always safe, also after commit) removes the temporary file.
func (d *Dir) Create(p string) (f *os.File, commit func() error, abort func(), err error) {
	c, err := Clean(p)
	if err != nil {
		return nil, nil, nil, err
	}
	if c == "." {
		return nil, nil, nil, ErrIsRoot
	}
	if dir := path.Dir(c); dir != "." {
		if err := d.root.MkdirAll(dir, 0o755); err != nil {
			return nil, nil, nil, err
		}
	}
	part := partName(c)
	f, err = OpenRegular(d.root, part, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return nil, nil, nil, err
	}
	done := false
	commit = func() error {
		if err := f.Sync(); err != nil {
			return err
		}
		if err := f.Close(); err != nil {
			return err
		}
		done = true
		return d.root.Rename(part, c)
	}
	abort = func() {
		if !done {
			_ = f.Close()
			_ = d.root.Remove(part)
		}
	}
	return f, commit, abort, nil
}

// WriteFile replaces a file's contents atomically.
func (d *Dir) WriteFile(p string, data []byte) error {
	_, err := d.WriteChunk(p, 0, data, true)
	return err
}

// SetExecutable marks a file as a program. Links are not followed.
func (d *Dir) SetExecutable(p string) error {
	c, err := Clean(p)
	if err != nil {
		return err
	}
	fi, err := d.root.Lstat(c)
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() {
		return ErrInvalidPath
	}
	return d.root.Chmod(c, 0o755)
}

// MakeDir creates a directory and its parents.
func (d *Dir) MakeDir(p string) error {
	c, err := Clean(p)
	if err != nil {
		return err
	}
	return d.root.MkdirAll(c, 0o755)
}

// Move renames a file or directory. Moving onto an existing directory
// moves into it.
func (d *Dir) Move(from, to string) error {
	f, err := Clean(from)
	if err != nil {
		return err
	}
	t, err := Clean(to)
	if err != nil {
		return err
	}
	if f == "." {
		return ErrIsRoot
	}
	if fi, err := d.root.Stat(t); err == nil && fi.IsDir() {
		t = path.Join(t, path.Base(f))
	}
	if t == f {
		return nil
	}
	if strings.HasPrefix(t+"/", f+"/") {
		return fmt.Errorf("cannot move %s into itself", f)
	}
	if _, err := d.root.Lstat(t); err == nil {
		return fmt.Errorf("%s already exists", t)
	}
	if dir := path.Dir(t); dir != "." {
		if err := d.root.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	return d.root.Rename(f, t)
}

// Delete removes files and directories (recursively).
func (d *Dir) Delete(paths ...string) error {
	for _, p := range paths {
		c, err := Clean(p)
		if err != nil {
			return err
		}
		if c == "." {
			return ErrIsRoot
		}
		if err := d.root.RemoveAll(c); err != nil {
			return err
		}
	}
	return nil
}

// FS returns a read-only view of the directory.
func (d *Dir) FS() fs.FS { return SafeFS(d.root) }
