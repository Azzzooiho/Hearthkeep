// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"connectrpc.com/connect"

	"github.com/azzzooiho/hearthkeep/images"
	"github.com/azzzooiho/hearthkeep/internal/agent/console"
	"github.com/azzzooiho/hearthkeep/internal/agent/files"
	"github.com/azzzooiho/hearthkeep/internal/agent/rcon"
	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
)

// maxChunk bounds file chunks in both directions.
const maxChunk = 1 << 20

// rpcErr maps internal errors to Connect codes so the controller can tell
// "not found" from "bad request" from "broken".
func rpcErr(err error) error {
	if err == nil {
		return nil
	}
	var ce *connect.Error
	switch {
	case errors.As(err, &ce):
		return err
	case errors.Is(err, ErrNotFound), errors.Is(err, fs.ErrNotExist):
		return connect.NewError(connect.CodeNotFound, err)
	case errors.Is(err, ErrRunning), errors.Is(err, ErrRunAsRoot), errors.Is(err, files.ErrOffset), errors.Is(err, fs.ErrExist), errors.Is(err, files.ErrArchiveDiffers):
		return connect.NewError(connect.CodeFailedPrecondition, err)
	case errors.Is(err, files.ErrInvalidPath), errors.Is(err, files.ErrIsRoot):
		return connect.NewError(connect.CodeInvalidArgument, err)
	case errors.Is(err, files.ErrTooLarge), errors.Is(err, files.ErrArchiveLimit), errors.Is(err, files.ErrDiskFull):
		return connect.NewError(connect.CodeResourceExhausted, err)
	case errors.Is(err, rcon.ErrAuth):
		return connect.NewError(connect.CodePermissionDenied, err)
	case errors.Is(err, context.DeadlineExceeded):
		return connect.NewError(connect.CodeDeadlineExceeded, err)
	default:
		return connect.NewError(connect.CodeInternal, err)
	}
}

var errNoDocker = connect.NewError(connect.CodeUnavailable, errors.New("Docker is not available on this node"))

func (a *Agent) runtime() (*Runtime, error) {
	if a.rt == nil {
		return nil, errNoDocker
	}
	return a.rt, nil
}

func (a *Agent) dir(id string) (*files.Dir, error) {
	if !ValidID(id) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid instance id"))
	}
	path, err := a.prepare(id)
	if err != nil {
		return nil, rpcErr(err)
	}
	d, err := files.Open(path)
	return d, rpcErr(err)
}

// DataDir returns an instance's data directory, creating it if needed.
// The SFTP server uses it.
func (a *Agent) DataDir(id string) (string, error) {
	if !ValidID(id) {
		return "", fmt.Errorf("invalid instance id %q", id)
	}
	return a.prepare(id)
}

// prepare creates an instance's data directory. Files can be managed
// while Docker is unavailable, so this does not need the runtime.
func (a *Agent) prepare(id string) (string, error) {
	if a.rt != nil {
		return a.rt.Prepare(id)
	}
	if !ValidID(id) {
		return "", fmt.Errorf("invalid instance id %q", id)
	}
	if a.opts.InstancesDir == "" {
		return "", errNoDocker
	}
	dir := filepath.Join(a.opts.InstancesDir, id)
	return dir, os.MkdirAll(dir, 0o750)
}

// ---- instances ----

// PrepareInstance implements AgentService.PrepareInstance.
func (a *Agent) PrepareInstance(_ context.Context, req *connect.Request[agentv1.PrepareInstanceRequest]) (*connect.Response[agentv1.PrepareInstanceResponse], error) {
	dir, err := a.prepare(req.Msg.GetInstanceId())
	if err != nil {
		return nil, rpcErr(err)
	}
	return connect.NewResponse(&agentv1.PrepareInstanceResponse{DataDir: dir}), nil
}

// StartInstance implements AgentService.StartInstance.
func (a *Agent) StartInstance(ctx context.Context, req *connect.Request[agentv1.StartInstanceRequest]) (*connect.Response[agentv1.StartInstanceResponse], error) {
	rt, err := a.runtime()
	if err != nil {
		return nil, err
	}
	r, err := rt.Start(ctx, req.Msg.GetSpec())
	if err != nil {
		return nil, rpcErr(err)
	}
	return connect.NewResponse(&agentv1.StartInstanceResponse{Runtime: r}), nil
}

// StopInstance implements AgentService.StopInstance.
func (a *Agent) StopInstance(ctx context.Context, req *connect.Request[agentv1.StopInstanceRequest]) (*connect.Response[agentv1.StopInstanceResponse], error) {
	rt, err := a.runtime()
	if err != nil {
		return nil, err
	}
	m := req.Msg
	r, killed, err := rt.Stop(ctx, m.GetInstanceId(), m.GetStopCommand(), time.Duration(m.GetTimeoutSeconds())*time.Second)
	if err != nil {
		return nil, rpcErr(err)
	}
	return connect.NewResponse(&agentv1.StopInstanceResponse{Runtime: r, Killed: killed}), nil
}

// KillInstance implements AgentService.KillInstance.
func (a *Agent) KillInstance(ctx context.Context, req *connect.Request[agentv1.KillInstanceRequest]) (*connect.Response[agentv1.KillInstanceResponse], error) {
	rt, err := a.runtime()
	if err != nil {
		return nil, err
	}
	if err := rt.Kill(ctx, req.Msg.GetInstanceId()); err != nil {
		return nil, rpcErr(err)
	}
	return connect.NewResponse(&agentv1.KillInstanceResponse{}), nil
}

// RemoveInstance implements AgentService.RemoveInstance.
func (a *Agent) RemoveInstance(ctx context.Context, req *connect.Request[agentv1.RemoveInstanceRequest]) (*connect.Response[agentv1.RemoveInstanceResponse], error) {
	if a.rt == nil && a.opts.Docker == nil {
		// No Docker configured at all (tests): there are no containers.
		dir, err := a.prepare(req.Msg.GetInstanceId())
		if err != nil {
			return nil, rpcErr(err)
		}
		if req.Msg.GetDeleteData() {
			if err := os.RemoveAll(dir); err != nil {
				return nil, rpcErr(err)
			}
		}
		if req.Msg.GetDeleteBackups() {
			if err := a.removeBackups(req.Msg.GetInstanceId()); err != nil {
				return nil, rpcErr(err)
			}
		}
		return connect.NewResponse(&agentv1.RemoveInstanceResponse{}), nil
	}
	rt, err := a.runtime()
	if err != nil {
		return nil, err
	}
	if err := rt.Remove(ctx, req.Msg.GetInstanceId(), req.Msg.GetDeleteData()); err != nil {
		return nil, rpcErr(err)
	}
	if req.Msg.GetDeleteBackups() {
		if err := a.removeBackups(req.Msg.GetInstanceId()); err != nil {
			return nil, rpcErr(err)
		}
	}
	return connect.NewResponse(&agentv1.RemoveInstanceResponse{}), nil
}

// CopyInstanceData implements AgentService.CopyInstanceData.
func (a *Agent) CopyInstanceData(_ context.Context, req *connect.Request[agentv1.CopyInstanceDataRequest]) (*connect.Response[agentv1.CopyInstanceDataResponse], error) {
	rt, err := a.runtime()
	if err != nil {
		return nil, err
	}
	st, err := rt.CopyData(req.Msg.GetSourceInstanceId(), req.Msg.GetTargetInstanceId())
	if err != nil {
		return nil, rpcErr(err)
	}
	return connect.NewResponse(&agentv1.CopyInstanceDataResponse{BytesCopied: uint64(st.Bytes)}), nil //nolint:gosec // non-negative
}

// GetInstanceImage implements the AgentService RPC.
func (a *Agent) GetInstanceImage(ctx context.Context, req *connect.Request[agentv1.GetInstanceImageRequest]) (*connect.Response[agentv1.GetInstanceImageResponse], error) {
	rt, err := a.runtime()
	if err != nil {
		return nil, err
	}
	image, digest, err := rt.Image(ctx, req.Msg.GetInstanceId())
	if err != nil {
		return nil, rpcErr(err)
	}
	return connect.NewResponse(&agentv1.GetInstanceImageResponse{Image: image, Digest: digest}), nil
}

// ListInstances implements AgentService.ListInstances.
func (a *Agent) ListInstances(ctx context.Context, _ *connect.Request[agentv1.ListInstancesRequest]) (*connect.Response[agentv1.ListInstancesResponse], error) {
	rt, err := a.runtime()
	if err != nil {
		return nil, err
	}
	list, err := rt.List(ctx)
	if err != nil {
		return nil, rpcErr(err)
	}
	return connect.NewResponse(&agentv1.ListInstancesResponse{Instances: list}), nil
}

// ListNetworks implements AgentService.ListNetworks.
func (a *Agent) ListNetworks(ctx context.Context, _ *connect.Request[agentv1.ListNetworksRequest]) (*connect.Response[agentv1.ListNetworksResponse], error) {
	rt, err := a.runtime()
	if err != nil {
		return nil, err
	}
	list, err := rt.Networks(ctx)
	if err != nil {
		return nil, rpcErr(err)
	}
	return connect.NewResponse(&agentv1.ListNetworksResponse{Networks: list}), nil
}

// WatchInstances implements AgentService.WatchInstances.
func (a *Agent) WatchInstances(ctx context.Context, _ *connect.Request[agentv1.WatchInstancesRequest], stream *connect.ServerStream[agentv1.WatchInstancesResponse]) error {
	rt, err := a.runtime()
	if err != nil {
		return err
	}
	ch, cancel := rt.Watch()
	defer cancel()
	// Send headers now so the client knows the watch is established.
	if err := stream.Send(&agentv1.WatchInstancesResponse{Event: "watching"}); err != nil {
		return err
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case ev := <-ch:
			if err := stream.Send(ev); err != nil {
				return err
			}
		}
	}
}

// CheckPorts implements AgentService.CheckPorts.
func (a *Agent) CheckPorts(_ context.Context, req *connect.Request[agentv1.CheckPortsRequest]) (*connect.Response[agentv1.CheckPortsResponse], error) {
	return connect.NewResponse(&agentv1.CheckPortsResponse{InUse: PortsInUse(req.Msg.GetPorts())}), nil
}

// ---- console and monitoring ----

func toProtoLines(ls []console.Line) []*agentv1.ConsoleLine {
	out := make([]*agentv1.ConsoleLine, len(ls))
	for i, l := range ls {
		out[i] = &agentv1.ConsoleLine{TimeUnixMs: l.Time.UnixMilli(), Stream: agentv1.ConsoleStream(l.Stream), Text: l.Text} //nolint:gosec // small enum
	}
	return out
}

// AttachConsole implements AgentService.AttachConsole. The stream lives
// until the client cancels, across restarts of the game.
func (a *Agent) AttachConsole(ctx context.Context, req *connect.Request[agentv1.AttachConsoleRequest], stream *connect.ServerStream[agentv1.AttachConsoleResponse]) error {
	rt, err := a.runtime()
	if err != nil {
		return err
	}
	if !ValidID(req.Msg.GetInstanceId()) {
		return connect.NewError(connect.CodeInvalidArgument, errors.New("invalid instance id"))
	}
	hist, live, cancel := rt.Console(req.Msg.GetInstanceId()).Subscribe(int(req.Msg.GetHistory()))
	defer cancel()
	if err := stream.Send(&agentv1.AttachConsoleResponse{Lines: toProtoLines(hist)}); err != nil {
		return err
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case ls := <-live:
			if err := stream.Send(&agentv1.AttachConsoleResponse{Lines: toProtoLines(ls)}); err != nil {
				return err
			}
		}
	}
}

// SendInput implements AgentService.SendInput.
func (a *Agent) SendInput(_ context.Context, req *connect.Request[agentv1.SendInputRequest]) (*connect.Response[agentv1.SendInputResponse], error) {
	rt, err := a.runtime()
	if err != nil {
		return nil, err
	}
	if !ValidID(req.Msg.GetInstanceId()) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid instance id"))
	}
	if err := rt.SendInput(req.Msg.GetInstanceId(), req.Msg.GetLine()); err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	return connect.NewResponse(&agentv1.SendInputResponse{}), nil
}

// AppendConsole implements AgentService.AppendConsole.
func (a *Agent) AppendConsole(_ context.Context, req *connect.Request[agentv1.AppendConsoleRequest]) (*connect.Response[agentv1.AppendConsoleResponse], error) {
	rt, err := a.runtime()
	if err != nil {
		return nil, err
	}
	if !ValidID(req.Msg.GetInstanceId()) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid instance id"))
	}
	lines := make([]console.Line, 0, len(req.Msg.GetLines()))
	for _, l := range req.Msg.GetLines() {
		s := console.Stream(l.GetStream())
		if s < console.Stdout || s > console.Panel {
			s = console.Panel
		}
		var t time.Time
		if l.GetTimeUnixMs() > 0 {
			t = time.UnixMilli(l.GetTimeUnixMs())
		}
		lines = append(lines, console.Line{Time: t, Stream: s, Text: l.GetText()})
	}
	rt.Console(req.Msg.GetInstanceId()).Add(lines...)
	return connect.NewResponse(&agentv1.AppendConsoleResponse{}), nil
}

// GetStats implements AgentService.GetStats.
func (a *Agent) GetStats(context.Context, *connect.Request[agentv1.GetStatsRequest]) (*connect.Response[agentv1.GetStatsResponse], error) {
	rt, err := a.runtime()
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&agentv1.GetStatsResponse{Stats: rt.Stats()}), nil
}

// RconCommand implements AgentService.RconCommand.
func (a *Agent) RconCommand(ctx context.Context, req *connect.Request[agentv1.RconCommandRequest]) (*connect.Response[agentv1.RconCommandResponse], error) {
	rt, err := a.runtime()
	if err != nil {
		return nil, err
	}
	m := req.Msg
	addr, err := rt.Address(ctx, m.GetInstanceId(), m.GetPort())
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	timeout := time.Duration(m.GetTimeoutSeconds()) * time.Second
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	out, err := rcon.Run(ctx, addr, m.GetPassword(), m.GetCommand())
	if err != nil {
		if errors.Is(err, rcon.ErrAuth) {
			return nil, rpcErr(err)
		}
		return nil, connect.NewError(connect.CodeUnavailable, err)
	}
	return connect.NewResponse(&agentv1.RconCommandResponse{Output: out}), nil
}

// maxHTTPBody bounds what HTTPGet reads from a game.
const maxHTTPBody = 1 << 20

// HTTPGet implements AgentService.HTTPGet. It only talks to the instance's
// own address, so it cannot be used to reach other hosts.
func (a *Agent) HTTPGet(ctx context.Context, req *connect.Request[agentv1.HTTPGetRequest]) (*connect.Response[agentv1.HTTPGetResponse], error) {
	rt, err := a.runtime()
	if err != nil {
		return nil, err
	}
	m := req.Msg
	if !strings.HasPrefix(m.GetPath(), "/") || strings.ContainsAny(m.GetPath(), " \r\n#") {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("path must start with / and contain no spaces"))
	}
	addr, err := rt.Address(ctx, m.GetInstanceId(), m.GetPort())
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	timeout := time.Duration(m.GetTimeoutSeconds()) * time.Second
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	hreq, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+m.GetPath(), nil)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	// No proxy and no redirects: the request must reach the game itself.
	cl := &http.Client{
		Transport:     &http.Transport{Proxy: nil, DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	res, err := cl.Do(hreq)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, err)
	}
	defer func() { _ = res.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(res.Body, maxHTTPBody))
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, err)
	}
	return connect.NewResponse(&agentv1.HTTPGetResponse{Status: int32(res.StatusCode), Body: body}), nil //nolint:gosec // HTTP status codes are small
}

// ---- install helpers ----

// PullImage implements AgentService.PullImage.
func (a *Agent) PullImage(ctx context.Context, req *connect.Request[agentv1.PullImageRequest], stream *connect.ServerStream[agentv1.PullImageResponse]) error {
	rt, err := a.runtime()
	if err != nil {
		return err
	}
	if req.Msg.GetIfMissing() && rt.HasImage(ctx, req.Msg.GetImage()) {
		return nil
	}
	var sendErr error
	if img, ok := images.ForRef(req.Msg.GetImage()); ok {
		// One of our own images: build it here instead of pulling it.
		err = rt.Build(ctx, img, func(line string) {
			if sendErr == nil {
				sendErr = stream.Send(&agentv1.PullImageResponse{Status: line, Building: true})
			}
		})
		if err != nil {
			return connect.NewError(connect.CodeUnavailable, err)
		}
		return sendErr
	}
	err = rt.Pull(ctx, req.Msg.GetImage(), func(status string, cur, total uint64) {
		if sendErr == nil {
			sendErr = stream.Send(&agentv1.PullImageResponse{Status: status, Current: cur, Total: total})
		}
	})
	if err != nil {
		return connect.NewError(connect.CodeUnavailable, err)
	}
	return sendErr
}

// DownloadFile implements AgentService.DownloadFile.
func (a *Agent) DownloadFile(ctx context.Context, req *connect.Request[agentv1.DownloadFileRequest], stream *connect.ServerStream[agentv1.DownloadFileResponse]) error {
	rt, err := a.runtime()
	if err != nil {
		return err
	}
	m := req.Msg
	var sendErr error
	err = rt.Download(ctx, m.GetInstanceId(), m.GetUrl(), m.GetPath(), Checksums{SHA1: m.GetSha1(), SHA256: m.GetSha256(), SHA512: m.GetSha512()}, func(done, total uint64) {
		if sendErr == nil {
			sendErr = stream.Send(&agentv1.DownloadFileResponse{Done: done, Total: total})
		}
	})
	if err != nil {
		var ce *connect.Error
		if errors.As(err, &ce) || errors.Is(err, files.ErrInvalidPath) {
			return rpcErr(err)
		}
		return connect.NewError(connect.CodeUnavailable, err)
	}
	return sendErr
}

// RunTask implements AgentService.RunTask.
func (a *Agent) RunTask(ctx context.Context, req *connect.Request[agentv1.RunTaskRequest], stream *connect.ServerStream[agentv1.RunTaskResponse]) error {
	rt, err := a.runtime()
	if err != nil {
		return err
	}
	m := req.Msg
	var sendErr error
	code, err := rt.RunTask(ctx, TaskSpec{
		InstanceID: m.GetInstanceId(),
		Image:      m.GetImage(),
		Command:    m.GetCommand(),
		Env:        m.GetEnv(),
		Workdir:    m.GetWorkdir(),
		Memory:     m.GetMemoryBytes(),
		Timeout:    time.Duration(m.GetTimeoutSeconds()) * time.Second,

		SteamProfile: m.GetSteamProfile(),
		Stdin:        m.GetStdin(),
		Redact:       m.GetRedact(),
	}, func(ls []console.Line) {
		if sendErr == nil {
			sendErr = stream.Send(&agentv1.RunTaskResponse{Lines: toProtoLines(ls)})
		}
	})
	if err != nil {
		return rpcErr(err)
	}
	if sendErr != nil {
		return sendErr
	}
	return stream.Send(&agentv1.RunTaskResponse{Done: true, ExitCode: int32(code)}) //nolint:gosec // exit codes are small
}

// SendTaskInput implements AgentService.SendTaskInput.
func (a *Agent) SendTaskInput(_ context.Context, req *connect.Request[agentv1.SendTaskInputRequest]) (*connect.Response[agentv1.SendTaskInputResponse], error) {
	rt, err := a.runtime()
	if err != nil {
		return nil, err
	}
	if err := rt.SendTaskInput(req.Msg.GetInstanceId(), req.Msg.GetData(), req.Msg.GetRedact()); err != nil {
		if errors.Is(err, ErrNoTask) {
			return nil, connect.NewError(connect.CodeFailedPrecondition, err)
		}
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	return connect.NewResponse(&agentv1.SendTaskInputResponse{}), nil
}

// RemoveSteamProfile implements AgentService.RemoveSteamProfile.
func (a *Agent) RemoveSteamProfile(_ context.Context, req *connect.Request[agentv1.RemoveSteamProfileRequest]) (*connect.Response[agentv1.RemoveSteamProfileResponse], error) {
	rt, err := a.runtime()
	if err != nil {
		return nil, err
	}
	if err := rt.RemoveSteamProfile(req.Msg.GetProfile()); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	return connect.NewResponse(&agentv1.RemoveSteamProfileResponse{}), nil
}

// ---- files ----

func toProtoInfo(in files.Info) *agentv1.FileInfo {
	return &agentv1.FileInfo{
		Name:        in.Name,
		Path:        in.Path,
		IsDir:       in.IsDir,
		IsSymlink:   in.IsSymlink,
		Size:        uint64(max(in.Size, 0)), //nolint:gosec // non-negative
		ModTimeUnix: in.ModTime.Unix(),
		Mode:        uint32(in.Mode.Perm()),
	}
}

// ListFiles implements AgentService.ListFiles.
func (a *Agent) ListFiles(_ context.Context, req *connect.Request[agentv1.ListFilesRequest]) (*connect.Response[agentv1.ListFilesResponse], error) {
	d, err := a.dir(req.Msg.GetInstanceId())
	if err != nil {
		return nil, err
	}
	defer func() { _ = d.Close() }()
	list, err := d.List(req.Msg.GetPath())
	if err != nil {
		return nil, rpcErr(err)
	}
	out := make([]*agentv1.FileInfo, len(list))
	for i, e := range list {
		out[i] = toProtoInfo(e)
	}
	return connect.NewResponse(&agentv1.ListFilesResponse{Entries: out}), nil
}

// SearchFiles implements AgentService.SearchFiles.
func (a *Agent) SearchFiles(ctx context.Context, req *connect.Request[agentv1.SearchFilesRequest]) (*connect.Response[agentv1.SearchFilesResponse], error) {
	d, err := a.dir(req.Msg.GetInstanceId())
	if err != nil {
		return nil, err
	}
	defer func() { _ = d.Close() }()
	list, err := d.Search(ctx, req.Msg.GetQuery(), int(min(max(req.Msg.GetLimit(), 1), 200)))
	if err != nil {
		return nil, rpcErr(err)
	}
	out := make([]*agentv1.FileInfo, len(list))
	for i, e := range list {
		out[i] = toProtoInfo(e)
	}
	return connect.NewResponse(&agentv1.SearchFilesResponse{Entries: out}), nil
}

// StatFile implements AgentService.StatFile.
func (a *Agent) StatFile(_ context.Context, req *connect.Request[agentv1.StatFileRequest]) (*connect.Response[agentv1.StatFileResponse], error) {
	d, err := a.dir(req.Msg.GetInstanceId())
	if err != nil {
		return nil, err
	}
	defer func() { _ = d.Close() }()
	in, err := d.Stat(req.Msg.GetPath())
	if err != nil {
		return nil, rpcErr(err)
	}
	return connect.NewResponse(&agentv1.StatFileResponse{Info: toProtoInfo(in)}), nil
}

// ReadFile implements AgentService.ReadFile.
func (a *Agent) ReadFile(_ context.Context, req *connect.Request[agentv1.ReadFileRequest], stream *connect.ServerStream[agentv1.ReadFileResponse]) error {
	d, err := a.dir(req.Msg.GetInstanceId())
	if err != nil {
		return err
	}
	defer func() { _ = d.Close() }()
	f, in, err := d.OpenRead(req.Msg.GetPath(), int64(req.Msg.GetMaxSize())) //nolint:gosec // limits fit int64
	if err != nil {
		return rpcErr(err)
	}
	defer func() { _ = f.Close() }()
	first := &agentv1.ReadFileResponse{Info: toProtoInfo(in)}
	buf := make([]byte, maxChunk)
	for {
		n, rerr := f.Read(buf)
		if n > 0 || first != nil {
			msg := first
			if msg == nil {
				msg = &agentv1.ReadFileResponse{}
			}
			first = nil
			msg.Data = buf[:n]
			if err := stream.Send(msg); err != nil {
				return err
			}
		}
		if errors.Is(rerr, io.EOF) {
			return nil
		}
		if rerr != nil {
			return rpcErr(rerr)
		}
	}
}

// WriteFile implements AgentService.WriteFile.
func (a *Agent) WriteFile(_ context.Context, req *connect.Request[agentv1.WriteFileRequest]) (*connect.Response[agentv1.WriteFileResponse], error) {
	m := req.Msg
	if len(m.GetData()) > 8*maxChunk {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("chunk too large"))
	}
	d, err := a.dir(m.GetInstanceId())
	if err != nil {
		return nil, err
	}
	defer func() { _ = d.Close() }()
	n, err := d.WriteChunk(m.GetPath(), int64(m.GetOffset()), m.GetData(), m.GetFinal()) //nolint:gosec // offsets fit int64
	if err != nil {
		return nil, rpcErr(err)
	}
	return connect.NewResponse(&agentv1.WriteFileResponse{Size: uint64(n)}), nil //nolint:gosec // non-negative
}

// MakeDir implements AgentService.MakeDir.
func (a *Agent) MakeDir(_ context.Context, req *connect.Request[agentv1.MakeDirRequest]) (*connect.Response[agentv1.MakeDirResponse], error) {
	d, err := a.dir(req.Msg.GetInstanceId())
	if err != nil {
		return nil, err
	}
	defer func() { _ = d.Close() }()
	if err := d.MakeDir(req.Msg.GetPath()); err != nil {
		return nil, rpcErr(err)
	}
	return connect.NewResponse(&agentv1.MakeDirResponse{}), nil
}

// SetExecutable implements AgentService.SetExecutable.
func (a *Agent) SetExecutable(_ context.Context, req *connect.Request[agentv1.SetExecutableRequest]) (*connect.Response[agentv1.SetExecutableResponse], error) {
	d, err := a.dir(req.Msg.GetInstanceId())
	if err != nil {
		return nil, err
	}
	defer func() { _ = d.Close() }()
	for _, p := range req.Msg.GetPaths() {
		if err := d.SetExecutable(p); err != nil {
			return nil, rpcErr(err)
		}
	}
	return connect.NewResponse(&agentv1.SetExecutableResponse{}), nil
}

// MoveFile implements AgentService.MoveFile.
func (a *Agent) MoveFile(_ context.Context, req *connect.Request[agentv1.MoveFileRequest]) (*connect.Response[agentv1.MoveFileResponse], error) {
	d, err := a.dir(req.Msg.GetInstanceId())
	if err != nil {
		return nil, err
	}
	defer func() { _ = d.Close() }()
	if err := d.Move(req.Msg.GetFrom(), req.Msg.GetTo()); err != nil {
		if errors.Is(err, files.ErrInvalidPath) || errors.Is(err, files.ErrIsRoot) || errors.Is(err, fs.ErrNotExist) {
			return nil, rpcErr(err)
		}
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	return connect.NewResponse(&agentv1.MoveFileResponse{}), nil
}

// DeleteFiles implements AgentService.DeleteFiles.
func (a *Agent) DeleteFiles(_ context.Context, req *connect.Request[agentv1.DeleteFilesRequest]) (*connect.Response[agentv1.DeleteFilesResponse], error) {
	d, err := a.dir(req.Msg.GetInstanceId())
	if err != nil {
		return nil, err
	}
	defer func() { _ = d.Close() }()
	if err := d.Delete(req.Msg.GetPaths()...); err != nil {
		return nil, rpcErr(err)
	}
	return connect.NewResponse(&agentv1.DeleteFilesResponse{}), nil
}

// ExtractArchive implements AgentService.ExtractArchive.
func (a *Agent) ExtractArchive(_ context.Context, req *connect.Request[agentv1.ExtractArchiveRequest]) (*connect.Response[agentv1.ExtractArchiveResponse], error) {
	d, err := a.dir(req.Msg.GetInstanceId())
	if err != nil {
		return nil, err
	}
	defer func() { _ = d.Close() }()
	lim := files.DefaultLimits
	lim.Keep, lim.From = req.Msg.GetKeep(), req.Msg.GetFrom()
	st, err := d.Extract(req.Msg.GetPath(), req.Msg.GetDestination(), lim)
	if err != nil {
		if errors.Is(err, files.ErrInvalidPath) || errors.Is(err, files.ErrArchiveLimit) || errors.Is(err, files.ErrDiskFull) || errors.Is(err, fs.ErrNotExist) {
			return nil, rpcErr(err)
		}
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	return connect.NewResponse(&agentv1.ExtractArchiveResponse{Files: uint64(st.Files), Bytes: uint64(st.Bytes)}), nil //nolint:gosec // non-negative
}

// CreateArchive implements AgentService.CreateArchive.
func (a *Agent) CreateArchive(_ context.Context, req *connect.Request[agentv1.CreateArchiveRequest]) (*connect.Response[agentv1.CreateArchiveResponse], error) {
	d, err := a.dir(req.Msg.GetInstanceId())
	if err != nil {
		return nil, err
	}
	defer func() { _ = d.Close() }()
	st, err := d.CreateZip(req.Msg.GetPaths(), req.Msg.GetDestination(), req.Msg.GetKeepPaths())
	if err != nil {
		return nil, rpcErr(err)
	}
	return connect.NewResponse(&agentv1.CreateArchiveResponse{Files: uint64(st.Files), Bytes: uint64(st.Bytes)}), nil //nolint:gosec // non-negative
}

// VerifyArchive implements AgentService.VerifyArchive.
func (a *Agent) VerifyArchive(_ context.Context, req *connect.Request[agentv1.VerifyArchiveRequest]) (*connect.Response[agentv1.VerifyArchiveResponse], error) {
	d, err := a.dir(req.Msg.GetInstanceId())
	if err != nil {
		return nil, err
	}
	defer func() { _ = d.Close() }()
	st, err := d.VerifyZip(req.Msg.GetPath(), req.Msg.GetPaths())
	if err != nil {
		return nil, rpcErr(err)
	}
	return connect.NewResponse(&agentv1.VerifyArchiveResponse{Files: uint64(st.Files), Bytes: uint64(st.Bytes)}), nil //nolint:gosec // non-negative
}
