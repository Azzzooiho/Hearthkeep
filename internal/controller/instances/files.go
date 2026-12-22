// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/azzzooiho/hearthkeep/internal/say"

	"connectrpc.com/connect"

	"github.com/azzzooiho/hearthkeep/internal/configfmt/textenc"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
)

// File errors.
var (
	ErrFileChanged = say.New("the file was changed by someone else since you opened it")
	ErrNotText     = say.New("this is not a text file the editor can open")
	ErrFileMissing = say.New("file not found")
)

// MaxTextSize is the largest file the text editor opens.
const MaxTextSize = 4 << 20

// FileInfo describes a file in an instance's data directory.
type FileInfo struct {
	Name    string
	Path    string
	IsDir   bool
	Symlink bool
	Size    int64
	ModTime time.Time
	Mode    uint32
}

func fileInfo(f *agentv1.FileInfo) FileInfo {
	return FileInfo{
		Name: f.GetName(), Path: f.GetPath(), IsDir: f.GetIsDir(), Symlink: f.GetIsSymlink(),
		Size: int64(f.GetSize()), ModTime: time.Unix(f.GetModTimeUnix(), 0), Mode: f.GetMode(), //nolint:gosec // sizes fit int64
	}
}

// fileErr maps agent errors to the manager's.
func fileErr(err error) error {
	if err == nil {
		return nil
	}
	switch connect.CodeOf(err) {
	case connect.CodeNotFound:
		return ErrFileMissing
	case connect.CodeInvalidArgument:
		return fmt.Errorf("%w: %s", ErrInvalid, connectMessage(err))
	case connect.CodeResourceExhausted:
		return fmt.Errorf("%w: %s", ErrInvalid, connectMessage(err))
	case connect.CodeFailedPrecondition:
		return fmt.Errorf("%w: %s", ErrState, connectMessage(err))
	}
	return fmt.Errorf("%w: %w", ErrAgent, err)
}

func connectMessage(err error) string {
	var ce *connect.Error
	if errors.As(err, &ce) {
		return ce.Message()
	}
	return err.Error()
}

func (m *Manager) checkInstance(ctx context.Context, id string) error {
	_, err := m.Get(ctx, id)
	return err
}

// ListFiles lists a directory.
func (m *Manager) ListFiles(ctx context.Context, id, dir string) ([]FileInfo, error) {
	if err := m.checkInstance(ctx, id); err != nil {
		return nil, err
	}
	res, err := m.d.Agent.ListFiles(ctx, connect.NewRequest(&agentv1.ListFilesRequest{InstanceId: id, Path: dir}))
	if err != nil {
		return nil, fileErr(err)
	}
	out := make([]FileInfo, 0, len(res.Msg.GetEntries()))
	for _, e := range res.Msg.GetEntries() {
		out = append(out, fileInfo(e))
	}
	return out, nil
}

// SearchFiles finds up to limit files by part of their name.
func (m *Manager) SearchFiles(ctx context.Context, id, query string, limit int) ([]FileInfo, error) {
	res, err := m.d.Agent.SearchFiles(ctx, connect.NewRequest(&agentv1.SearchFilesRequest{
		InstanceId: id, Query: query, Limit: uint32(max(limit, 0)), //nolint:gosec // small
	}))
	if err != nil {
		return nil, fileErr(err)
	}
	out := make([]FileInfo, 0, len(res.Msg.GetEntries()))
	for _, e := range res.Msg.GetEntries() {
		out = append(out, fileInfo(e))
	}
	return out, nil
}

// TextFile is a file opened in the editor.
type TextFile struct {
	Info    FileInfo
	Content string
	// Encoding is how the file is stored ("utf8", "utf16le", …); the editor
	// works in UTF-8 and saving writes the file back in the same encoding.
	Encoding string
	// Hash identifies this version of the file; send it back when saving
	// so edits made elsewhere in the meantime are not overwritten.
	Hash string
}

func hashOf(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// ReadText opens a text file for the editor.
func (m *Manager) ReadText(ctx context.Context, id, path string) (TextFile, error) {
	if err := m.checkInstance(ctx, id); err != nil {
		return TextFile{}, err
	}
	data, info, err := m.readFile(ctx, id, path)
	if err != nil {
		return TextFile{}, fileErr(err)
	}
	if info == nil {
		return TextFile{}, ErrFileMissing
	}
	enc, text, err := textenc.Detect(data)
	if err != nil || bytes.IndexByte(text, 0) >= 0 || !utf8.Valid(text) {
		return TextFile{}, ErrNotText
	}
	return TextFile{Info: fileInfo(info), Content: string(text), Encoding: string(enc), Hash: hashOf(data)}, nil
}

// WriteText saves a text file. With a non-empty expectHash the save fails
// with ErrFileChanged if the file is no longer the version the editor
// opened. An empty expectHash creates or overwrites the file.
func (m *Manager) WriteText(ctx context.Context, id, path, content, expectHash string) (string, error) {
	if err := m.checkInstance(ctx, id); err != nil {
		return "", err
	}
	if len(content) > MaxTextSize {
		return "", say.Errorf("%w: the file is larger than %d MiB", ErrInvalid, MaxTextSize>>20)
	}
	if err := m.checkLocked(ctx, id, path); err != nil {
		return "", err
	}
	cur, info, err := m.readFile(ctx, id, path)
	if err != nil {
		return "", fileErr(err)
	}
	if expectHash != "" && (info == nil || hashOf(cur) != expectHash) {
		return "", ErrFileChanged
	}
	// Keep the file's encoding (UTF-16 for some games).
	enc := textenc.UTF8
	if info != nil {
		if e, _, err := textenc.Detect(cur); err == nil {
			enc = e
		}
	}
	out := textenc.Encode(enc, []byte(content))
	if !bytes.Equal(out, cur) || info == nil {
		if err := m.writeVersioned(editing(ctx, store.VersionEditor), id, path, cur, out); err != nil {
			return "", err
		}
	}
	return hashOf(out), nil
}

// checkLocked refuses to change a config file the game rewrites when it
// stops, while it runs (see templates.ConfigFile.LockedWhileRunning).
func (m *Manager) checkLocked(ctx context.Context, id, path string) error {
	in, err := m.Get(ctx, id)
	if err != nil {
		return err
	}
	t, err := m.Template(in)
	if err != nil {
		return nil // no template, nothing is locked
	}
	cf := t.ConfigFile(strings.TrimPrefix(path, "/"))
	if cf == nil || !cf.LockedWhileRunning {
		return nil
	}
	l := m.get(id)
	m.mu.Lock()
	isRunning := running(l.rt)
	m.mu.Unlock()
	if isRunning {
		return say.Errorf("%w: stop the server before editing %s; the game rewrites it when it stops", ErrState, cf.Path)
	}
	return nil
}

// StatFile describes one file.
func (m *Manager) StatFile(ctx context.Context, id, path string) (FileInfo, error) {
	if err := m.checkInstance(ctx, id); err != nil {
		return FileInfo{}, err
	}
	res, err := m.d.Agent.StatFile(ctx, connect.NewRequest(&agentv1.StatFileRequest{InstanceId: id, Path: path}))
	if err != nil {
		return FileInfo{}, fileErr(err)
	}
	return fileInfo(res.Msg.GetInfo()), nil
}

// Download streams a file to w.
func (m *Manager) Download(ctx context.Context, id, path string, w io.Writer) error {
	stream, err := m.d.Agent.ReadFile(ctx, connect.NewRequest(&agentv1.ReadFileRequest{InstanceId: id, Path: path}))
	if err != nil {
		return fileErr(err)
	}
	defer func() { _ = stream.Close() }()
	for stream.Receive() {
		if _, err := w.Write(stream.Msg().GetData()); err != nil {
			return err
		}
	}
	return fileErr(stream.Err())
}

// MaxUploadChunk is the largest upload chunk the API accepts.
const MaxUploadChunk = 8 << 20

// UploadChunk writes part of an upload. Chunks must arrive in order; the
// file appears under its name only after the final chunk.
func (m *Manager) UploadChunk(ctx context.Context, id, path string, offset int64, data []byte, final bool) (int64, error) {
	if err := m.checkInstance(ctx, id); err != nil {
		return 0, err
	}
	if offset < 0 || len(data) > MaxUploadChunk {
		return 0, say.Errorf("%w: bad chunk", ErrInvalid)
	}
	var size uint64
	for i := 0; ; i += writeChunk {
		end := min(i+writeChunk, len(data))
		last := end == len(data)
		res, err := m.d.Agent.WriteFile(ctx, connect.NewRequest(&agentv1.WriteFileRequest{
			InstanceId: id, Path: path, Offset: uint64(offset) + uint64(i), Data: data[i:end], Final: final && last, //nolint:gosec // non-negative
		}))
		if err != nil {
			return 0, fileErr(err)
		}
		size = res.Msg.GetSize()
		if last {
			break
		}
	}
	return int64(size), nil //nolint:gosec // sizes fit int64
}

// MakeDir creates a directory and its parents.
func (m *Manager) MakeDir(ctx context.Context, id, path string) error {
	if err := m.checkInstance(ctx, id); err != nil {
		return err
	}
	_, err := m.d.Agent.MakeDir(ctx, connect.NewRequest(&agentv1.MakeDirRequest{InstanceId: id, Path: path}))
	return fileErr(err)
}

// Move renames or moves a file or directory.
func (m *Manager) Move(ctx context.Context, id, from, to string) error {
	if err := m.checkInstance(ctx, id); err != nil {
		return err
	}
	_, err := m.d.Agent.MoveFile(ctx, connect.NewRequest(&agentv1.MoveFileRequest{InstanceId: id, From: from, To: to}))
	return fileErr(err)
}

// DeleteFiles deletes files and directories.
func (m *Manager) DeleteFiles(ctx context.Context, id string, paths []string) error {
	if err := m.checkInstance(ctx, id); err != nil {
		return err
	}
	if len(paths) == 0 {
		return nil
	}
	_, err := m.d.Agent.DeleteFiles(ctx, connect.NewRequest(&agentv1.DeleteFilesRequest{InstanceId: id, Paths: paths}))
	return fileErr(err)
}

// Extract unpacks an archive into a directory.
func (m *Manager) Extract(ctx context.Context, id, path, dest string) (files, size uint64, err error) {
	if err := m.checkInstance(ctx, id); err != nil {
		return 0, 0, err
	}
	res, err := m.d.Agent.ExtractArchive(ctx, connect.NewRequest(&agentv1.ExtractArchiveRequest{InstanceId: id, Path: path, Destination: dest}))
	if err != nil {
		return 0, 0, fileErr(err)
	}
	return res.Msg.GetFiles(), res.Msg.GetBytes(), nil
}

// Compress packs paths into a zip file.
func (m *Manager) Compress(ctx context.Context, id string, paths []string, dest string) (files, size uint64, err error) {
	if err := m.checkInstance(ctx, id); err != nil {
		return 0, 0, err
	}
	res, err := m.d.Agent.CreateArchive(ctx, connect.NewRequest(&agentv1.CreateArchiveRequest{InstanceId: id, Paths: paths, Destination: dest}))
	if err != nil {
		return 0, 0, fileErr(err)
	}
	return res.Msg.GetFiles(), res.Msg.GetBytes(), nil
}
