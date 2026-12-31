// SPDX-License-Identifier: AGPL-3.0-or-later

// Package backup writes and restores backups of an instance's data folder
// as zstd-compressed tar archives.
package backup

import (
	"archive/tar"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/klauspost/compress/zstd"

	"github.com/azzzooiho/hearthkeep/internal/agent/files"
)

// Ext is the file name extension of backup archives.
const Ext = ".tar.zst"

// Result describes a written archive.
type Result struct {
	Files  int64
	Bytes  int64 // uncompressed
	Size   int64 // of the archive
	SHA256 string
}

// excluded reports whether p (slash-separated, relative) is left out.
// A pattern ending in "/" matches a folder and everything in it; other
// patterns match with path.Match against the whole path.
func excluded(p string, patterns []string) bool {
	for _, pat := range patterns {
		if dir, ok := strings.CutSuffix(pat, "/"); ok {
			if ok, _ := path.Match(dir, p); ok {
				return true
			}
			continue
		}
		if ok, _ := path.Match(pat, p); ok {
			return true
		}
	}
	return false
}

// Options say what goes into an archive.
type Options struct {
	// Exclude lists paths to leave out (see excluded).
	Exclude []string
	// Exact lists files with the length to archive, for games that say
	// which files make a consistent copy while they keep running
	// (Minecraft Bedrock's "save query"). Inside ExactDirs only these files
	// are archived, each cut to its length.
	Exact     map[string]int64
	ExactDirs []string
}

// inExactDir reports whether p is inside one of the exact folders.
func (o Options) inExactDir(p string) bool {
	for _, d := range o.ExactDirs {
		d = strings.TrimSuffix(d, "/")
		if p == d || strings.HasPrefix(p, d+"/") {
			return true
		}
	}
	return false
}

// Write archives fsys into w. Symbolic links and special files are
// skipped, as everywhere else in the panel.
func Write(w io.Writer, fsys fs.FS, opt Options) (Result, error) {
	exclude := opt.Exclude
	var res Result
	zw, err := zstd.NewWriter(w, zstd.WithEncoderLevel(zstd.SpeedDefault))
	if err != nil {
		return res, err
	}
	tw := tar.NewWriter(zw)
	err = fs.WalkDir(fsys, ".", func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == "." {
			return nil
		}
		if excluded(p, exclude) {
			if e.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !e.IsDir() && !e.Type().IsRegular() {
			return nil
		}
		fi, err := e.Info()
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil // deleted while we walk: the game is running
			}
			return err
		}
		h, err := tar.FileInfoHeader(fi, "")
		if err != nil {
			return err
		}
		if !e.IsDir() && opt.inExactDir(p) {
			n, ok := opt.Exact[p]
			if !ok {
				return nil
			}
			h.Size = n
		}
		h.Name = p
		h.Uid, h.Gid, h.Uname, h.Gname = 0, 0, "", ""
		if e.IsDir() {
			h.Name += "/"
			return tw.WriteHeader(h)
		}
		f, err := fsys.Open(p)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		defer func() { _ = f.Close() }()
		// A running game may still write to the file: archive the size
		// seen when the header was written, padding or cutting the data.
		if err := tw.WriteHeader(h); err != nil {
			return err
		}
		n, err := io.Copy(tw, io.LimitReader(f, h.Size))
		if err != nil {
			return err
		}
		if n < h.Size {
			if _, err := io.CopyN(tw, zeros{}, h.Size-n); err != nil {
				return err
			}
		}
		res.Files++
		res.Bytes += h.Size
		return nil
	})
	if err != nil {
		_ = tw.Close()
		_ = zw.Close()
		return res, err
	}
	if err := tw.Close(); err != nil {
		_ = zw.Close()
		return res, err
	}
	return res, zw.Close()
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

// Create writes the archive of fsys to file, via a temporary name, and
// returns its size and SHA-256.
func Create(file string, fsys fs.FS, opt Options) (Result, error) {
	if err := os.MkdirAll(filepath.Dir(file), 0o750); err != nil {
		return Result{}, err
	}
	part := file + ".part"
	out, err := os.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600) //nolint:gosec // path chosen by the agent from validated IDs
	if err != nil {
		return Result{}, err
	}
	fail := func(err error) (Result, error) {
		_ = out.Close()
		_ = os.Remove(part)
		return Result{}, err
	}
	h := sha256.New()
	cw := &countWriter{w: files.NewRoom(filepath.Dir(file)).Writer(io.MultiWriter(out, h))}
	res, err := Write(cw, fsys, opt)
	if err != nil {
		return fail(err)
	}
	if err := out.Sync(); err != nil {
		return fail(err)
	}
	if err := out.Close(); err != nil {
		return fail(err)
	}
	if err := os.Rename(part, file); err != nil {
		_ = os.Remove(part)
		return Result{}, err
	}
	res.Size, res.SHA256 = cw.n, hex.EncodeToString(h.Sum(nil))
	return res, nil
}

type countWriter struct {
	w io.Writer
	n int64
}

func (c *countWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}

// Restore replaces dataDir with the archive's content. It unpacks into a
// sibling folder first and swaps the two only when that worked, so a
// failed restore leaves the server as it was. Current paths that match
// keep (patterns as in Options.Exclude, i.e. what backups leave out) are
// moved into the restored folder unless the archive has them. The server
// must be stopped.
func Restore(file, dataDir string, keep []string) (files.Stats, error) {
	in, err := os.Open(file) //nolint:gosec // path built by the agent from validated IDs
	if err != nil {
		return files.Stats{}, err
	}
	defer func() { _ = in.Close() }()
	zr, err := zstd.NewReader(in)
	if err != nil {
		return files.Stats{}, err
	}
	defer zr.Close()

	parent, name := filepath.Dir(dataDir), filepath.Base(dataDir)
	staging := filepath.Join(parent, ".restore-"+name)
	old := filepath.Join(parent, ".old-"+name)
	for _, p := range []string{staging, old} {
		if err := os.RemoveAll(p); err != nil {
			return files.Stats{}, err
		}
	}
	if err := os.Mkdir(staging, 0o750); err != nil {
		return files.Stats{}, err
	}
	d, err := files.Open(staging)
	if err != nil {
		_ = os.RemoveAll(staging)
		return files.Stats{}, err
	}
	st, err := d.ExtractTar(zr, ".", files.Limits{})
	_ = d.Close()
	if err != nil {
		_ = os.RemoveAll(staging)
		return st, fmt.Errorf("unpack: %w", err)
	}
	if err := carryOver(dataDir, staging, keep); err != nil {
		_ = os.RemoveAll(staging)
		return st, fmt.Errorf("keep files left out of backups: %w", err)
	}
	if err := os.Rename(dataDir, old); err != nil && !errors.Is(err, fs.ErrNotExist) {
		_ = os.RemoveAll(staging)
		return st, err
	}
	if err := os.Rename(staging, dataDir); err != nil {
		// Put the old data back.
		_ = os.Rename(old, dataDir)
		_ = os.RemoveAll(staging)
		return st, err
	}
	if err := os.RemoveAll(old); err != nil {
		return st, fmt.Errorf("restored, but could not remove the previous files: %w", err)
	}
	return st, nil
}

// carryOver moves paths matching keep from the current data folder into
// the restored one, where the archive did not bring them. Folders that
// exist on both sides are merged.
func carryOver(dataDir, staging string, keep []string) error {
	if len(keep) == 0 {
		return nil
	}
	err := fs.WalkDir(os.DirFS(dataDir), ".", func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) && p == "." {
				return fs.SkipAll
			}
			return err
		}
		if p == "." || !excluded(p, keep) {
			return nil
		}
		dst := filepath.Join(staging, filepath.FromSlash(p))
		if _, err := os.Lstat(dst); err == nil {
			// The archive has it (or a parent was moved already).
			return nil
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
			return err
		}
		if err := os.Rename(filepath.Join(dataDir, filepath.FromSlash(p)), dst); err != nil {
			return err
		}
		if e.IsDir() {
			return fs.SkipDir
		}
		return nil
	})
	return err
}
