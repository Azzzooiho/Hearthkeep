// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/azzzooiho/hearthkeep/internal/agent/gclog"

	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/events"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"

	"github.com/azzzooiho/hearthkeep/images"
	"github.com/azzzooiho/hearthkeep/internal/agent/console"
	"github.com/azzzooiho/hearthkeep/internal/agent/dockerx"
	"github.com/azzzooiho/hearthkeep/internal/agent/hostinfo"
	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
	"github.com/azzzooiho/hearthkeep/internal/helper"
)

// Container defaults. Templates can lower or raise memory and CPU; the
// rest is fixed hardening.
const (
	defaultPidsLimit = 4096
	consoleLines     = 2000
	dataMount        = "/data"
	// LabelTask marks one-off task containers (installers).
	LabelTask = "io.hearthkeep.task"
)

var idPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

// ValidID reports whether s can be an instance ID. IDs become container,
// network and directory names, so they are strict.
func ValidID(s string) bool { return idPattern.MatchString(s) }

func containerName(id string) string { return "hearthkeep-" + id }
func networkName(id string) string   { return "hearthkeep-" + id }

// ErrNotFound means the instance has no container.
var ErrNotFound = errors.New("instance has no container")

// ErrRunning means the instance is already running.
var ErrRunning = errors.New("instance is already running")

// ErrRunAsRoot means the panel runs as root, so game containers would too.
var ErrRunAsRoot = errors.New("the panel is running as root, so game servers would run as root too; " +
	"run hearthkeep as its service user (the systemd unit does this)")

type instance struct {
	id      string
	console *console.Buffer

	// op serialises start, stop and remove of one instance.
	op sync.Mutex

	mu          sync.Mutex
	attach      *client.HijackedResponse
	statsCancel context.CancelFunc
	stats       *agentv1.InstanceStats

	// java adds up what Java says about its memory.
	java gclog.Tracker
}

// Runtime runs instances as Docker containers.
type Runtime struct {
	api          *client.Client
	instancesDir string
	// steamDir holds one folder per Steam login (see TaskSpec.SteamProfile);
	// empty disables Steam profiles.
	steamDir string
	// clusterDir holds one folder per cluster (see InstanceSpec.cluster).
	clusterDir string
	nodeID     string
	runAs      string
	// hostPath: see Options.HostPath.
	hostPath func(ctx context.Context, path string) (string, error)
	isRoot   bool
	// compressedSize is how much compressed memory the machine has.
	compressedSize func() uint64
	log            *slog.Logger

	// tunnelMu serialises changes of a tunnel's program.
	tunnelMu sync.Mutex

	mu       sync.Mutex
	insts    map[string]*instance
	watchers map[chan *agentv1.WatchInstancesResponse]struct{}
	// tasks are running tasks that take input, by instance.
	tasks map[string]*taskIO
}

// NewRuntime creates a runtime. Containers run as the panel's own user so
// that the panel, SFTP and backups own every file without root.
func NewRuntime(api *client.Client, instancesDir, nodeID string, log *slog.Logger) *Runtime {
	uid, gid := os.Getuid(), os.Getgid()
	return &Runtime{
		api:            api,
		instancesDir:   instancesDir,
		nodeID:         nodeID,
		runAs:          fmt.Sprintf("%d:%d", uid, gid),
		isRoot:         uid == 0,
		compressedSize: func() uint64 { return hostinfo.CompressedMemory().Size },
		log:            log,
		insts:          map[string]*instance{},
		tasks:          map[string]*taskIO{},
		watchers:       map[chan *agentv1.WatchInstancesResponse]struct{}{},
	}
}

func (rt *Runtime) get(id string) *instance {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	in, ok := rt.insts[id]
	if !ok {
		in = &instance{id: id, console: console.NewBuffer(consoleLines)}
		rt.insts[id] = in
	}
	return in
}

// DataDir returns an instance's data directory.
func (rt *Runtime) DataDir(id string) (string, error) {
	if !ValidID(id) {
		return "", fmt.Errorf("invalid instance id %q", id)
	}
	return filepath.Join(rt.instancesDir, id), nil
}

// Prepare creates the data directory.
func (rt *Runtime) Prepare(id string) (string, error) {
	dir, err := rt.DataDir(id)
	if err != nil {
		return "", err
	}
	return dir, os.MkdirAll(dir, 0o750)
}

func labels(id string, extra map[string]string) map[string]string {
	m := map[string]string{
		dockerx.LabelManaged:  "true",
		dockerx.LabelInstance: id,
	}
	for k, v := range extra {
		m[k] = v
	}
	return m
}

// Run adopts existing containers and follows Docker events until ctx ends.
func (rt *Runtime) Run(ctx context.Context) {
	if err := rt.adopt(ctx); err != nil {
		rt.log.Warn("could not adopt running instances", "err", err)
	}
	backoff := time.Second
	for ctx.Err() == nil {
		start := time.Now()
		err := rt.followEvents(ctx)
		if ctx.Err() != nil {
			return
		}
		if time.Since(start) > time.Minute {
			backoff = time.Second
		}
		rt.log.Warn("Docker event stream ended; reconnecting", "err", err, "in", backoff)
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, 30*time.Second)
		// Events may have been missed: re-sync attachments.
		_ = rt.adopt(ctx)
	}
}

func (rt *Runtime) managedFilter() client.Filters {
	return client.Filters{}.Add("label", dockerx.LabelManaged+"=true").Add("label", dockerx.LabelInstance)
}

// adopt attaches to containers that run without us, for example after the
// panel restarted. Game servers keep running across panel restarts.
func (rt *Runtime) adopt(ctx context.Context) error {
	res, err := rt.api.ContainerList(ctx, client.ContainerListOptions{All: true, Filters: rt.managedFilter()})
	if err != nil {
		return err
	}
	for _, c := range res.Items {
		if c.Labels[LabelTask] != "" {
			continue
		}
		id := c.Labels[dockerx.LabelInstance]
		if !ValidID(id) {
			continue
		}
		in := rt.get(id)
		in.mu.Lock()
		attached := in.attach != nil
		in.mu.Unlock()
		if attached {
			continue
		}
		if len(in.console.Recent(1)) == 0 {
			rt.seedConsole(ctx, in, c.ID)
		}
		if c.State == container.StateRunning {
			if err := rt.attach(ctx, in, c.ID); err != nil {
				rt.log.Warn("attach failed", "instance", id, "err", err)
			}
			rt.startStats(in, c.ID)
		}
	}
	return nil
}

// seedConsole loads the last lines of a container's log into the console.
func (rt *Runtime) seedConsole(ctx context.Context, in *instance, cid string) {
	rc, err := rt.api.ContainerLogs(ctx, cid, client.ContainerLogsOptions{ShowStdout: true, ShowStderr: true, Tail: "500"})
	if err != nil {
		return
	}
	defer func() { _ = rc.Close() }()
	out, errw := console.NewWriter(in.console, console.Stdout), console.NewWriter(in.console, console.Stderr)
	out.TakeLines(func(l string) bool { _, _, ours := gclog.Parse(l); return ours })
	_, _ = stdcopy.StdCopy(out, errw, rc)
	out.Flush()
	errw.Flush()
}

// attach connects to the container's standard streams. Output goes to the
// console buffer; the connection is kept for input.
func (rt *Runtime) attach(ctx context.Context, in *instance, cid string) error {
	res, err := rt.api.ContainerAttach(ctx, cid, client.ContainerAttachOptions{Stream: true, Stdin: true, Stdout: true, Stderr: true})
	if err != nil {
		return err
	}
	hj := res.HijackedResponse
	in.mu.Lock()
	if in.attach != nil {
		in.attach.Close()
	}
	in.attach = &hj
	in.mu.Unlock()
	go func() {
		out, errw := console.NewWriter(in.console, console.Stdout), console.NewWriter(in.console, console.Stderr)
		out.TakeLines(in.java.Line)
		_, _ = stdcopy.StdCopy(out, errw, hj.Reader)
		out.Flush()
		errw.Flush()
		in.mu.Lock()
		if in.attach == &hj {
			in.attach = nil
		}
		in.mu.Unlock()
		hj.Close()
	}()
	return nil
}

func (rt *Runtime) inspect(ctx context.Context, id string) (container.InspectResponse, error) {
	res, err := rt.api.ContainerInspect(ctx, containerName(id), client.ContainerInspectOptions{})
	if err != nil {
		if isNotFound(err) {
			return container.InspectResponse{}, ErrNotFound
		}
		return container.InspectResponse{}, err
	}
	return res.Container, nil
}

func isNotFound(err error) bool {
	return err != nil && (strings.Contains(err.Error(), "No such") || strings.Contains(strings.ToLower(err.Error()), "not found"))
}

func parseTime(s string) int64 {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil || t.Year() < 2000 {
		return 0
	}
	return t.Unix()
}

func toRuntime(id string, c container.InspectResponse) *agentv1.InstanceRuntime {
	r := &agentv1.InstanceRuntime{InstanceId: id, ContainerId: c.ID, State: agentv1.ContainerState_CONTAINER_STATE_OTHER}
	if c.Config != nil {
		r.Image = c.Config.Image
	}
	if s := c.State; s != nil {
		switch s.Status {
		case container.StateCreated:
			r.State = agentv1.ContainerState_CONTAINER_STATE_CREATED
		case container.StateRunning:
			r.State = agentv1.ContainerState_CONTAINER_STATE_RUNNING
		case container.StateExited, container.StateDead:
			r.State = agentv1.ContainerState_CONTAINER_STATE_EXITED
		}
		r.StartedAtUnix = parseTime(s.StartedAt)
		r.FinishedAtUnix = parseTime(s.FinishedAt)
		r.ExitCode = int32(s.ExitCode) //nolint:gosec // exit codes are small
		r.OomKilled = s.OOMKilled
	}
	if c.HostConfig != nil && c.HostConfig.NetworkMode.IsHost() {
		r.IpAddress = "127.0.0.1"
	} else if c.NetworkSettings != nil {
		if ep := c.NetworkSettings.Networks[networkName(id)]; ep != nil && ep.IPAddress.IsValid() {
			r.IpAddress = ep.IPAddress.String()
		}
	}
	return r
}

// Status returns an instance's container state.
func (rt *Runtime) Status(ctx context.Context, id string) (*agentv1.InstanceRuntime, error) {
	c, err := rt.inspect(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return &agentv1.InstanceRuntime{InstanceId: id, State: agentv1.ContainerState_CONTAINER_STATE_ABSENT}, nil
	}
	if err != nil {
		return nil, err
	}
	return toRuntime(id, c), nil
}

// Image returns the image an instance's container was made from and, for one
// that was fetched, its digest.
func (rt *Runtime) Image(ctx context.Context, id string) (image, digest string, err error) {
	c, err := rt.inspect(ctx, id)
	if err != nil {
		return "", "", err
	}
	if c.Config != nil {
		image = c.Config.Image
	}
	res, err := rt.api.ImageInspect(ctx, c.Image)
	if err != nil {
		return image, "", err
	}
	if len(res.RepoDigests) > 0 {
		_, digest, _ = strings.Cut(res.RepoDigests[0], "@")
	}
	return image, digest, nil
}

// List returns the state of every instance container.
func (rt *Runtime) List(ctx context.Context) ([]*agentv1.InstanceRuntime, error) {
	res, err := rt.api.ContainerList(ctx, client.ContainerListOptions{All: true, Filters: rt.managedFilter()})
	if err != nil {
		return nil, err
	}
	var out []*agentv1.InstanceRuntime
	for _, c := range res.Items {
		id := c.Labels[dockerx.LabelInstance]
		if c.Labels[LabelTask] != "" || !ValidID(id) {
			continue
		}
		r, err := rt.Status(ctx, id)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}

// HasImage reports whether an image is present on the node.
func (rt *Runtime) HasImage(ctx context.Context, image string) bool {
	_, err := rt.api.ImageInspect(ctx, image)
	return err == nil
}

func (rt *Runtime) ensureImage(ctx context.Context, image string) error {
	if rt.HasImage(ctx, image) {
		return nil
	}
	if img, ok := images.ForRef(image); ok {
		return rt.Build(ctx, img, nil)
	}
	return rt.Pull(ctx, image, nil)
}

// Build builds one of Hearthkeep's own images (see package images),
// reporting each line of build output.
func (rt *Runtime) Build(ctx context.Context, img images.Image, progress func(line string)) error {
	resp, err := rt.api.ImageBuild(ctx, bytes.NewReader(img.Context), client.ImageBuildOptions{
		Tags:        []string{img.Ref},
		Remove:      true,
		ForceRemove: true,
		PullParent:  true,
		Labels:      map[string]string{"hearthkeep.image": img.Name},
	})
	if err != nil {
		return fmt.Errorf("build %s: %w", img.Ref, err)
	}
	defer func() { _ = resp.Body.Close() }()
	dec := json.NewDecoder(resp.Body)
	for {
		var msg struct {
			Stream      string `json:"stream"`
			Status      string `json:"status"`
			Error       string `json:"error"`
			ErrorDetail struct {
				Message string `json:"message"`
			} `json:"errorDetail"`
		}
		if err := dec.Decode(&msg); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return fmt.Errorf("build %s: %w", img.Ref, err)
		}
		if e := cmp.Or(msg.ErrorDetail.Message, msg.Error); e != "" {
			return fmt.Errorf("build %s: %s", img.Ref, strings.TrimSpace(e))
		}
		if progress != nil {
			for l := range strings.SplitSeq(strings.TrimRight(msg.Stream, "\n"), "\n") {
				if l = strings.TrimSpace(l); l != "" {
					progress(l)
				}
			}
		}
	}
	if !rt.HasImage(ctx, img.Ref) {
		return fmt.Errorf("build %s: the image was not created", img.Ref)
	}
	return nil
}

// Pull pulls an image, reporting progress.
func (rt *Runtime) Pull(ctx context.Context, image string, progress func(status string, cur, total uint64)) error {
	resp, err := rt.api.ImagePull(ctx, image, client.ImagePullOptions{})
	if err != nil {
		return fmt.Errorf("pull %s: %w", image, err)
	}
	defer func() { _ = resp.Close() }()
	type layer struct{ cur, total int64 }
	layers := map[string]*layer{}
	last := time.Time{}
	for msg, err := range resp.JSONMessages(ctx) {
		if err != nil {
			return fmt.Errorf("pull %s: %w", image, err)
		}
		if msg.Error != nil {
			return fmt.Errorf("pull %s: %s", image, msg.Error.Message)
		}
		if msg.ID != "" && msg.Progress != nil && msg.Progress.Total > 0 {
			l := layers[msg.ID]
			if l == nil {
				l = &layer{}
				layers[msg.ID] = l
			}
			if strings.HasPrefix(msg.Status, "Downloading") {
				l.cur, l.total = msg.Progress.Current, msg.Progress.Total
			}
		}
		if strings.HasPrefix(msg.Status, "Download complete") || strings.HasPrefix(msg.Status, "Pull complete") {
			if l := layers[msg.ID]; l != nil {
				l.cur = l.total
			}
		}
		if progress != nil && time.Since(last) > 250*time.Millisecond {
			last = time.Now()
			var cur, total int64
			for _, l := range layers {
				cur += l.cur
				total += l.total
			}
			progress(msg.Status, uint64(max(cur, 0)), uint64(max(total, 0))) //nolint:gosec // non-negative
		}
	}
	if progress != nil {
		progress("Pulled "+image, 0, 0)
	}
	return nil
}

// bridgeName is Docker's option for the name of a network's interface.
const bridgeName = "com.docker.network.bridge.name"

// Networks lists the game servers' networks with their interfaces.
func (rt *Runtime) Networks(ctx context.Context) ([]*agentv1.GameNetwork, error) {
	res, err := rt.api.NetworkList(ctx, client.NetworkListOptions{Filters: rt.managedFilter()})
	if err != nil {
		return nil, err
	}
	var out []*agentv1.GameNetwork
	for _, n := range res.Items {
		id := n.Labels[dockerx.LabelInstance]
		if !ValidID(id) || n.Driver != "bridge" {
			continue
		}
		name := n.Options[bridgeName]
		if name == "" && len(n.ID) >= 12 {
			name = "br-" + n.ID[:12] // Docker's own choice
		}
		out = append(out, &agentv1.GameNetwork{InstanceId: id, Interface: name})
	}
	return out, nil
}

func (rt *Runtime) ensureNetwork(ctx context.Context, id string) error {
	name := networkName(id)
	if n, err := rt.api.NetworkInspect(ctx, name, client.NetworkInspectOptions{}); err == nil {
		if n.Network.Options[bridgeName] != "" || len(n.Network.Containers) > 0 {
			return nil
		}
		// From before 3.0. Nothing uses it now, so it can get a name the
		// firewall knows.
		if _, err := rt.api.NetworkRemove(ctx, name, client.NetworkRemoveOptions{}); err != nil {
			return nil //nolint:nilerr // the old one works as well; the firewall is told about it
		}
	}
	_, err := rt.api.NetworkCreate(ctx, name, client.NetworkCreateOptions{
		Driver:  "bridge",
		Labels:  labels(id, nil),
		Options: map[string]string{bridgeName: helper.GameBridge + id},
	})
	if err != nil && !strings.Contains(err.Error(), "already exists") {
		return fmt.Errorf("create network: %w", err)
	}
	return nil
}

func protoName(p agentv1.Protocol) string {
	if p == agentv1.Protocol_PROTOCOL_UDP {
		return "udp"
	}
	return "tcp"
}

// bind gives a folder of the panel to a container.
func (rt *Runtime) bind(ctx context.Context, dir, target string) (mount.Mount, error) {
	if rt.hostPath != nil {
		var err error
		if dir, err = rt.hostPath(ctx, dir); err != nil {
			return mount.Mount{}, err
		}
	}
	return mount.Mount{Type: mount.TypeBind, Source: dir, Target: target}, nil
}

// hardenedHost is the host configuration shared by game and task
// containers: no capabilities, no privilege escalation, read-only root
// file system, the data directory as the only writable mount.
func (rt *Runtime) hardenedHost(id string, data mount.Mount, memory, nanoCPUs, pids int64) *container.HostConfig {
	if pids <= 0 {
		pids = defaultPidsLimit
	}
	init := true
	hc := &container.HostConfig{
		Mounts: []mount.Mount{data},
		Resources: container.Resources{
			Memory:    memory,
			NanoCPUs:  nanoCPUs,
			PidsLimit: &pids,
		},
		CapDrop:        []string{"ALL"},
		SecurityOpt:    []string{"no-new-privileges:true"},
		ReadonlyRootfs: true,
		// Java and other runtimes unpack native libraries into /tmp and
		// load them, so /tmp cannot be noexec.
		Tmpfs:         map[string]string{"/tmp": "rw,exec,nosuid,nodev,size=512m"},
		Init:          &init,
		NetworkMode:   container.NetworkMode(networkName(id)),
		RestartPolicy: container.RestartPolicy{Name: container.RestartPolicyDisabled},
		LogConfig: container.LogConfig{
			Type:   "json-file",
			Config: map[string]string{"max-size": "10m", "max-file": "3"},
		},
	}
	if memory > 0 {
		hc.MemorySwap = memory // no swap on top of the limit
	}
	return hc
}

// compressedExtra is how much a server may put away in compressed memory on
// top of its limit: half of the limit, or what the machine has room for.
func compressedExtra(limit int64, size uint64) int64 {
	return min(limit/2, int64(min(size, math.MaxInt64))) //nolint:gosec // capped
}

// Start creates and starts an instance's container from the spec.
func (rt *Runtime) Start(ctx context.Context, spec *agentv1.InstanceSpec) (*agentv1.InstanceRuntime, error) {
	id := spec.GetInstanceId()
	dataDir, err := rt.DataDir(id)
	if err != nil {
		return nil, err
	}
	if rt.isRoot {
		return nil, ErrRunAsRoot
	}
	if spec.GetImage() == "" {
		return nil, errors.New("no image in spec")
	}
	in := rt.get(id)
	in.op.Lock()
	defer in.op.Unlock()

	if c, err := rt.inspect(ctx, id); err == nil {
		if c.State != nil && c.State.Running {
			return nil, ErrRunning
		}
		if _, err := rt.api.ContainerRemove(ctx, c.ID, client.ContainerRemoveOptions{Force: true}); err != nil {
			return nil, fmt.Errorf("remove old container: %w", err)
		}
	} else if !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	if err := os.MkdirAll(dataDir, 0o750); err != nil {
		return nil, err
	}
	if err := rt.ensureImage(ctx, spec.GetImage()); err != nil {
		return nil, err
	}
	host := spec.GetHostNetwork()
	if !host {
		if err := rt.ensureNetwork(ctx, id); err != nil {
			return nil, err
		}
	}

	exposed := network.PortSet{}
	bindings := network.PortMap{}
	for _, p := range spec.GetPorts() {
		if host {
			break // the game binds its ports on the host itself
		}
		port, err := network.ParsePort(fmt.Sprintf("%d/%s", p.GetContainerPort(), protoName(p.GetProtocol())))
		if err != nil {
			return nil, fmt.Errorf("port %s: %w", p.GetName(), err)
		}
		exposed[port] = struct{}{}
		if p.GetHostPort() != 0 {
			bindings[port] = append(bindings[port], network.PortBinding{HostPort: strconv.Itoa(int(p.GetHostPort()))})
		}
	}
	env := append([]string{"HOME=" + dataMount}, spec.GetEnv()...)
	workdir := spec.GetWorkdir()
	if workdir == "" {
		workdir = dataMount
	}
	data, err := rt.bind(ctx, dataDir, dataMount)
	if err != nil {
		return nil, err
	}
	hc := rt.hardenedHost(id, data, spec.GetMemoryBytes(), spec.GetNanoCpus(), spec.GetPidsLimit())
	if spec.GetCompressedMemory() && hc.Memory > 0 {
		hc.MemorySwap = hc.Memory + compressedExtra(hc.Memory, rt.compressedSize())
	}
	if c := spec.GetCluster(); c != "" {
		cdir, err := rt.clusterFolder(c)
		if err != nil {
			return nil, err
		}
		m, err := rt.bind(ctx, cdir, clusterMount)
		if err != nil {
			return nil, err
		}
		hc.Mounts = append(hc.Mounts, m)
	}
	hc.PortBindings = bindings
	if host {
		hc.NetworkMode = container.NetworkMode(network.NetworkHost)
	}
	cfg := &container.Config{
		Image:        spec.GetImage(),
		Cmd:          spec.GetCommand(),
		Env:          env,
		WorkingDir:   workdir,
		User:         rt.runAs,
		ExposedPorts: exposed,
		OpenStdin:    true,
		AttachStdin:  true,
		AttachStdout: true,
		AttachStderr: true,
		Labels:       labels(id, map[string]string{dockerx.LabelNode: rt.nodeID}),
	}
	created, err := rt.api.ContainerCreate(ctx, client.ContainerCreateOptions{Name: containerName(id), Config: cfg, HostConfig: hc})
	if err != nil {
		return nil, fmt.Errorf("create container: %w", err)
	}
	// Attach before starting so no early output is lost.
	if err := rt.attach(ctx, in, created.ID); err != nil {
		return nil, fmt.Errorf("attach: %w", err)
	}
	if _, err := rt.api.ContainerStart(ctx, created.ID, client.ContainerStartOptions{}); err != nil {
		return nil, fmt.Errorf("start container: %w", err)
	}
	rt.startStats(in, created.ID)
	return rt.Status(ctx, id)
}

// SendInput writes a line to the game's standard input.
func (rt *Runtime) SendInput(id, line string) error {
	in := rt.get(id)
	in.mu.Lock()
	hj := in.attach
	in.mu.Unlock()
	if hj == nil {
		return errors.New("the instance is not running")
	}
	line = strings.TrimRight(line, "\r\n")
	if strings.ContainsAny(line, "\r\n") {
		return errors.New("input must be a single line")
	}
	in.console.Add(console.Line{Stream: console.Stdin, Text: line})
	_ = hj.Conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	_, err := io.WriteString(hj.Conn, line+"\n")
	return err
}

// Stop asks the game to stop and kills it after the timeout.
func (rt *Runtime) Stop(ctx context.Context, id, stopCommand string, timeout time.Duration) (*agentv1.InstanceRuntime, bool, error) {
	if !ValidID(id) {
		return nil, false, fmt.Errorf("invalid instance id %q", id)
	}
	in := rt.get(id)
	in.op.Lock()
	defer in.op.Unlock()
	c, err := rt.inspect(ctx, id)
	if errors.Is(err, ErrNotFound) {
		r, err := rt.Status(ctx, id)
		return r, false, err
	}
	if err != nil {
		return nil, false, err
	}
	if c.State == nil || !c.State.Running {
		return toRuntime(id, c), false, nil
	}
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	killed := false
	if stopCommand != "" && rt.SendInput(id, stopCommand) == nil {
		wctx, cancel := context.WithTimeout(ctx, timeout)
		w := rt.api.ContainerWait(wctx, c.ID, client.ContainerWaitOptions{Condition: container.WaitConditionNotRunning})
		select {
		case <-w.Result:
		case werr := <-w.Error:
			rt.log.Debug("wait for stop", "instance", id, "err", werr) // state is checked below
		case <-wctx.Done():
		}
		cancel()
		if cur, err := rt.inspect(ctx, id); err == nil && cur.State != nil && cur.State.Running {
			in.console.Add(console.Line{Stream: console.Panel, Text: fmt.Sprintf("The server did not stop within %s; stopping it.", timeout)})
			grace := 10
			if _, err := rt.api.ContainerStop(ctx, c.ID, client.ContainerStopOptions{Timeout: &grace}); err != nil {
				return nil, false, err
			}
			killed = true
		}
	} else {
		secs := int(timeout.Seconds())
		if _, err := rt.api.ContainerStop(ctx, c.ID, client.ContainerStopOptions{Timeout: &secs}); err != nil {
			return nil, false, err
		}
	}
	r, err := rt.Status(ctx, id)
	return r, killed, err
}

// Kill stops the container immediately.
func (rt *Runtime) Kill(ctx context.Context, id string) error {
	if !ValidID(id) {
		return fmt.Errorf("invalid instance id %q", id)
	}
	_, err := rt.api.ContainerKill(ctx, containerName(id), client.ContainerKillOptions{Signal: "SIGKILL"})
	if err != nil && (isNotFound(err) || strings.Contains(err.Error(), "is not running")) {
		return nil
	}
	return err
}

// Remove deletes the container and network, and optionally the data.
func (rt *Runtime) Remove(ctx context.Context, id string, deleteData bool) error {
	dataDir, err := rt.DataDir(id)
	if err != nil {
		return err
	}
	in := rt.get(id)
	in.op.Lock()
	defer in.op.Unlock()
	if _, err := rt.api.ContainerRemove(ctx, containerName(id), client.ContainerRemoveOptions{Force: true}); err != nil && !isNotFound(err) {
		return fmt.Errorf("remove container: %w", err)
	}
	if _, err := rt.api.NetworkRemove(ctx, networkName(id), client.NetworkRemoveOptions{}); err != nil && !isNotFound(err) {
		return fmt.Errorf("remove network: %w", err)
	}
	rt.stopStats(in)
	in.mu.Lock()
	if in.attach != nil {
		in.attach.Close()
		in.attach = nil
	}
	in.mu.Unlock()
	rt.mu.Lock()
	delete(rt.insts, id)
	rt.mu.Unlock()
	if deleteData {
		if err := os.RemoveAll(dataDir); err != nil {
			return fmt.Errorf("delete data: %w", err)
		}
	}
	return nil
}

// Console returns an instance's console buffer.
func (rt *Runtime) Console(id string) *console.Buffer { return rt.get(id).console }

// ---- events ----

// Watch subscribes to container state changes.
func (rt *Runtime) Watch() (<-chan *agentv1.WatchInstancesResponse, func()) {
	ch := make(chan *agentv1.WatchInstancesResponse, 64)
	rt.mu.Lock()
	rt.watchers[ch] = struct{}{}
	rt.mu.Unlock()
	return ch, func() {
		rt.mu.Lock()
		delete(rt.watchers, ch)
		rt.mu.Unlock()
	}
}

func (rt *Runtime) broadcast(ev *agentv1.WatchInstancesResponse) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	for ch := range rt.watchers {
		select {
		case ch <- ev:
		default:
			rt.log.Warn("instance watcher is not keeping up; event dropped", "instance", ev.GetRuntime().GetInstanceId())
		}
	}
}

func (rt *Runtime) followEvents(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	res := rt.api.Events(ctx, client.EventsListOptions{
		Filters: client.Filters{}.Add("type", string(events.ContainerEventType)).Add("label", dockerx.LabelManaged+"=true"),
	})
	for {
		select {
		case err := <-res.Err:
			return err
		case m := <-res.Messages:
			rt.handleEvent(ctx, m)
		}
	}
}

func (rt *Runtime) handleEvent(ctx context.Context, m events.Message) {
	id := m.Actor.Attributes[dockerx.LabelInstance]
	if !ValidID(id) || m.Actor.Attributes[LabelTask] != "" {
		return
	}
	action := string(m.Action)
	switch action {
	case "start", "die", "oom", "destroy":
	default:
		return
	}
	in := rt.get(id)
	switch action {
	case "start":
		in.mu.Lock()
		attached := in.attach != nil
		in.mu.Unlock()
		if !attached {
			_ = rt.attach(ctx, in, m.Actor.ID)
		}
		rt.startStats(in, m.Actor.ID)
	case "die", "destroy":
		rt.stopStats(in)
		if action == "die" {
			code := m.Actor.Attributes["exitCode"]
			in.console.Add(console.Line{Stream: console.Panel, Text: "The server process exited with code " + code + "."})
		}
	}
	r, err := rt.Status(ctx, id)
	if err != nil {
		rt.log.Warn("inspect after event failed", "instance", id, "event", action, "err", err)
		return
	}
	rt.broadcast(&agentv1.WatchInstancesResponse{Runtime: r, Event: action})
}

// ---- stats ----

func (rt *Runtime) startStats(in *instance, cid string) {
	in.mu.Lock()
	if in.statsCancel != nil {
		in.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	in.statsCancel = cancel
	in.mu.Unlock()
	go func() {
		defer rt.stopStats(in)
		in.java.Take() // of an earlier run
		cg := ""
		res, err := rt.api.ContainerStats(ctx, cid, client.ContainerStatsOptions{Stream: true})
		if err != nil {
			return
		}
		defer func() { _ = res.Body.Close() }()
		dec := json.NewDecoder(res.Body)
		for ctx.Err() == nil {
			var s container.StatsResponse
			if err := dec.Decode(&s); err != nil {
				return
			}
			st := statsFrom(in.id, &s)
			if cg == "" {
				if cg = cgroupDir("/sys/fs/cgroup", cid); cg == "" {
					cg = "-" // not visible from here
				}
			}
			readCgroup(cg, st)
			in.mu.Lock()
			in.stats = st
			in.mu.Unlock()
		}
	}()
}

func (rt *Runtime) stopStats(in *instance) {
	in.mu.Lock()
	defer in.mu.Unlock()
	if in.statsCancel != nil {
		in.statsCancel()
		in.statsCancel = nil
	}
	in.stats = nil
}

// statsFrom computes usage the way `docker stats` does.
func statsFrom(id string, s *container.StatsResponse) *agentv1.InstanceStats {
	out := &agentv1.InstanceStats{InstanceId: id, TimeUnixMs: s.Read.UnixMilli()}
	cpuDelta := float64(s.CPUStats.CPUUsage.TotalUsage) - float64(s.PreCPUStats.CPUUsage.TotalUsage)
	sysDelta := float64(s.CPUStats.SystemUsage) - float64(s.PreCPUStats.SystemUsage)
	cpus := float64(s.CPUStats.OnlineCPUs)
	if cpus == 0 {
		cpus = float64(len(s.CPUStats.CPUUsage.PercpuUsage))
	}
	if cpuDelta > 0 && sysDelta > 0 {
		out.CpuPercent = cpuDelta / sysDelta * cpus * 100
	}
	mem := s.MemoryStats.Usage
	// Page cache that can be dropped is not counted, as in `docker stats`.
	if v, ok := s.MemoryStats.Stats["inactive_file"]; ok && v < mem {
		mem -= v
	} else if v, ok := s.MemoryStats.Stats["total_inactive_file"]; ok && v < mem {
		mem -= v
	}
	out.MemoryBytes = mem
	out.MemoryLimitBytes = s.MemoryStats.Limit
	out.OwnBytes, out.CacheBytes = ownMemory(s.MemoryStats.Stats)
	for _, n := range s.Networks {
		out.NetworkRxBytes += n.RxBytes
		out.NetworkTxBytes += n.TxBytes
	}
	out.Pids = s.PidsStats.Current
	return out
}

// Stats returns the latest stats of running instances. What Java said is
// handed over once, so only the panel's recorder may call it.
func (rt *Runtime) Stats() []*agentv1.InstanceStats {
	rt.mu.Lock()
	insts := make([]*instance, 0, len(rt.insts))
	for _, in := range rt.insts {
		insts = append(insts, in)
	}
	rt.mu.Unlock()
	var out []*agentv1.InstanceStats
	for _, in := range insts {
		in.mu.Lock()
		if in.stats != nil {
			st := proto.Clone(in.stats).(*agentv1.InstanceStats)
			if j := in.java.Take(); j != (gclog.Sum{}) {
				st.Java = &agentv1.JavaMemory{
					LowBytes: uint64(j.Low), HighBytes: uint64(j.High), NeedBytes: uint64(j.Need), SizeBytes: uint64(j.Size), //nolint:gosec // never negative
					Count: uint32(j.Count), PausedMs: uint32(j.Paused.Milliseconds()), LongestMs: uint32(j.Longest.Milliseconds()), //nolint:gosec // small
				}
			}
			out = append(out, st)
		}
		in.mu.Unlock()
	}
	return out
}

// ---- RCON address ----

// Address returns host:port of an instance's private address.
func (rt *Runtime) Address(ctx context.Context, id string, port uint32) (string, error) {
	r, err := rt.Status(ctx, id)
	if err != nil {
		return "", err
	}
	if r.GetState() != agentv1.ContainerState_CONTAINER_STATE_RUNNING || r.GetIpAddress() == "" {
		return "", errors.New("the instance is not running")
	}
	ip, err := netip.ParseAddr(r.GetIpAddress())
	if err != nil {
		return "", err
	}
	return net.JoinHostPort(ip.String(), strconv.Itoa(int(port))), nil
}

// clusterMount is where a server's cluster folder is mounted.
const clusterMount = "/cluster"

var clusterRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,39}$`)

// clusterFolder returns (and creates) a cluster's shared folder, owned by
// the panel's user like the servers' own folders.
func (rt *Runtime) clusterFolder(name string) (string, error) {
	if rt.clusterDir == "" {
		return "", errors.New("clusters are not available on this node")
	}
	if !clusterRe.MatchString(name) {
		return "", fmt.Errorf("invalid cluster name %q", name)
	}
	dir := filepath.Join(rt.clusterDir, name)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", err
	}
	return dir, nil
}
