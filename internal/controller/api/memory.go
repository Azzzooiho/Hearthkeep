// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/azzzooiho/hearthkeep/internal/helper"
)

// MemoryHelper turns the machine's compressed memory on and off, which needs root.
type MemoryHelper interface {
	Memory(ctx context.Context) (helper.MemoryState, error)
	SetMemory(ctx context.Context, on bool) (helper.MemoryState, error)
}

// MachineMemoryView is the machine's compressed memory.
type MachineMemoryView struct {
	On         bool           `json:"on"`
	CanChange  bool           `json:"canChange"`
	Reason     string         `json:"reason,omitempty" enum:"docker,lxc,other,helper" doc:"Why the panel cannot change it. docker: it runs in a container; lxc: the machine shares its host's memory settings; other: another program set it up; helper: the helper service is not running"`
	Compressed CompressedView `json:"compressed"`
	Running    []string       `json:"running" doc:"Running servers that may have memory put away. Stop them before turning it off"`
}

type machineMemoryOutput struct{ Body MachineMemoryView }

func (s *Server) machineMemory(ctx context.Context) (*machineMemoryOutput, error) {
	m, err := s.d.Instances.MachineMemory(ctx)
	if err != nil {
		return nil, err
	}
	v := MachineMemoryView{
		On: m.Size > 0, Running: m.Running,
		Compressed: CompressedView{SizeBytes: m.Size, StoredBytes: m.Stored, UsedBytes: m.Used},
	}
	if v.Running == nil {
		v.Running = []string{}
	}
	st, herr := s.d.MemoryHelper.Memory(ctx)
	switch {
	case s.d.Container:
		v.Reason = "docker"
	case m.LXC:
		v.Reason = "lxc"
	case herr != nil:
		v.Reason = "helper"
	case st.On && !st.Ours:
		v.Reason = "other"
	}
	v.CanChange = v.Reason == ""
	return &machineMemoryOutput{Body: v}, nil
}

func (s *Server) registerMachineMemory(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "getMachineMemory", Method: http.MethodGet, Path: "/system/compressed-memory", Tags: []string{"System"}, Security: sessionSecurity,
		Summary: "Whether this machine compresses memory", Errors: []int{401, 403},
	}, func(ctx context.Context, _ *struct{}) (*machineMemoryOutput, error) {
		if _, err := requireAdmin(ctx); err != nil {
			return nil, err
		}
		return s.machineMemory(ctx)
	})

	huma.Register(api, huma.Operation{
		OperationID: "setMachineMemory", Method: http.MethodPut, Path: "/system/compressed-memory", Tags: []string{"System"}, Security: sessionSecurity,
		Summary:     "Turn the machine's compressed memory on or off",
		Description: "Counts at once and after a restart of the machine. Each server also has its own switch, compressedMemory, which counts from its next start.",
		Errors:      []int{401, 403, 409, 503},
	}, func(ctx context.Context, in *struct {
		Body struct {
			On bool `json:"on"`
		}
	}) (*machineMemoryOutput, error) {
		if _, err := requireAdmin(ctx); err != nil {
			return nil, err
		}
		v, err := s.machineMemory(ctx)
		if err != nil {
			return nil, err
		}
		switch v.Body.Reason {
		case "docker":
			return nil, huma.Error409Conflict("Hearthkeep runs in a container, so it cannot change the machine's memory. The guide has the commands for the machine itself.")
		case "lxc":
			return nil, huma.Error409Conflict("This machine is a container that shares its host's memory settings, so this only works on the host or in a virtual machine.")
		}
		// Their memory would have to fit at once, and Linux could end them.
		if !in.Body.On && v.Body.On && len(v.Body.Running) > 0 {
			return nil, huma.Error409Conflict("Stop these servers first, because part of their memory may be compressed: " + strings.Join(v.Body.Running, ", ") + ".")
		}
		if _, err := s.d.MemoryHelper.SetMemory(ctx, in.Body.On); err != nil {
			var he interface{ HelperMessage() string }
			switch {
			case errors.As(err, &he):
				return nil, huma.Error409Conflict(sentence(he.HelperMessage()))
			case errors.Is(err, helper.ErrUnavailable):
				return nil, huma.Error503ServiceUnavailable("The helper service is not running on this machine, so the panel cannot do this.")
			}
			s.d.Log.Error("compressed memory", "on", in.Body.On, "err", err)
			return nil, huma.Error503ServiceUnavailable("The machine did not do that. \"journalctl -u hearthkeep-helper\" on the machine says why.")
		}
		s.audit(ctx, "system.compressed_memory", "", map[string]any{"on": in.Body.On})
		return s.machineMemory(ctx)
	})
}
