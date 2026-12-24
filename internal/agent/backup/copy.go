// SPDX-License-Identifier: AGPL-3.0-or-later

package backup

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"

	"github.com/azzzooiho/hearthkeep/internal/say"
)

// InfoExt is the extension of the note next to a copy.
const InfoExt = ".json"

// MaxInfo is the largest note read back from a disk.
const MaxInfo = 1 << 20

var (
	errDamagedCopy   = say.New("the copy on the backup disk is damaged")
	errDamagedSource = say.New("the backup is damaged, so it was not copied")
	errCopyDiffers   = say.New("the copy could not be read back correctly; the backup disk may be failing")
)

type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

func hashFile(ctx context.Context, f io.Reader) (string, error) {
	h := sha256.New()
	if _, err := io.CopyBuffer(h, ctxReader{ctx, f}, make([]byte, 1<<20)); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Check compares an archive with its SHA-256.
func Check(ctx context.Context, file, sum string) error {
	f, err := os.Open(file) //nolint:gosec // built from validated IDs
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	got, err := hashFile(ctx, f)
	if err != nil {
		return err
	}
	if got != sum {
		return errDamagedCopy
	}
	return nil
}

// Copy copies the archive src to dst on another disk, with a note next to
// it. The copy gets its name only after it was written through to the disk
// and read back from there, so a copy with a name is complete.
func Copy(ctx context.Context, src, dst, sum string, info []byte) (int64, error) {
	in, err := os.Open(src) //nolint:gosec // built from validated IDs
	if err != nil {
		return 0, err
	}
	defer func() { _ = in.Close() }()
	if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
		return 0, err
	}
	part, note := dst+".part", InfoFile(dst)
	defer func() { _ = os.Remove(part) }()
	out, err := os.OpenFile(part, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o600) //nolint:gosec // built from validated IDs
	if err != nil {
		return 0, err
	}
	defer func() { _ = out.Close() }()
	h := sha256.New()
	n, err := io.CopyBuffer(io.MultiWriter(out, h), ctxReader{ctx, in}, make([]byte, 1<<20))
	if err != nil {
		return 0, err
	}
	if hex.EncodeToString(h.Sum(nil)) != sum {
		return 0, errDamagedSource
	}
	if err := out.Sync(); err != nil {
		return 0, err
	}
	// Forget what is in memory, so that reading really asks the disk.
	_ = unix.Fadvise(int(out.Fd()), 0, 0, unix.FADV_DONTNEED) //nolint:gosec // a file descriptor fits
	if _, err := out.Seek(0, io.SeekStart); err != nil {
		return 0, err
	}
	got, err := hashFile(ctx, out)
	if err != nil {
		return 0, err
	}
	if got != sum {
		return 0, errCopyDiffers
	}
	if err := writeSynced(note, info); err != nil {
		return 0, err
	}
	if err := os.Rename(part, dst); err != nil {
		return 0, err
	}
	return n, syncDir(filepath.Dir(dst))
}

// InfoFile is the note that belongs to an archive.
func InfoFile(archive string) string { return archive[:len(archive)-len(Ext)] + InfoExt }

func writeSynced(file string, b []byte) error {
	tmp := file + ".part"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600) //nolint:gosec // built from validated IDs
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, file)
}

func syncDir(dir string) error {
	d, err := os.Open(dir) //nolint:gosec // built from validated IDs
	if err != nil {
		return err
	}
	return errors.Join(d.Sync(), d.Close())
}
