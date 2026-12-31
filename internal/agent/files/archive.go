// SPDX-License-Identifier: AGPL-3.0-or-later

package files

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"
)

// Limits protect the node from archive bombs.
type Limits struct {
	MaxFiles int64
	MaxBytes int64
	// Keep lists paths, relative to the destination, that are not
	// overwritten when they already exist.
	Keep []string
	keep map[string]bool
	// From unpacks only this folder of the archive, without the folder
	// itself.
	From string
}

// withKeep resolves Keep against the destination.
func (l Limits) withKeep(dest string) Limits {
	if len(l.Keep) == 0 {
		return l
	}
	l.keep = map[string]bool{}
	for _, k := range l.Keep {
		if c, err := Clean(k); err == nil && c != "." {
			l.keep[path.Join(dest, c)] = true
		}
	}
	return l
}

// DefaultLimits allow large modpacks and worlds but stop runaway archives.
var DefaultLimits = Limits{MaxFiles: 500_000, MaxBytes: 64 << 30}

// ErrArchiveLimit is returned when an archive is bigger than the limits.
var ErrArchiveLimit = errors.New("archive is larger than allowed")

// Stats counts what an archive operation wrote.
type Stats struct {
	Files int64
	Bytes int64
}

// Extract unpacks a .zip (also .jar, .mrpack and Bedrock's .mcpack,
// .mcaddon and .mcworld), .tar, .tar.gz or .tgz file into
// dest. Entries that would land outside dest, symbolic links and device
// files are skipped.
func (d *Dir) Extract(archive, dest string, lim Limits) (Stats, error) {
	a, err := Clean(archive)
	if err != nil {
		return Stats{}, err
	}
	dst, err := Clean(dest)
	if err != nil {
		return Stats{}, err
	}
	if err := d.root.MkdirAll(dst, 0o755); err != nil {
		return Stats{}, err
	}
	lim = lim.withKeep(dst)
	f, err := OpenRegular(d.root, a, os.O_RDONLY, 0)
	if err != nil {
		return Stats{}, err
	}
	defer func() { _ = f.Close() }()
	fi, err := f.Stat()
	if err != nil {
		return Stats{}, err
	}
	lower := strings.ToLower(a)
	switch {
	case strings.HasSuffix(lower, ".zip"), strings.HasSuffix(lower, ".jar"), strings.HasSuffix(lower, ".mrpack"),
		strings.HasSuffix(lower, ".mcpack"), strings.HasSuffix(lower, ".mcaddon"), strings.HasSuffix(lower, ".mcworld"):
		return d.extractZip(f, fi.Size(), dst, lim)
	case strings.HasSuffix(lower, ".tar"):
		return d.extractTar(f, dst, lim)
	case strings.HasSuffix(lower, ".tar.gz"), strings.HasSuffix(lower, ".tgz"):
		gz, err := gzip.NewReader(f)
		if err != nil {
			return Stats{}, err
		}
		defer func() { _ = gz.Close() }()
		return d.extractTar(gz, dst, lim)
	default:
		return Stats{}, fmt.Errorf("unsupported archive type: %s (use .zip, .tar or .tar.gz)", path.Base(a))
	}
}

// entryPath maps an archive entry name to a path under dest, or "" to skip.
func entryPath(dest, name, from string) string {
	name = strings.ReplaceAll(name, `\`, "/")
	c, err := Clean(name)
	if err != nil || c == "." {
		return ""
	}
	if from != "" {
		in, ok := strings.CutPrefix(c, path.Clean(from)+"/")
		if !ok {
			return ""
		}
		c = in
	}
	return path.Join(dest, c)
}

type counter struct {
	lim   Limits
	stats Stats
	room  *Room
}

func (c *counter) file() error {
	c.stats.Files++
	if c.lim.MaxFiles > 0 && c.stats.Files > c.lim.MaxFiles {
		return fmt.Errorf("%w: more than %d files", ErrArchiveLimit, c.lim.MaxFiles)
	}
	return nil
}

func (d *Dir) writeEntry(p string, r io.Reader, mode fs.FileMode, c *counter) error {
	if c.lim.keep[p] {
		if _, err := d.root.Lstat(p); err == nil {
			return nil
		}
	}
	if err := c.file(); err != nil {
		return err
	}
	if err := d.root.MkdirAll(path.Dir(p), 0o755); err != nil {
		return err
	}
	perm := fs.FileMode(0o644)
	if mode&0o111 != 0 {
		perm = 0o755
	}
	out, err := OpenRegular(d.root, p, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	remaining := int64(-1)
	if c.lim.MaxBytes > 0 {
		remaining = c.lim.MaxBytes - c.stats.Bytes
	}
	var n int64
	to := c.room.Writer(out)
	if remaining >= 0 {
		n, err = io.Copy(to, io.LimitReader(r, remaining+1))
		if err == nil && n > remaining {
			err = fmt.Errorf("%w: more than %d bytes", ErrArchiveLimit, c.lim.MaxBytes)
		}
	} else {
		n, err = io.Copy(to, r)
	}
	c.stats.Bytes += n
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	return err
}

func (d *Dir) extractZip(f io.ReaderAt, size int64, dest string, lim Limits) (Stats, error) {
	zr, err := zip.NewReader(f, size)
	if err != nil {
		return Stats{}, err
	}
	c := &counter{lim: lim, room: d.Room()}
	for _, zf := range zr.File {
		p := entryPath(dest, zf.Name, lim.From)
		if p == "" {
			continue
		}
		mode := zf.Mode()
		switch {
		case mode.IsDir():
			if err := d.root.MkdirAll(p, 0o755); err != nil {
				return c.stats, err
			}
		case mode.IsRegular():
			rc, err := zf.Open()
			if err != nil {
				return c.stats, err
			}
			err = d.writeEntry(p, rc, mode, c)
			_ = rc.Close()
			if err != nil {
				return c.stats, err
			}
		default:
			// Symbolic links and special files are skipped on purpose.
		}
	}
	return c.stats, nil
}

// ExtractTar unpacks an uncompressed tar stream into dest, with the same
// rules as Extract.
func (d *Dir) ExtractTar(r io.Reader, dest string, lim Limits) (Stats, error) {
	dst, err := Clean(dest)
	if err != nil {
		return Stats{}, err
	}
	if err := d.root.MkdirAll(dst, 0o755); err != nil {
		return Stats{}, err
	}
	return d.extractTar(r, dst, lim)
}

func (d *Dir) extractTar(r io.Reader, dest string, lim Limits) (Stats, error) {
	tr := tar.NewReader(r)
	c := &counter{lim: lim, room: d.Room()}
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return c.stats, nil
		}
		if err != nil {
			return c.stats, err
		}
		p := entryPath(dest, h.Name, lim.From)
		if p == "" {
			continue
		}
		switch h.Typeflag {
		case tar.TypeDir:
			if err := d.root.MkdirAll(p, 0o755); err != nil {
				return c.stats, err
			}
		case tar.TypeReg:
			if err := d.writeEntry(p, tr, fs.FileMode(h.Mode), c); err != nil { //nolint:gosec // mode bits only
				return c.stats, err
			}
		default:
			// Links and special files are skipped on purpose.
		}
	}
}

// CreateZip packs files and directories into a new .zip file. Symbolic
// links are skipped. The archive is written to a temporary name and
// renamed when complete. With keepPaths, entries have their whole path
// instead of the one below the packed file or directory.
func (d *Dir) CreateZip(paths []string, dest string, keepPaths bool) (Stats, error) {
	dst, err := Clean(dest)
	if err != nil {
		return Stats{}, err
	}
	if dst == "." {
		return Stats{}, ErrIsRoot
	}
	var srcs []string
	for _, p := range paths {
		c, err := Clean(p)
		if err != nil {
			return Stats{}, err
		}
		srcs = append(srcs, c)
	}
	if len(srcs) == 0 {
		return Stats{}, errors.New("nothing to archive")
	}
	part := partName(dst)
	out, err := OpenRegular(d.root, part, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return Stats{}, err
	}
	var st Stats
	zw := zip.NewWriter(d.Room().Writer(out))
	fsys := SafeFS(d.root)
	for _, src := range srcs {
		base := path.Dir(src)
		if keepPaths {
			base = "."
		}
		err := fs.WalkDir(fsys, src, func(p string, e fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if p == dst || p == part {
				return nil
			}
			rel := strings.TrimPrefix(p, base+"/")
			if base == "." {
				rel = p
			}
			if rel == "." {
				return nil // archiving the top folder: entries below only
			}
			switch {
			case e.IsDir():
				_, err := zw.Create(rel + "/")
				return err
			case e.Type().IsRegular():
				fi, err := e.Info()
				if err != nil {
					return err
				}
				h, err := zip.FileInfoHeader(fi)
				if err != nil {
					return err
				}
				h.Name, h.Method = rel, zip.Deflate
				w, err := zw.CreateHeader(h)
				if err != nil {
					return err
				}
				in, err := fsys.Open(p)
				if err != nil {
					return err
				}
				n, err := io.Copy(w, in)
				_ = in.Close()
				st.Files++
				st.Bytes += n
				return err
			default:
				return nil
			}
		})
		if err != nil {
			_ = zw.Close()
			_ = out.Close()
			_ = d.root.Remove(part)
			return st, err
		}
	}
	if err := zw.Close(); err != nil {
		_ = out.Close()
		_ = d.root.Remove(part)
		return st, err
	}
	if err := out.Close(); err != nil {
		_ = d.root.Remove(part)
		return st, err
	}
	return st, d.root.Rename(part, dst)
}

// ErrArchiveDiffers means an archive is not a complete copy.
var ErrArchiveDiffers = errors.New("the archive is not a complete copy")

// VerifyZip reads a .zip file made by CreateZip with keepPaths and compares
// every file with the one on the disk.
func (d *Dir) VerifyZip(archive string, paths []string) (Stats, error) {
	f, fi, err := d.OpenRead(archive, 0)
	if err != nil {
		return Stats{}, err
	}
	defer func() { _ = f.Close() }()
	if err := f.Sync(); err != nil {
		return Stats{}, err
	}
	zr, err := zip.NewReader(f, fi.Size)
	if err != nil {
		return Stats{}, fmt.Errorf("%w: %w", ErrArchiveDiffers, err)
	}
	packed := map[string]*zip.File{}
	for _, e := range zr.File {
		if !e.FileInfo().IsDir() {
			packed[e.Name] = e
		}
	}
	var st Stats
	fsys := SafeFS(d.root)
	for _, p := range paths {
		src, err := Clean(p)
		if err != nil {
			return st, err
		}
		err = fs.WalkDir(fsys, src, func(p string, e fs.DirEntry, err error) error {
			if err != nil || e.IsDir() {
				return err
			}
			if !e.Type().IsRegular() {
				return fmt.Errorf("%w: %s is a link, which it cannot hold", ErrArchiveDiffers, p)
			}
			z := packed[p]
			if z == nil {
				return fmt.Errorf("%w: %s is missing", ErrArchiveDiffers, p)
			}
			delete(packed, p)
			n, err := sameContent(fsys, p, z)
			st.Files++
			st.Bytes += n
			return err
		})
		if err != nil {
			return st, err
		}
	}
	for name := range packed {
		return st, fmt.Errorf("%w: %s is not on the disk", ErrArchiveDiffers, name)
	}
	return st, nil
}

func sameContent(fsys fs.FS, p string, z *zip.File) (int64, error) {
	a, err := fsys.Open(p)
	if err != nil {
		return 0, err
	}
	defer func() { _ = a.Close() }()
	b, err := z.Open()
	if err != nil {
		return 0, fmt.Errorf("%w: %s: %w", ErrArchiveDiffers, p, err)
	}
	defer func() { _ = b.Close() }()
	x, y := make([]byte, 64<<10), make([]byte, 64<<10)
	var n int64
	for {
		i, errA := io.ReadFull(a, x)
		j, errB := io.ReadFull(b, y)
		if errA != nil && !errors.Is(errA, io.EOF) && !errors.Is(errA, io.ErrUnexpectedEOF) {
			return n, errA
		}
		if errB != nil && !errors.Is(errB, io.EOF) && !errors.Is(errB, io.ErrUnexpectedEOF) {
			return n, fmt.Errorf("%w: %s: %w", ErrArchiveDiffers, p, errB)
		}
		if !bytes.Equal(x[:i], y[:j]) {
			return n, fmt.Errorf("%w: %s is different", ErrArchiveDiffers, p)
		}
		n += int64(i)
		if errA != nil { // the end; reading it also checked the checksum
			return n, nil
		}
	}
}

// CopyTo copies the whole directory into another (empty) directory.
// Symbolic links and special files are skipped.
func (d *Dir) CopyTo(dst *Dir) (Stats, error) {
	var st Stats
	fsys := SafeFS(d.root)
	room := dst.Room()
	err := fs.WalkDir(fsys, ".", func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		switch {
		case p == ".":
			return nil
		case e.IsDir():
			return dst.root.MkdirAll(p, 0o755)
		case e.Type().IsRegular():
			fi, err := e.Info()
			if err != nil {
				return err
			}
			in, err := fsys.Open(p)
			if err != nil {
				return err
			}
			defer func() { _ = in.Close() }()
			out, err := OpenRegular(dst.root, p, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, fi.Mode().Perm())
			if err != nil {
				return err
			}
			n, err := io.Copy(room.Writer(out), in)
			if cerr := out.Close(); err == nil {
				err = cerr
			}
			st.Files++
			st.Bytes += n
			return err
		default:
			return nil
		}
	})
	return st, err
}
