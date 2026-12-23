// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"context"
	"io/fs"

	"connectrpc.com/connect"

	"github.com/azzzooiho/hearthkeep/internal/agent/files"
	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
)

// GetDiskUsage implements AgentService.GetDiskUsage. Links are not
// followed, and files that disappear meanwhile are left out.
func (a *Agent) GetDiskUsage(ctx context.Context, req *connect.Request[agentv1.GetDiskUsageRequest]) (*connect.Response[agentv1.GetDiskUsageResponse], error) {
	d, err := a.dir(req.Msg.GetInstanceId())
	if err != nil {
		return nil, err
	}
	defer func() { _ = d.Close() }()
	root, err := files.Clean(req.Msg.GetPath())
	if err != nil {
		return nil, rpcErr(err)
	}
	var total uint64
	err = fs.WalkDir(d.FS(), root, func(_ string, e fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil || !e.Type().IsRegular() {
			return nil //nolint:nilerr // unreadable entries are left out
		}
		if i, err := e.Info(); err == nil && i.Size() > 0 {
			total += uint64(i.Size()) //nolint:gosec // positive
		}
		return nil
	})
	if err != nil {
		return nil, rpcErr(err)
	}
	return connect.NewResponse(&agentv1.GetDiskUsageResponse{Bytes: total}), nil
}
