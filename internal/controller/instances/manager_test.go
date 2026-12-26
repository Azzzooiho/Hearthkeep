// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"

	"github.com/azzzooiho/hearthkeep/internal/agent"
	"github.com/azzzooiho/hearthkeep/internal/agentlink"
	"github.com/azzzooiho/hearthkeep/internal/controller/installers/minecraft"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	"github.com/azzzooiho/hearthkeep/internal/db"
	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
	"github.com/azzzooiho/hearthkeep/internal/secrets"
	builtin "github.com/azzzooiho/hearthkeep/templates"
)

// fakeAgent is the real agent for files (it works without Docker) with
// containers faked in memory.
type fakeAgent struct {
	*agent.Agent
	dir string

	mu       sync.Mutex
	rts      map[string]*agentv1.InstanceRuntime
	specs    map[string]*agentv1.InstanceSpec
	console  map[string][]*agentv1.ConsoleLine
	inputs   map[string][]string
	watchers []chan *agentv1.WatchInstancesResponse
	subs     map[string][]chan []*agentv1.ConsoleLine
	diskFree uint64
	ticks    func() (all, steal uint64)
	// pages are answers of HTTPGet, and gets how often it was asked.
	pages map[string]string
	gets  int
	// readyLine is printed when a container starts.
	readyLine string
	// startErr makes StartInstance fail.
	startErr error
	// starts counts StartInstance calls per instance.
	starts map[string]int
	// rcons records RCON commands other than "list", per instance.
	rcons map[string][]string
	// backupsDir is where the embedded agent keeps backups.
	backupsDir string
	// copiesDir is the pretend backup disk; it does not exist at first.
	copiesDir string
	// copyFree, when set, is the room left on it.
	copyFree *uint64
	// backupErr makes CreateBackup fail.
	backupErr error
	// steamTask is the pretend SteamCMD (steam_test.go).
	steamTask *fakeSteam
	// downloads records DownloadFile requests.
	// failDownload makes downloads of URLs ending in it fail.
	failDownload string
	downloads    []*agentv1.DownloadFileRequest
	// onInput, when set, answers console input; it runs with mu held.
	onInput func(id, line string)
	// memFree and memTotal are the machine's memory in MiB; stats is what
	// GetStats returns.
	memFree, memTotal uint64
	compressed        *agentv1.CompressedMemory
	stats             []*agentv1.InstanceStats
	// list is the reply to the RCON command "list".
	list      string
	rconReply string
}

func newFakeAgent(t *testing.T) *fakeAgent {
	dir, bdir, cdir := t.TempDir(), t.TempDir(), filepath.Join(t.TempDir(), "copies")
	return &fakeAgent{
		Agent:      agent.New(agent.Options{NodeID: "local", DataDir: dir, InstancesDir: dir, BackupsDir: bdir, CopiesDir: cdir, CopiesAnyDisk: true, Log: slog.New(slog.DiscardHandler)}),
		dir:        dir,
		backupsDir: bdir,
		copiesDir:  cdir,
		rcons:      map[string][]string{},
		rts:        map[string]*agentv1.InstanceRuntime{},
		specs:      map[string]*agentv1.InstanceSpec{},
		console:    map[string][]*agentv1.ConsoleLine{},
		inputs:     map[string][]string{},
		starts:     map[string]int{},
		subs:       map[string][]chan []*agentv1.ConsoleLine{},
		memFree:    60000, memTotal: 64000,
		list:      "There are 2 of a max of 20 players online: Alex, Steve",
		readyLine: `[12:00:00] [Server thread/INFO]: Done (3.210s)! For help, type "help"`,
	}
}

func (f *fakeAgent) emit(rt *agentv1.InstanceRuntime, event string) {
	for _, w := range f.watchers {
		select {
		case w <- &agentv1.WatchInstancesResponse{Runtime: rt, Event: event}:
		default:
		}
	}
}

func (f *fakeAgent) addLines(id string, ls ...*agentv1.ConsoleLine) {
	f.console[id] = append(f.console[id], ls...)
	for _, s := range f.subs[id] {
		select {
		case s <- ls:
		default:
		}
	}
}

func line(stream agentv1.ConsoleStream, text string) *agentv1.ConsoleLine {
	return &agentv1.ConsoleLine{TimeUnixMs: time.Now().UnixMilli(), Stream: stream, Text: text}
}

func (f *fakeAgent) PullImage(context.Context, *connect.Request[agentv1.PullImageRequest], *connect.ServerStream[agentv1.PullImageResponse]) error {
	return nil
}

func (f *fakeAgent) DownloadFile(_ context.Context, req *connect.Request[agentv1.DownloadFileRequest], _ *connect.ServerStream[agentv1.DownloadFileResponse]) error {
	p := filepath.Join(f.dir, req.Msg.GetInstanceId(), req.Msg.GetPath())
	f.mu.Lock()
	f.downloads = append(f.downloads, req.Msg)
	fail := f.failDownload != "" && strings.HasSuffix(req.Msg.GetUrl(), f.failDownload)
	f.mu.Unlock()
	if fail {
		return connect.NewError(connect.CodeUnavailable, errors.New("connection lost"))
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		return err
	}
	return os.WriteFile(p, []byte("jar from "+req.Msg.GetUrl()), 0o600)
}

func (f *fakeAgent) StartInstance(_ context.Context, req *connect.Request[agentv1.StartInstanceRequest]) (*connect.Response[agentv1.StartInstanceResponse], error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.startErr != nil {
		return nil, connect.NewError(connect.CodeInternal, f.startErr)
	}
	spec := req.Msg.GetSpec()
	id := spec.GetInstanceId()
	f.starts[id]++
	rt := &agentv1.InstanceRuntime{InstanceId: id, State: agentv1.ContainerState_CONTAINER_STATE_RUNNING,
		ContainerId: "c-" + id, StartedAtUnix: time.Now().Unix(), Image: spec.GetImage(), IpAddress: "127.0.0.1"}
	f.rts[id] = rt
	f.specs[id] = spec
	f.emit(rt, "start")
	if f.readyLine != "" {
		go func() {
			time.Sleep(20 * time.Millisecond)
			f.mu.Lock()
			defer f.mu.Unlock()
			f.addLines(id, line(agentv1.ConsoleStream_CONSOLE_STREAM_STDOUT, f.readyLine))
		}()
	}
	return connect.NewResponse(&agentv1.StartInstanceResponse{Runtime: rt}), nil
}

func (f *fakeAgent) exit(id string, code int32) *agentv1.InstanceRuntime {
	rt := &agentv1.InstanceRuntime{InstanceId: id, State: agentv1.ContainerState_CONTAINER_STATE_EXITED,
		ContainerId: "c-" + id, ExitCode: code, StartedAtUnix: f.rts[id].GetStartedAtUnix(), FinishedAtUnix: time.Now().Unix()}
	f.rts[id] = rt
	f.emit(rt, "die")
	return rt
}

func (f *fakeAgent) StopInstance(_ context.Context, req *connect.Request[agentv1.StopInstanceRequest]) (*connect.Response[agentv1.StopInstanceResponse], error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := req.Msg.GetInstanceId()
	f.inputs[id] = append(f.inputs[id], req.Msg.GetStopCommand())
	return connect.NewResponse(&agentv1.StopInstanceResponse{Runtime: f.exit(id, 0)}), nil
}

func (f *fakeAgent) KillInstance(_ context.Context, req *connect.Request[agentv1.KillInstanceRequest]) (*connect.Response[agentv1.KillInstanceResponse], error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.exit(req.Msg.GetInstanceId(), 137)
	return connect.NewResponse(&agentv1.KillInstanceResponse{}), nil
}

func (f *fakeAgent) RemoveInstance(_ context.Context, req *connect.Request[agentv1.RemoveInstanceRequest]) (*connect.Response[agentv1.RemoveInstanceResponse], error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.rts, req.Msg.GetInstanceId())
	if req.Msg.GetDeleteData() {
		_ = os.RemoveAll(filepath.Join(f.dir, req.Msg.GetInstanceId()))
	}
	if req.Msg.GetDeleteBackups() {
		_ = os.RemoveAll(filepath.Join(f.backupsDir, req.Msg.GetInstanceId()))
	}
	return connect.NewResponse(&agentv1.RemoveInstanceResponse{}), nil
}

func (f *fakeAgent) CopyInstanceData(_ context.Context, req *connect.Request[agentv1.CopyInstanceDataRequest]) (*connect.Response[agentv1.CopyInstanceDataResponse], error) {
	src := filepath.Join(f.dir, req.Msg.GetSourceInstanceId())
	dst := filepath.Join(f.dir, req.Msg.GetTargetInstanceId())
	if err := os.CopyFS(dst, os.DirFS(src)); err != nil {
		return nil, err
	}
	return connect.NewResponse(&agentv1.CopyInstanceDataResponse{}), nil
}

func (f *fakeAgent) ListInstances(context.Context, *connect.Request[agentv1.ListInstancesRequest]) (*connect.Response[agentv1.ListInstancesResponse], error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := &agentv1.ListInstancesResponse{}
	for _, rt := range f.rts {
		out.Instances = append(out.Instances, rt)
	}
	return connect.NewResponse(out), nil
}

func (f *fakeAgent) WatchInstances(ctx context.Context, _ *connect.Request[agentv1.WatchInstancesRequest], stream *connect.ServerStream[agentv1.WatchInstancesResponse]) error {
	ch := make(chan *agentv1.WatchInstancesResponse, 64)
	f.mu.Lock()
	f.watchers = append(f.watchers, ch)
	f.mu.Unlock()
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

func (f *fakeAgent) AttachConsole(ctx context.Context, req *connect.Request[agentv1.AttachConsoleRequest], stream *connect.ServerStream[agentv1.AttachConsoleResponse]) error {
	id := req.Msg.GetInstanceId()
	ch := make(chan []*agentv1.ConsoleLine, 64)
	f.mu.Lock()
	hist := append([]*agentv1.ConsoleLine(nil), f.console[id]...)
	f.subs[id] = append(f.subs[id], ch)
	f.mu.Unlock()
	if err := stream.Send(&agentv1.AttachConsoleResponse{Lines: hist}); err != nil {
		return err
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case ls := <-ch:
			if err := stream.Send(&agentv1.AttachConsoleResponse{Lines: ls}); err != nil {
				return err
			}
		}
	}
}

func (f *fakeAgent) AppendConsole(_ context.Context, req *connect.Request[agentv1.AppendConsoleRequest]) (*connect.Response[agentv1.AppendConsoleResponse], error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.addLines(req.Msg.GetInstanceId(), req.Msg.GetLines()...)
	return connect.NewResponse(&agentv1.AppendConsoleResponse{}), nil
}

func (f *fakeAgent) SendInput(_ context.Context, req *connect.Request[agentv1.SendInputRequest]) (*connect.Response[agentv1.SendInputResponse], error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.inputs[req.Msg.GetInstanceId()] = append(f.inputs[req.Msg.GetInstanceId()], req.Msg.GetLine())
	if f.onInput != nil {
		f.onInput(req.Msg.GetInstanceId(), req.Msg.GetLine())
	}
	return connect.NewResponse(&agentv1.SendInputResponse{}), nil
}

func (f *fakeAgent) RconCommand(_ context.Context, req *connect.Request[agentv1.RconCommandRequest]) (*connect.Response[agentv1.RconCommandResponse], error) {
	if req.Msg.GetCommand() == "list" {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.list == "" {
			return nil, connect.NewError(connect.CodeUnavailable, errors.New("no reply"))
		}
		return connect.NewResponse(&agentv1.RconCommandResponse{Output: f.list}), nil
	}
	f.mu.Lock()
	f.rcons[req.Msg.GetInstanceId()] = append(f.rcons[req.Msg.GetInstanceId()], req.Msg.GetCommand())
	reply := f.rconReply
	f.mu.Unlock()
	return connect.NewResponse(&agentv1.RconCommandResponse{Output: reply}), nil
}

func (f *fakeAgent) CreateBackup(ctx context.Context, req *connect.Request[agentv1.CreateBackupRequest]) (*connect.Response[agentv1.CreateBackupResponse], error) {
	f.mu.Lock()
	err := f.backupErr
	f.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return f.Agent.CreateBackup(ctx, req)
}

func (f *fakeAgent) GetStats(context.Context, *connect.Request[agentv1.GetStatsRequest]) (*connect.Response[agentv1.GetStatsResponse], error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return connect.NewResponse(&agentv1.GetStatsResponse{Stats: f.stats}), nil
}

func (f *fakeAgent) GetHostInfo(context.Context, *connect.Request[agentv1.GetHostInfoRequest]) (*connect.Response[agentv1.GetHostInfoResponse], error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var all, steal uint64
	if f.ticks != nil {
		all, steal = f.ticks()
	}
	return connect.NewResponse(&agentv1.GetHostInfoResponse{Host: &agentv1.HostInfo{
		CompressedMemory: f.compressed, MemoryTotalBytes: f.memTotal << 20, MemoryAvailableBytes: f.memFree << 20, DataDiskFreeBytes: f.diskFree, CpuTicks: all, CpuStealTicks: steal,
	}}), nil
}

func (f *fakeAgent) file(id, p string) string {
	b, _ := os.ReadFile(filepath.Join(f.dir, id, p))
	return string(b)
}

type harness struct {
	m     *Manager
	agent *fakeAgent
	store *store.Store
}

func newHarness(t *testing.T, opts ...func(*Deps)) *harness {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	d, err := db.Open(ctx, filepath.Join(t.TempDir(), "t.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	st := store.New(d)
	fa := newFakeAgent(t)
	link := agentlink.InProcess(fa)
	t.Cleanup(func() { _ = link.Close(context.Background()) })
	// Cleanups run last-first: stop the manager before closing the link.
	t.Cleanup(cancel)
	reg, err := templates.Load(builtin.FS(), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	key := make([]byte, 32)
	box, err := secrets.New(key)
	if err != nil {
		t.Fatal(err)
	}
	deps := Deps{Store: st, Agent: link.Agent, Templates: reg, Box: box, Minecraft: fakeMojang(t), PhotoDir: filepath.Join(t.TempDir(), "photos"), Log: slog.New(slog.DiscardHandler)}
	for _, o := range opts {
		o(&deps)
	}
	m := New(deps)
	go m.Run(ctx)
	eventually(t, "manager running", func() bool { return m.bg() == ctx })
	return &harness{m: m, agent: fa, store: st}
}

func fakeMojang(t *testing.T) *minecraft.Resolver {
	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/manifest", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"latest":{"release":"1.21.4"},"versions":[{"id":"1.21.4","type":"release","url":"%s/1.21.4.json"}]}`, srv.URL)
	})
	mux.HandleFunc("/1.21.4.json", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"downloads":{"server":{"url":"https://example.invalid/server.jar","sha1":"abc"}},"javaVersion":{"majorVersion":21}}`)
	})
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return &minecraft.Resolver{Client: srv.Client(), EP: minecraft.Endpoints{MojangManifest: srv.URL + "/manifest"}}
}

// eventually waits for cond.
func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (h *harness) state(t *testing.T, id string) Status {
	t.Helper()
	in, err := h.m.Get(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return h.m.Status(in)
}

func (h *harness) waitState(t *testing.T, id string, want State) {
	t.Helper()
	eventually(t, "state "+string(want), func() bool { return h.state(t, id).State == want })
}

func (h *harness) create(t *testing.T, ports map[string]int) store.Instance {
	t.Helper()
	in, err := h.m.Create(context.Background(), CreateInput{
		Name: "Survival", TemplateID: "minecraft-java", AcceptEULA: true, By: "admin", Ports: ports,
		Settings: map[string]any{"flavor": "vanilla", "memory": 2048, "motd": "Hello there", "max_players": 12},
	})
	if err != nil {
		t.Fatal(err)
	}
	h.waitState(t, in.ID, StateStopped)
	in, _ = h.m.Get(context.Background(), in.ID)
	return in
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	return l.Addr().(*net.TCPAddr).Port
}

func TestCreateInstallStartStop(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	game := freePort(t)
	in := h.create(t, map[string]int{"game": game})

	if in.Install["version"] != "1.21.4" || in.Install["java"] != "21" || in.Install["launch"] != "-jar server.jar" {
		t.Fatalf("install result: %v", in.Install)
	}
	if got := h.agent.file(in.ID, "server.jar"); !strings.Contains(got, "example.invalid") {
		t.Fatalf("server.jar not downloaded: %q", got)
	}
	if got := h.agent.file(in.ID, "eula.txt"); !strings.Contains(got, "eula=true") || !strings.Contains(got, "admin") {
		t.Fatalf("eula.txt: %q", got)
	}
	props := h.agent.file(in.ID, "server.properties")
	for _, want := range []string{"motd=Hello there", "max-players=12", fmt.Sprintf("server-port=%d", game), "enable-rcon=true", "rcon.port=25575", "rcon.password="} {
		if !strings.Contains(props, want) {
			t.Errorf("server.properties lacks %q:\n%s", want, props)
		}
	}

	if err := h.m.Start(ctx, in.ID); err != nil {
		t.Fatal(err)
	}
	h.waitState(t, in.ID, StateRunning)
	h.agent.mu.Lock()
	spec := h.agent.specs[in.ID]
	h.agent.mu.Unlock()
	if spec.GetImage() != "eclipse-temurin:21-jre" {
		t.Errorf("image: %s", spec.GetImage())
	}
	cmd := strings.Join(spec.GetCommand(), " ")
	if !strings.HasPrefix(cmd, "java -Xms2048M -Xmx2048M") || !strings.HasSuffix(cmd, "-jar server.jar nogui") {
		t.Errorf("command: %s", cmd)
	}
	if want := int64(2048+512+512) << 20; spec.GetMemoryBytes() != want {
		t.Errorf("memory: %d, want %d", spec.GetMemoryBytes(), want)
	}
	for _, p := range spec.GetPorts() {
		switch p.GetName() {
		case "game":
			if p.GetHostPort() != uint32(game) || p.GetContainerPort() != uint32(game) {
				t.Errorf("game port: %v", p)
			}
		case "rcon":
			if p.GetHostPort() != 0 {
				t.Errorf("RCON must not be published: %v", p)
			}
		}
	}

	// Players are read over RCON once the server is ready.
	eventually(t, "players", func() bool { return h.m.Players(in.ID) != nil })
	if p := h.m.Players(in.ID); p.Online != 2 || p.Max != 20 || len(p.Names) != 2 || p.Names[1] != "Steve" {
		t.Fatalf("players: %+v", p)
	}

	if err := h.m.SendCommand(ctx, in.ID, "say hi"); err != nil {
		t.Fatal(err)
	}
	if err := h.m.Start(ctx, in.ID); !errors.Is(err, ErrState) {
		t.Fatalf("second start: %v", err)
	}
	if err := h.m.Delete(ctx, in.ID); !errors.Is(err, ErrState) {
		t.Fatalf("delete while running: %v", err)
	}

	if err := h.m.Stop(ctx, in.ID); err != nil {
		t.Fatal(err)
	}
	h.waitState(t, in.ID, StateStopped)
	h.agent.mu.Lock()
	inputs := h.agent.inputs[in.ID]
	h.agent.mu.Unlock()
	if len(inputs) != 2 || inputs[0] != "say hi" || inputs[1] != "stop" {
		t.Fatalf("inputs: %v", inputs)
	}
	if err := h.m.Delete(ctx, in.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(h.agent.dir, in.ID)); !os.IsNotExist(err) {
		t.Fatal("data directory not removed")
	}
}

func TestCrashIsReported(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	in := h.create(t, map[string]int{"game": freePort(t)})
	if err := h.m.Start(ctx, in.ID); err != nil {
		t.Fatal(err)
	}
	h.waitState(t, in.ID, StateRunning)
	h.agent.mu.Lock()
	h.agent.exit(in.ID, 1)
	h.agent.mu.Unlock()
	h.waitState(t, in.ID, StateCrashed)
	st := h.state(t, in.ID)
	if st.ExitCode == nil || *st.ExitCode != 1 || !strings.Contains(st.Message, "exit code 1") {
		t.Fatalf("crash status: %+v", st)
	}
	// Kill clears the wish to run, so it shows as stopped.
	if err := h.m.Kill(ctx, in.ID); err != nil {
		t.Fatal(err)
	}
	h.waitState(t, in.ID, StateStopped)
}

func TestStartFailureIsShown(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	in := h.create(t, map[string]int{"game": freePort(t)})
	h.agent.mu.Lock()
	h.agent.startErr = errors.New("image not found")
	h.agent.mu.Unlock()
	if err := h.m.Start(ctx, in.ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, "start error", func() bool { return strings.Contains(h.state(t, in.ID).Message, "image not found") })
	if st := h.state(t, in.ID); st.State != StateStopped {
		t.Fatalf("state after failed start: %s", st.State)
	}
}

func TestPortAllocation(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	game := freePort(t)
	a := h.create(t, map[string]int{"game": game})

	// Asking for a port another instance has fails with details.
	_, err := h.m.Create(ctx, CreateInput{Name: "B", TemplateID: "minecraft-java", AcceptEULA: true, Ports: map[string]int{"game": game}})
	var pc *PortConflictError
	if !errors.As(err, &pc) || pc.Conflicts[0].UsedBy != a.ID || !errors.Is(err, ErrPortConflict) {
		t.Fatalf("want a port conflict with %s, got %v", a.ID, err)
	}

	// A port something else on the host listens on is refused too.
	l, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	busy := l.Addr().(*net.TCPAddr).Port
	_, err = h.m.Create(ctx, CreateInput{Name: "C", TemplateID: "minecraft-java", AcceptEULA: true, Ports: map[string]int{"game": busy}})
	if !errors.As(err, &pc) || pc.Conflicts[0].UsedBy != "" {
		t.Fatalf("want a host port conflict, got %v", err)
	}

	// Automatic allocation skips taken ports. The template default may be
	// in use on this machine, so only check it differs from a's port.
	b, err := h.m.Create(ctx, CreateInput{Name: "D", TemplateID: "minecraft-java", AcceptEULA: true})
	if err != nil {
		t.Fatal(err)
	}
	if b.Ports[0].Port == a.Ports[0].Port {
		t.Fatalf("automatic port reused %d", a.Ports[0].Port)
	}

	// Ports below 1024 are refused.
	if _, err := h.m.SetPorts(ctx, a.ID, map[string]int{"game": 80}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("low port: %v", err)
	}
	if _, err := h.m.SetPorts(ctx, a.ID, map[string]int{"game": b.Ports[0].Port}); !errors.Is(err, ErrPortConflict) {
		t.Fatalf("taken port: %v", err)
	}
}

// ARK: Survival Evolved always uses the port after its game port too, so
// the panel has to find two free ones in a row and move them together.
func TestPortsThatFollow(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	tpl, ok := h.m.d.Templates.Get("ark-survival-evolved")
	if !ok {
		t.Fatal("template missing")
	}
	get := func(ps []store.Port, name string) int {
		for _, p := range ps {
			if p.Name == name {
				return p.Port
			}
		}
		t.Fatalf("no port %s in %v", name, ps)
		return 0
	}
	base := 41000
	first, err := h.m.allocatePorts(ctx, tpl, map[string]int{"game": base, "query": base + 100})
	if err != nil {
		t.Fatal(err)
	}
	if get(first, "peer") != base+1 {
		t.Fatalf("ports: %v", first)
	}
	in := h.create(t, map[string]int{"game": freePort(t)})
	if err := h.store.SetPorts(ctx, in.ID, first); err != nil {
		t.Fatal(err)
	}

	// The port before a taken one is no use: the second would clash.
	var pc *PortConflictError
	_, err = h.m.allocatePorts(ctx, tpl, map[string]int{"game": base - 1, "query": base + 101})
	if !errors.As(err, &pc) || pc.Conflicts[0].Name != "game" || pc.Conflicts[0].Port != base || pc.Conflicts[0].UsedBy != in.ID {
		t.Fatalf("clash of the second port: %v", err)
	}
	moved := *tpl
	moved.Ports = slices.Clone(tpl.Ports)
	moved.Ports[0].Default = base - 1
	next, err := h.m.allocatePorts(ctx, &moved, map[string]int{"query": base + 101})
	if err != nil {
		t.Fatal(err)
	}
	if g, p := get(next, "game"), get(next, "peer"); g != base+2 || p != base+3 {
		t.Fatalf("want %d and %d, got %d and %d", base+2, base+3, g, p)
	}
	if _, err := h.m.allocatePorts(ctx, tpl, map[string]int{"peer": base + 50}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("choosing the second port: %v", err)
	}
}

func TestEULARequired(t *testing.T) {
	h := newHarness(t)
	_, err := h.m.Create(context.Background(), CreateInput{Name: "x", TemplateID: "minecraft-java"})
	if !errors.Is(err, ErrEULARequired) {
		t.Fatalf("want ErrEULARequired, got %v", err)
	}
}

func TestSettingsRoundTrip(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	in := h.create(t, map[string]int{"game": freePort(t)})

	// An edit made in the file shows up in the form.
	p := filepath.Join(h.agent.dir, in.ID, "server.properties")
	b, _ := os.ReadFile(p)
	b = []byte(strings.Replace(string(b), "difficulty=easy", "difficulty=hard", 1) + "# my comment\ncustom-key=kept\n")
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	view, err := h.m.Settings(ctx, in.ID)
	if err != nil {
		t.Fatal(err)
	}
	if view.Values["difficulty"] != "hard" || view.Values["max_players"] != int64(12) {
		t.Fatalf("settings: %v", view.Values)
	}

	res, err := h.m.SaveSettings(ctx, in.ID, map[string]any{"pvp": false, "version": "1.20.1"})
	if err != nil {
		t.Fatal(err)
	}
	if !res.UpdateRequired || res.RestartRequired {
		t.Fatalf("result: %+v", res)
	}
	props := h.agent.file(in.ID, "server.properties")
	for _, want := range []string{"pvp=false", "difficulty=hard", "# my comment", "custom-key=kept"} {
		if !strings.Contains(props, want) {
			t.Errorf("server.properties lacks %q:\n%s", want, props)
		}
	}
	if _, err := h.m.SaveSettings(ctx, in.ID, map[string]any{"max_players": 0}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid value: %v", err)
	}
	if _, err := h.m.SaveSettings(ctx, in.ID, map[string]any{"nope": 1}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unknown key: %v", err)
	}
}

func TestCloneGetsOwnPortsAndSecrets(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	src := h.create(t, map[string]int{"game": freePort(t)})
	c, err := h.m.Clone(ctx, src.ID, "", "admin")
	if err != nil {
		t.Fatal(err)
	}
	if c.Name != "Survival (copy)" || c.InstallState != store.InstallInstalled || c.Ports[0].Port == src.Ports[0].Port {
		t.Fatalf("clone: %+v", c)
	}
	sp := h.agent.file(src.ID, "server.properties")
	cp := h.agent.file(c.ID, "server.properties")
	if !strings.Contains(cp, fmt.Sprintf("server-port=%d", c.Ports[0].Port)) || !strings.Contains(cp, "motd=Hello there") {
		t.Fatalf("clone config:\n%s", cp)
	}
	pw := func(s string) string {
		for _, l := range strings.Split(s, "\n") {
			if strings.HasPrefix(l, "rcon.password=") {
				return l
			}
		}
		return ""
	}
	if pw(sp) == "" || pw(sp) == pw(cp) {
		t.Fatal("the clone must get its own RCON password")
	}
}

func TestTextFiles(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	in := h.create(t, map[string]int{"game": freePort(t)})
	f, err := h.m.ReadText(ctx, in.ID, "eula.txt")
	if err != nil {
		t.Fatal(err)
	}
	h2, err := h.m.WriteText(ctx, in.ID, "eula.txt", f.Content+"# edited\n", f.Hash)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.m.WriteText(ctx, in.ID, "eula.txt", "x", f.Hash); !errors.Is(err, ErrFileChanged) {
		t.Fatalf("stale save: %v", err)
	}
	if _, err := h.m.WriteText(ctx, in.ID, "eula.txt", "eula=true\n", h2); err != nil {
		t.Fatal(err)
	}
	if _, err := h.m.ReadText(ctx, in.ID, "server.jar"); err != nil {
		// The fake jar is text; a real one is binary.
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(h.agent.dir, in.ID, "bin.dat"), []byte{0, 1, 2}, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := h.m.ReadText(ctx, in.ID, "bin.dat"); !errors.Is(err, ErrNotText) {
		t.Fatalf("binary: %v", err)
	}
	if _, err := h.m.ReadText(ctx, in.ID, "../etc/passwd"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("escape: %v", err)
	}
	if _, err := h.m.ReadText(ctx, in.ID, "missing.txt"); !errors.Is(err, ErrFileMissing) {
		t.Fatalf("missing: %v", err)
	}
}

func TestParsePlayers(t *testing.T) {
	reg, err := templates.Load(builtin.FS(), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	tpl, _ := reg.Get("minecraft-java")
	re := compiled(tpl.Players.Pattern)
	for _, tc := range []struct {
		out         string
		online, max int
		names       []string
	}{
		{"There are 0 of a max of 20 players online:", 0, 20, nil},
		{"There are 3 of a max of 20 players online: a, b, c", 3, 20, []string{"a", "b", "c"}},
		// Before 1.13 the names follow on the next line.
		{"There are 1/10 players online:\nSteve", 1, 10, []string{"Steve"}},
	} {
		p, ok := parsePlayers(re, tc.out)
		if !ok {
			t.Errorf("%q did not parse", tc.out)
			continue
		}
		if p.Online != tc.online || p.Max != tc.max || strings.Join(p.Names, ",") != strings.Join(tc.names, ",") {
			t.Errorf("%q: got %+v", tc.out, p)
		}
	}
	if _, ok := parsePlayers(re, "Unknown command"); ok {
		t.Error("unrelated output must not parse")
	}
}
