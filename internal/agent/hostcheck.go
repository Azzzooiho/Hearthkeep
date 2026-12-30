// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"cmp"
	"context"
	"errors"
	"net/netip"
	"path/filepath"
	"slices"
	"strings"

	"connectrpc.com/connect"
	"github.com/moby/moby/client"

	"github.com/azzzooiho/hearthkeep/internal/agent/dockerx"
	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
	"github.com/azzzooiho/hearthkeep/internal/hostcheck"
)

// ListOpenPorts implements AgentService.ListOpenPorts.
func (a *Agent) ListOpenPorts(ctx context.Context, _ *connect.Request[agentv1.ListOpenPortsRequest]) (*connect.Response[agentv1.ListOpenPortsResponse], error) {
	var open []hostcheck.Port
	var err error
	if look := a.opts.OpenPorts; look != nil {
		if open, err = look(ctx); err != nil {
			a.opts.Log.Warn("the names of programs with open ports are not known", "err", err)
		}
	}
	if len(open) == 0 {
		open, err = hostcheck.Ports("/sys/fs/cgroup")
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, err)
	}
	var boxes []box
	if rt, err := a.runtime(); err == nil {
		if boxes, err = rt.boxes(ctx); err != nil {
			return nil, rpcErr(err)
		}
	}
	return connect.NewResponse(&agentv1.ListOpenPortsResponse{Ports: joinPorts(open, boxes)}), nil
}

// box is a running container and the ports Docker passes on to it.
type box struct {
	id, name, instance string
	ports              []published
}

type published struct {
	proto string
	port  int
	addr  netip.Addr
}

func (rt *Runtime) boxes(ctx context.Context) ([]box, error) {
	res, err := rt.api.ContainerList(ctx, client.ContainerListOptions{})
	if err != nil {
		return nil, err
	}
	var out []box
	for _, c := range res.Items {
		b := box{id: c.ID, instance: c.Labels[dockerx.LabelInstance]}
		if len(c.Names) > 0 {
			b.name = strings.TrimPrefix(c.Names[0], "/")
		}
		for _, p := range c.Ports {
			if p.PublicPort != 0 {
				b.ports = append(b.ports, published{p.Type, int(p.PublicPort), p.IP.Unmap()})
			}
		}
		out = append(out, b)
	}
	return out, nil
}

// joinPorts puts the kernel's list and Docker's together. Docker may open a
// port with a small program of its own or without any, so its own list
// counts for the ports it passes on.
func joinPorts(open []hostcheck.Port, boxes []box) []*agentv1.OpenPort {
	type key struct {
		proto string
		port  int
	}
	byKey := map[key]*agentv1.OpenPort{}
	var out []*agentv1.OpenPort
	for _, b := range boxes {
		for _, p := range b.ports {
			k := key{p.proto, p.port}
			o := byKey[k]
			if o == nil {
				o = &agentv1.OpenPort{Protocol: p.proto, Port: uint32(p.port), LoopbackOnly: true, Container: b.name, InstanceId: b.instance, Published: true} //nolint:gosec // a port
				byKey[k] = o
				out = append(out, o)
			}
			o.LoopbackOnly = o.LoopbackOnly && p.addr.IsLoopback()
			if a := p.addr.String(); p.addr.IsValid() && !slices.Contains(o.Addresses, a) {
				o.Addresses = append(o.Addresses, a)
			}
		}
	}
	for _, p := range open {
		if byKey[key{p.Protocol, p.Port}] != nil {
			continue
		}
		o := &agentv1.OpenPort{Protocol: p.Protocol, Port: uint32(p.Port), LoopbackOnly: !p.Everywhere(), Unit: p.Unit, Uid: uint32(p.UID)} //nolint:gosec // small
		for _, a := range p.Addrs {
			o.Addresses = append(o.Addresses, a.String())
		}
		if i := slices.IndexFunc(boxes, func(b box) bool { return p.Container != "" && b.id == p.Container }); i >= 0 {
			o.Container, o.InstanceId = boxes[i].name, boxes[i].instance
		}
		out = append(out, o)
	}
	slices.SortStableFunc(out, func(a, b *agentv1.OpenPort) int {
		return cmp.Or(cmp.Compare(a.GetPort(), b.GetPort()), cmp.Compare(a.GetProtocol(), b.GetProtocol()))
	})
	return out
}

// AptDir keeps apt's lists of the machine's software.
func AptDir(dataDir string) string { return filepath.Join(dataDir, "tmp", "apt") }

// CheckMachineUpdates implements AgentService.CheckMachineUpdates.
func (a *Agent) CheckMachineUpdates(ctx context.Context, _ *connect.Request[agentv1.CheckMachineUpdatesRequest]) (*connect.Response[agentv1.CheckMachineUpdatesResponse], error) {
	look := a.opts.MachineUpdates
	if look == nil {
		look = func(ctx context.Context) ([]hostcheck.Update, error) {
			return hostcheck.Updates(ctx, AptDir(a.opts.DataDir))
		}
	}
	list, err := look(ctx)
	if errors.Is(err, hostcheck.ErrNoApt) {
		return connect.NewResponse(&agentv1.CheckMachineUpdatesResponse{Unsupported: true}), nil
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, err)
	}
	out := &agentv1.CheckMachineUpdatesResponse{}
	for _, u := range list {
		out.Updates = append(out.Updates, &agentv1.MachineUpdate{Package: u.Package, From: u.From, To: u.To, Security: u.Security, Docker: u.Docker})
	}
	return connect.NewResponse(out), nil
}
