// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"connectrpc.com/connect"

	"github.com/azzzooiho/hearthkeep/internal/configfmt/textenc"
	"github.com/azzzooiho/hearthkeep/internal/controller/installers/bedrock"
	"github.com/azzzooiho/hearthkeep/internal/controller/installers/download"
	"github.com/azzzooiho/hearthkeep/internal/controller/installers/minecraft"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
)

// writeChunk is the size of the chunks files are written to the agent in.
const writeChunk = 1 << 20

// isNotFound reports whether an agent error means a missing file or instance.
func isNotFound(err error) bool { return connect.CodeOf(err) == connect.CodeNotFound }

// readFile reads a whole file of up to 4 MiB from an instance's data
// directory. A missing file returns (nil, nil, nil).
func (m *Manager) readFile(ctx context.Context, id, path string) ([]byte, *agentv1.FileInfo, error) {
	return m.readFileMax(ctx, id, path, maxConfigSize)
}

// readFileMax is readFile with another limit.
func (m *Manager) readFileMax(ctx context.Context, id, path string, limit uint64) ([]byte, *agentv1.FileInfo, error) {
	stream, err := m.d.Agent.ReadFile(ctx, connect.NewRequest(&agentv1.ReadFileRequest{InstanceId: id, Path: path, MaxSize: limit}))
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = stream.Close() }()
	var (
		buf  bytes.Buffer
		info *agentv1.FileInfo
	)
	for stream.Receive() {
		msg := stream.Msg()
		if msg.GetInfo() != nil {
			info = msg.GetInfo()
		}
		buf.Write(msg.GetData())
	}
	if err := stream.Err(); err != nil {
		if isNotFound(err) {
			return nil, nil, nil
		}
		return nil, nil, err
	}
	return buf.Bytes(), info, nil
}

// writeFile replaces a file atomically (the agent writes a temporary file
// and renames it on the final chunk).
func (m *Manager) writeFile(ctx context.Context, id, path string, data []byte) error {
	return m.writeFrom(ctx, id, path, bytes.NewReader(data))
}

// writeFrom streams r into a file in chunks.
func (m *Manager) writeFrom(ctx context.Context, id, path string, r io.Reader) error {
	buf := make([]byte, writeChunk)
	var off uint64
	for {
		n, rerr := io.ReadFull(r, buf)
		final := errors.Is(rerr, io.EOF) || errors.Is(rerr, io.ErrUnexpectedEOF)
		if rerr != nil && !final {
			return rerr
		}
		_, err := m.d.Agent.WriteFile(ctx, connect.NewRequest(&agentv1.WriteFileRequest{
			InstanceId: id, Path: path, Offset: off, Data: buf[:n], Final: final,
		}))
		if err != nil {
			return err
		}
		off += uint64(n) //nolint:gosec // n is non-negative
		if final {
			return nil
		}
	}
}

func (m *Manager) exists(ctx context.Context, id, path string) (bool, error) {
	_, err := m.d.Agent.StatFile(ctx, connect.NewRequest(&agentv1.StatFileRequest{InstanceId: id, Path: path}))
	if isNotFound(err) {
		return false, nil
	}
	return err == nil, err
}

// pullImage pulls an image unless the node already has it, reporting
// progress to the instance's console.
func (m *Manager) pullImage(ctx context.Context, id, image string) error {
	stream, err := m.d.Agent.PullImage(ctx, connect.NewRequest(&agentv1.PullImageRequest{Image: image, IfMissing: true}))
	if err != nil {
		return err
	}
	defer func() { _ = stream.Close() }()
	announced := false
	last := time.Time{}
	for stream.Receive() {
		msg := stream.Msg()
		if msg.GetBuilding() {
			if !announced {
				m.panel(ctx, id, fmt.Sprintf("Building the container image %s on this machine (only needed once; it can take several minutes)…", image))
				announced = true
			}
			// Docker's build steps ("Step 2/5 : RUN …") show progress.
			if st := msg.GetStatus(); strings.HasPrefix(st, "Step ") {
				m.panel(ctx, id, "  "+truncate(st, 160))
			}
			continue
		}
		if !announced {
			m.panel(ctx, id, fmt.Sprintf("Downloading the container image %s (only needed once)…", image))
			announced = true
		}
		if time.Since(last) > 5*time.Second && msg.GetTotal() > 0 {
			last = time.Now()
			m.panel(ctx, id, fmt.Sprintf("  %s: %s of %s", msg.GetStatus(), humanBytes(msg.GetCurrent()), humanBytes(msg.GetTotal())))
		}
	}
	if err := stream.Err(); err != nil {
		return fmt.Errorf("pull image %s: %w", image, err)
	}
	if announced {
		m.panel(ctx, id, "Container image ready.")
	}
	return nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

func humanBytes(n uint64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := uint64(unit), 0
	for v := n / unit; v >= unit; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}

// installOps runs installer steps through the agent.
type installOps struct {
	m     *Manager
	id    string
	image func(java int) (string, error)
}

var (
	_ minecraft.Ops = (*installOps)(nil)
	_ bedrock.Ops   = (*installOps)(nil)
	_ download.Ops  = (*installOps)(nil)
)

func (o *installOps) Extract(ctx context.Context, archive, dest string, keep []string) error {
	_, err := o.m.d.Agent.ExtractArchive(ctx, connect.NewRequest(&agentv1.ExtractArchiveRequest{
		InstanceId: o.id, Path: archive, Destination: dest, Keep: keep,
	}))
	return err
}

func (o *installOps) ExtractFrom(ctx context.Context, archive, from, dest string, keep []string) (int, error) {
	res, err := o.m.d.Agent.ExtractArchive(ctx, connect.NewRequest(&agentv1.ExtractArchiveRequest{
		InstanceId: o.id, Path: archive, Destination: dest, Keep: keep, From: from,
	}))
	if err != nil {
		return 0, err
	}
	return int(res.Msg.GetFiles()), nil //nolint:gosec // at most 500,000
}

func (o *installOps) SetExecutable(ctx context.Context, paths ...string) error {
	_, err := o.m.d.Agent.SetExecutable(ctx, connect.NewRequest(&agentv1.SetExecutableRequest{InstanceId: o.id, Paths: paths}))
	return err
}

func (o *installOps) WriteFile(ctx context.Context, path string, data []byte) error {
	return o.m.writeFile(ctx, o.id, path, data)
}

// writeSeedFiles writes the template's default files that do not exist.
func (m *Manager) writeSeedFiles(ctx context.Context, id string, t *templates.Template) error {
	for _, f := range t.Files {
		ok, err := m.exists(ctx, id, f.Path)
		if err != nil {
			return err
		}
		if ok {
			continue
		}
		data := []byte(f.Content)
		if cf := t.ConfigFile(f.Path); cf != nil && cf.Encoding != "" {
			// Written in the encoding the game expects (ACC: UTF-16).
			data = textenc.Encode(textenc.Encoding(cf.Encoding), data)
		}
		if err := m.writeFile(ctx, id, f.Path, data); err != nil {
			return fmt.Errorf("write %s: %w", f.Path, err)
		}
	}
	return nil
}

func (o *installOps) Log(msg string) { o.m.panel(o.m.bg(), o.id, msg) }

func (o *installOps) Download(ctx context.Context, url, path, sha1, sha256 string) error {
	stream, err := o.m.d.Agent.DownloadFile(ctx, connect.NewRequest(&agentv1.DownloadFileRequest{
		InstanceId: o.id, Url: url, Path: path, Sha1: sha1, Sha256: sha256,
	}))
	if err != nil {
		return err
	}
	defer func() { _ = stream.Close() }()
	o.Log("Downloading " + url)
	last := time.Now()
	for stream.Receive() {
		msg := stream.Msg()
		if time.Since(last) > 3*time.Second && msg.GetTotal() > 0 {
			last = time.Now()
			o.Log(fmt.Sprintf("  %s of %s", humanBytes(msg.GetDone()), humanBytes(msg.GetTotal())))
		}
	}
	return stream.Err()
}

func (o *installOps) RunJava(ctx context.Context, java int, args []string) (int, error) {
	image, err := o.image(java)
	if err != nil {
		return 0, err
	}
	if err := o.m.pullImage(ctx, o.id, image); err != nil {
		return 0, err
	}
	stream, err := o.m.d.Agent.RunTask(ctx, connect.NewRequest(&agentv1.RunTaskRequest{
		InstanceId:     o.id,
		Image:          image,
		Command:        append([]string{"java"}, args...),
		MemoryBytes:    2 << 30,
		TimeoutSeconds: 30 * 60,
	}))
	if err != nil {
		return 0, err
	}
	defer func() { _ = stream.Close() }()
	code := -1
	for stream.Receive() {
		msg := stream.Msg()
		if len(msg.GetLines()) > 0 {
			texts := make([]string, len(msg.GetLines()))
			for i, l := range msg.GetLines() {
				texts[i] = l.GetText()
			}
			o.m.consoleLines(ctx, o.id, agentv1.ConsoleStream_CONSOLE_STREAM_STDOUT, texts...)
		}
		if msg.GetDone() {
			code = int(msg.GetExitCode())
		}
	}
	if err := stream.Err(); err != nil {
		return 0, err
	}
	return code, nil
}

func (o *installOps) Exists(ctx context.Context, path string) (bool, error) {
	return o.m.exists(ctx, o.id, path)
}

func (o *installOps) List(ctx context.Context, dir string) ([]string, error) {
	res, err := o.m.d.Agent.ListFiles(ctx, connect.NewRequest(&agentv1.ListFilesRequest{InstanceId: o.id, Path: dir}))
	if isNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(res.Msg.GetEntries()))
	for _, e := range res.Msg.GetEntries() {
		names = append(names, e.GetName())
	}
	return names, nil
}

func (o *installOps) Delete(ctx context.Context, paths ...string) error {
	_, err := o.m.d.Agent.DeleteFiles(ctx, connect.NewRequest(&agentv1.DeleteFilesRequest{InstanceId: o.id, Paths: paths}))
	if isNotFound(err) {
		return nil
	}
	return err
}
