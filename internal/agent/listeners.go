// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"bufio"
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/client"

	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
)

// ListListeners implements AgentService.ListListeners. The kernel's socket
// tables are read inside the container, because the panel may not look
// into other programs' network namespaces.
func (a *Agent) ListListeners(ctx context.Context, req *connect.Request[agentv1.ListListenersRequest]) (*connect.Response[agentv1.ListListenersResponse], error) {
	rt, err := a.runtime()
	if err != nil {
		return nil, err
	}
	if !ValidID(req.Msg.GetInstanceId()) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid instance id"))
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	ls, err := rt.Listeners(ctx, req.Msg.GetInstanceId())
	if errors.Is(err, ErrNotFound) {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, err)
	}
	return connect.NewResponse(&agentv1.ListListenersResponse{Listeners: ls}), nil
}

// Listeners returns the ports open inside an instance's container (or on
// the host, for a game that uses the host's network).
func (rt *Runtime) Listeners(ctx context.Context, id string) ([]*agentv1.Listener, error) {
	c, err := rt.inspect(ctx, id)
	if err != nil {
		return nil, err
	}
	if c.State == nil || !c.State.Running {
		return nil, errors.New("the instance is not running")
	}
	ex, err := rt.api.ExecCreate(ctx, c.ID, client.ExecCreateOptions{
		User: rt.runAs, AttachStdout: true, AttachStderr: true,
		Cmd: []string{"cat", "/proc/net/tcp", "/proc/net/tcp6", "/proc/net/udp", "/proc/net/udp6"},
	})
	if err != nil {
		return nil, err
	}
	at, err := rt.api.ExecAttach(ctx, ex.ID, client.ExecAttachOptions{})
	if err != nil {
		return nil, err
	}
	defer at.Close()
	if d, ok := ctx.Deadline(); ok {
		_ = at.Conn.SetDeadline(d)
	}
	var out bytes.Buffer
	if _, err := stdcopy.StdCopy(&out, io.Discard, io.LimitReader(at.Reader, 8<<20)); err != nil {
		return nil, err
	}
	// Without IPv6 the *6 files are missing and cat fails, so only an
	// empty answer counts as a failure.
	ls := parseListeners(out.Bytes())
	if ls == nil {
		return nil, errors.New("the container does not show its open ports")
	}
	return ls, nil
}

// parseListeners reads concatenated /proc/net/{tcp,tcp6,udp,udp6}. It
// returns nil when b holds none of them. UDP tables have a "ref pointer
// drops" header, TCP tables do not.
func parseListeners(b []byte) []*agentv1.Listener {
	const listen, unconnected = "0A", "07"
	var out []*agentv1.Listener
	proto := agentv1.Protocol_PROTOCOL_UNSPECIFIED
	at := map[string]int{}
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) > 1 && f[0] == "sl" {
			proto = agentv1.Protocol_PROTOCOL_TCP
			if f[len(f)-1] == "drops" {
				proto = agentv1.Protocol_PROTOCOL_UDP
			}
			if out == nil {
				out = []*agentv1.Listener{}
			}
			continue
		}
		if len(f) < 4 || proto == agentv1.Protocol_PROTOCOL_UNSPECIFIED {
			continue
		}
		want := listen
		if proto == agentv1.Protocol_PROTOCOL_UDP {
			want = unconnected
		}
		addr, port, ok := strings.Cut(f[1], ":")
		if !ok || f[3] != want {
			continue
		}
		n, err := strconv.ParseUint(port, 16, 16)
		if err != nil {
			continue
		}
		lo := loopback(addr)
		key := fmt.Sprint(proto, n)
		if i, seen := at[key]; seen {
			out[i].LoopbackOnly = out[i].LoopbackOnly && lo
			continue
		}
		at[key] = len(out)
		out = append(out, &agentv1.Listener{Protocol: proto, Port: uint32(n), LoopbackOnly: lo})
	}
	return out
}

// loopback decodes an address as the kernel prints it: 32-bit words in
// the machine's (little-endian) byte order.
func loopback(s string) bool {
	raw, err := hex.DecodeString(s)
	if err != nil || len(raw)%4 != 0 {
		return false
	}
	for i := 0; i < len(raw); i += 4 {
		raw[i], raw[i+1], raw[i+2], raw[i+3] = raw[i+3], raw[i+2], raw[i+1], raw[i]
	}
	return net.IP(raw).IsLoopback()
}
