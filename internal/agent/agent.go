// SPDX-License-Identifier: AGPL-3.0-or-later

// Package agent implements the node agent: everything that touches the
// machine (Docker, files, metrics, SFTP). The controller reaches it only
// through the Connect API in proto/hearthkeep/agent/v1.
package agent

import (
	"context"
	"log/slog"
	"path/filepath"

	"connectrpc.com/connect"

	"github.com/azzzooiho/hearthkeep/internal/agent/dockerx"
	"github.com/azzzooiho/hearthkeep/internal/agent/hostinfo"
	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
	"github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1/agentv1connect"
	"github.com/azzzooiho/hearthkeep/internal/hostcheck"
	"github.com/azzzooiho/hearthkeep/internal/version"
)

// Options configures an Agent.
type Options struct {
	NodeID  string
	DataDir string
	// InstancesDir holds one data directory per instance.
	InstancesDir string
	// BackupsDir holds one folder of backup archives per instance.
	BackupsDir string
	// CopiesDir is a folder on another disk for second copies of backups.
	// Its parent must be where that disk is mounted, unless CopiesAnyDisk is
	// set (tests).
	CopiesDir     string
	CopiesAnyDisk bool
	// HostPath turns a folder of the panel into its path on the host, when
	// the panel runs in a container. Nil means they are the same.
	HostPath func(ctx context.Context, path string) (string, error)
	// OwnDisk reports, in a container, whether a whole disk is mounted at
	// dir. Nil means the panel runs on the host and can tell by itself.
	OwnDisk func(dir string) bool
	// OpenPorts and MachineUpdates look at the host, when the panel runs in
	// a container that cannot. Nil means the agent looks itself.
	OpenPorts      func(ctx context.Context) ([]hostcheck.Port, error)
	MachineUpdates func(ctx context.Context) ([]hostcheck.Update, error)
	Docker         *dockerx.Client
	Log            *slog.Logger
}

// Agent serves agentv1connect.AgentServiceHandler.
type Agent struct {
	opts Options
	// collectHost and dockerInfo are swappable for tests.
	collectHost func(ctx context.Context, dataDir string) hostinfo.Info
	dockerInfo  func(ctx context.Context) dockerx.Info
	// rt is nil when no Docker client is configured (some tests).
	rt *Runtime
}

var _ agentv1connect.AgentServiceHandler = (*Agent)(nil)

// New returns an agent.
func New(opts Options) *Agent {
	if opts.Log == nil {
		opts.Log = slog.Default()
	}
	a := &Agent{opts: opts, collectHost: hostinfo.Collect}
	if opts.Docker != nil {
		a.rt = NewRuntime(opts.Docker.API(), opts.InstancesDir, opts.NodeID, opts.Log)
		a.rt.hostPath = opts.HostPath
		if opts.DataDir != "" {
			a.rt.steamDir = filepath.Join(opts.DataDir, "steam")
			a.rt.clusterDir = filepath.Join(opts.DataDir, "clusters")
		}
	}
	a.dockerInfo = func(ctx context.Context) dockerx.Info {
		if opts.Docker == nil {
			return dockerx.Info{Error: "no Docker client configured"}
		}
		return opts.Docker.Info(ctx)
	}
	return a
}

// Run adopts running game containers and follows Docker events until ctx
// ends.
func (a *Agent) Run(ctx context.Context) {
	if a.rt != nil {
		a.rt.Run(ctx)
	}
}

// Ping implements AgentService.Ping.
func (a *Agent) Ping(context.Context, *connect.Request[agentv1.PingRequest]) (*connect.Response[agentv1.PingResponse], error) {
	return connect.NewResponse(&agentv1.PingResponse{NodeId: a.opts.NodeID, AgentVersion: version.Version}), nil
}

// GetHostInfo implements AgentService.GetHostInfo.
func (a *Agent) GetHostInfo(ctx context.Context, _ *connect.Request[agentv1.GetHostInfoRequest]) (*connect.Response[agentv1.GetHostInfoResponse], error) {
	h := a.collectHost(ctx, a.opts.DataDir)
	d := a.dockerInfo(ctx)
	if a.opts.HostPath != nil {
		// What /etc says is about the image, not about the machine.
		h.IsContainer, h.OSID, h.OSVersionID = false, "", ""
		if h.OSName = d.OSName; h.OSName == "" {
			h.OSName = "Linux"
		}
	}
	return connect.NewResponse(&agentv1.GetHostInfoResponse{
		Host: &agentv1.HostInfo{
			Hostname:             h.Hostname,
			OsName:               h.OSName,
			OsId:                 h.OSID,
			OsVersionId:          h.OSVersionID,
			Kernel:               h.Kernel,
			Arch:                 h.Arch,
			CpuCount:             int32(h.CPUCount), //nolint:gosec // CPU counts fit in int32
			MemoryTotalBytes:     h.MemoryTotalBytes,
			MemoryAvailableBytes: h.MemoryAvailableBytes,
			Virtualization:       h.Virtualization,
			IsContainer:          h.IsContainer,
			CgroupVersion:        h.CgroupVersion,
			DataDiskTotalBytes:   h.DataDiskTotalBytes,
			DataDiskFreeBytes:    h.DataDiskFreeBytes,
			IpAddresses:          h.IPAddresses,
			CpuTicks:             h.CPUTicks,
			CpuStealTicks:        h.CPUStealTicks,
			CompressedMemory:     &agentv1.CompressedMemory{SizeBytes: h.Compressed.Size, StoredBytes: h.Compressed.Stored, UsedBytes: h.Compressed.Used},
		},
		Docker: &agentv1.DockerInfo{
			Reachable:         d.Reachable,
			Error:             d.Error,
			ServerVersion:     d.ServerVersion,
			ApiVersion:        d.APIVersion,
			StorageDriver:     d.StorageDriver,
			CgroupDriver:      d.CgroupDriver,
			CgroupVersion:     d.CgroupVersion,
			Rootless:          d.Rootless,
			ContainersRunning: int32(d.ContainersRunning), //nolint:gosec // container counts fit in int32
		},
		Warnings: Warnings(h, d, a.opts.HostPath != nil),
	}), nil
}
