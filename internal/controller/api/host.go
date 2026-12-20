// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"context"
	"net/http"
	"strings"

	"connectrpc.com/connect"
	"github.com/danielgtaylor/huma/v2"

	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
)

// HostBody describes the node the panel runs on.
type HostBody struct {
	Host     HostView      `json:"host"`
	Docker   DockerView    `json:"docker"`
	Warnings []WarningView `json:"warnings"`
}

// HostView mirrors agent HostInfo for the API.
type HostView struct {
	Hostname             string `json:"hostname"`
	OSName               string `json:"osName"`
	OSID                 string `json:"osId"`
	OSVersionID          string `json:"osVersionId"`
	Kernel               string `json:"kernel"`
	Arch                 string `json:"arch"`
	CPUCount             int32  `json:"cpuCount"`
	MemoryTotalBytes     uint64 `json:"memoryTotalBytes"`
	MemoryAvailableBytes uint64 `json:"memoryAvailableBytes"`
	Virtualization       string `json:"virtualization" doc:"e.g. kvm, lxc, none"`
	IsContainer          bool   `json:"isContainer"`
	CgroupVersion        string `json:"cgroupVersion"`
	DataDiskTotalBytes   uint64 `json:"dataDiskTotalBytes"`
	DataDiskFreeBytes    uint64 `json:"dataDiskFreeBytes"`
}

// DockerView describes the Docker engine.
type DockerView struct {
	Reachable         bool   `json:"reachable"`
	Error             string `json:"error,omitempty"`
	ServerVersion     string `json:"serverVersion,omitempty"`
	APIVersion        string `json:"apiVersion,omitempty"`
	StorageDriver     string `json:"storageDriver,omitempty"`
	CgroupDriver      string `json:"cgroupDriver,omitempty"`
	CgroupVersion     string `json:"cgroupVersion,omitempty"`
	Rootless          bool   `json:"rootless"`
	ContainersRunning int32  `json:"containersRunning"`
}

// WarningView is an actionable host warning.
type WarningView struct {
	Code     string `json:"code"`
	Severity string `json:"severity" enum:"info,warning,critical"`
	Message  string `json:"message"`
}

type hostOutput struct {
	Body HostBody
}

func (s *Server) registerHost(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "getHost",
		Method:      http.MethodGet,
		Path:        "/host",
		Summary:     "Host and Docker information with warnings",
		Tags:        []string{"Host"},
		Security:    sessionSecurity,
		Errors:      []int{401, 403, 502},
	}, func(ctx context.Context, _ *struct{}) (*hostOutput, error) {
		if _, err := requireAdmin(ctx); err != nil {
			return nil, err
		}
		res, err := s.d.Agent.GetHostInfo(ctx, connect.NewRequest(&agentv1.GetHostInfoRequest{}))
		if err != nil {
			s.d.Log.Error("agent GetHostInfo failed", "err", err)
			return nil, huma.Error502BadGateway("node agent unavailable")
		}
		return &hostOutput{Body: hostBody(res.Msg)}, nil
	})
}

func hostBody(m *agentv1.GetHostInfoResponse) HostBody {
	h, d := m.GetHost(), m.GetDocker()
	out := HostBody{
		Host: HostView{
			Hostname: h.GetHostname(), OSName: h.GetOsName(), OSID: h.GetOsId(), OSVersionID: h.GetOsVersionId(),
			Kernel: h.GetKernel(), Arch: h.GetArch(), CPUCount: h.GetCpuCount(),
			MemoryTotalBytes: h.GetMemoryTotalBytes(), MemoryAvailableBytes: h.GetMemoryAvailableBytes(),
			Virtualization: h.GetVirtualization(), IsContainer: h.GetIsContainer(), CgroupVersion: h.GetCgroupVersion(),
			DataDiskTotalBytes: h.GetDataDiskTotalBytes(), DataDiskFreeBytes: h.GetDataDiskFreeBytes(),
		},
		Docker: DockerView{
			Reachable: d.GetReachable(), Error: d.GetError(), ServerVersion: d.GetServerVersion(), APIVersion: d.GetApiVersion(),
			StorageDriver: d.GetStorageDriver(), CgroupDriver: d.GetCgroupDriver(), CgroupVersion: d.GetCgroupVersion(),
			Rootless: d.GetRootless(), ContainersRunning: d.GetContainersRunning(),
		},
		Warnings: []WarningView{},
	}
	for _, w := range m.GetWarnings() {
		sev := strings.ToLower(strings.TrimPrefix(w.GetSeverity().String(), "WARNING_SEVERITY_"))
		out.Warnings = append(out.Warnings, WarningView{Code: w.GetCode(), Severity: sev, Message: w.GetMessage()})
	}
	return out
}
