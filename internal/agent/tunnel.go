// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"

	"github.com/azzzooiho/hearthkeep/internal/agent/dockerx"
	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
	"github.com/azzzooiho/hearthkeep/internal/helper"
)

// tunnelProgram is a program that carries players to game servers.
type tunnelProgram struct {
	// image is one exact copy, so nobody can put another program in its
	// place under the same name.
	image string
	uid   string
	// script reads the key's line from standard input. The key is only ever
	// in the container's memory: it is not on the disk, in Docker's
	// description of the container or in the list of programs.
	script string
	line   func(key string) string
}

// tunnelPrograms by provider.
//
// playit.gg: the official container of its agent 2.1, from
// https://github.com/playit-cloud/playit-agent (checked 2026-12-31). Its own
// start script would take the key from the environment, which `docker
// inspect` shows, so the program is started directly.
var tunnelPrograms = map[string]tunnelProgram{
	"playit": {
		image: "ghcr.io/playit-cloud/playit-agent@sha256:aa410c5bc0df8228d32c41adcd20572e9702ba08fcabf55b40aeafac5c1d0958",
		uid:   "1500:1500",
		script: "umask 077; cat > /run/p.toml; " +
			"exec playitd --secret-path /run/p.toml --socket-path /run/s --cert-dir /run/certs --platform-docker",
		line: func(key string) string { return "secret_key = \"" + key + "\"\n" },
	},
}

const (
	labelTunnel    = "io.hearthkeep.tunnel"
	tunnelMemory   = 256 << 20
	tunnelLogLines = 60
	tunnelStop     = 5 // seconds
)

var (
	errNoTunnel = errors.New("unknown tunnel provider")
	tunnelKeyRe = regexp.MustCompile(`^[A-Za-z0-9]{16,256}$`)
)

func tunnelName(provider string) string { return "hearthkeep-tunnel-" + provider }

func tunnelLabels(provider string) map[string]string {
	return map[string]string{dockerx.LabelManaged: "true", labelTunnel: provider}
}

// PrepareTunnel fetches the program and makes its network. It returns this
// machine's address on that network.
func (rt *Runtime) PrepareTunnel(ctx context.Context, provider string) (string, error) {
	p, ok := tunnelPrograms[provider]
	if !ok {
		return "", errNoTunnel
	}
	if !rt.HasImage(ctx, p.image) {
		if err := rt.Pull(ctx, p.image, nil); err != nil {
			return "", err
		}
	}
	name := tunnelName(provider)
	n, err := rt.api.NetworkInspect(ctx, name, client.NetworkInspectOptions{})
	if err != nil {
		if _, err := rt.api.NetworkCreate(ctx, name, client.NetworkCreateOptions{
			Driver: "bridge", Labels: tunnelLabels(provider), Options: map[string]string{bridgeName: helper.TunnelBridge + provider},
		}); err != nil && !strings.Contains(err.Error(), "already exists") {
			return "", fmt.Errorf("create network: %w", err)
		}
		if n, err = rt.api.NetworkInspect(ctx, name, client.NetworkInspectOptions{}); err != nil {
			return "", err
		}
	}
	// The firewall knows the program by the name of its interface.
	if n.Network.Options[bridgeName] != helper.TunnelBridge+provider {
		return "", fmt.Errorf("the Docker network %s was not made by the panel; remove it and try again", name)
	}
	for _, c := range n.Network.IPAM.Config {
		if c.Gateway.Is4() {
			return c.Gateway.String(), nil
		}
	}
	return "", errors.New("the tunnel's network has no address")
}

// StartTunnel starts the program with the key, replacing one that runs.
func (rt *Runtime) StartTunnel(ctx context.Context, provider, key string) error {
	p, ok := tunnelPrograms[provider]
	if !ok {
		return errNoTunnel
	}
	if !tunnelKeyRe.MatchString(key) {
		return errors.New("this is not a key")
	}
	rt.tunnelMu.Lock()
	defer rt.tunnelMu.Unlock()
	name := tunnelName(provider)
	if err := rt.removeTunnelContainer(ctx, name); err != nil {
		return err
	}
	init, pids := true, int64(64)
	created, err := rt.api.ContainerCreate(ctx, client.ContainerCreateOptions{
		Name: name,
		Config: &container.Config{
			Image: p.image, User: p.uid, Labels: tunnelLabels(provider),
			Entrypoint: []string{"sh", "-c", p.script}, Cmd: []string{},
			OpenStdin: true, StdinOnce: true, AttachStdin: true,
		},
		HostConfig: &container.HostConfig{
			NetworkMode:    container.NetworkMode(name),
			CapDrop:        []string{"ALL"},
			SecurityOpt:    []string{"no-new-privileges:true"},
			ReadonlyRootfs: true,
			Tmpfs:          map[string]string{"/run": "rw,noexec,nosuid,nodev,size=8m,mode=0700,uid=1500,gid=1500"},
			Init:           &init,
			// The panel starts it: only the panel has the key.
			RestartPolicy: container.RestartPolicy{Name: container.RestartPolicyDisabled},
			Resources:     container.Resources{Memory: tunnelMemory, MemorySwap: tunnelMemory, PidsLimit: &pids},
			LogConfig:     container.LogConfig{Type: "json-file", Config: map[string]string{"max-size": "1m", "max-file": "2"}},
		},
	})
	if err != nil {
		return fmt.Errorf("create container: %w", err)
	}
	at, err := rt.api.ContainerAttach(ctx, created.ID, client.ContainerAttachOptions{Stream: true, Stdin: true})
	if err != nil {
		return fmt.Errorf("attach: %w", err)
	}
	defer at.Close()
	if _, err := rt.api.ContainerStart(ctx, created.ID, client.ContainerStartOptions{}); err != nil {
		return fmt.Errorf("start container: %w", err)
	}
	_ = at.Conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	if _, err := io.WriteString(at.Conn, p.line(key)); err != nil {
		return fmt.Errorf("hand over the key: %w", err)
	}
	if err := at.CloseWrite(); err != nil {
		return fmt.Errorf("hand over the key: %w", err)
	}
	return nil
}

func (rt *Runtime) removeTunnelContainer(ctx context.Context, name string) error {
	if _, err := rt.api.ContainerInspect(ctx, name, client.ContainerInspectOptions{}); err != nil {
		if isNotFound(err) {
			return nil
		}
		return err
	}
	wait := tunnelStop
	_, _ = rt.api.ContainerStop(ctx, name, client.ContainerStopOptions{Timeout: &wait})
	if _, err := rt.api.ContainerRemove(ctx, name, client.ContainerRemoveOptions{Force: true, RemoveVolumes: true}); err != nil && !isNotFound(err) {
		return fmt.Errorf("remove container: %w", err)
	}
	return nil
}

// StopTunnel stops the program and removes what was made for it, except the
// image.
func (rt *Runtime) StopTunnel(ctx context.Context, provider string) error {
	if _, ok := tunnelPrograms[provider]; !ok {
		return errNoTunnel
	}
	rt.tunnelMu.Lock()
	defer rt.tunnelMu.Unlock()
	name := tunnelName(provider)
	if err := rt.removeTunnelContainer(ctx, name); err != nil {
		return err
	}
	if _, err := rt.api.NetworkRemove(ctx, name, client.NetworkRemoveOptions{}); err != nil && !isNotFound(err) {
		return fmt.Errorf("remove network: %w", err)
	}
	return nil
}

// Tunnel tells whether the program runs and what it said last.
func (rt *Runtime) Tunnel(ctx context.Context, provider string) (*agentv1.GetTunnelResponse, error) {
	p, ok := tunnelPrograms[provider]
	if !ok {
		return nil, errNoTunnel
	}
	_, digest, _ := strings.Cut(p.image, "@")
	out := &agentv1.GetTunnelResponse{Digest: digest}
	name := tunnelName(provider)
	res, err := rt.api.ContainerInspect(ctx, name, client.ContainerInspectOptions{})
	if err != nil {
		if isNotFound(err) {
			return out, nil
		}
		return nil, err
	}
	if st := res.Container.State; st != nil {
		out.Running = st.Running
		if t, err := time.Parse(time.RFC3339Nano, st.StartedAt); err == nil && t.Unix() > 0 {
			out.StartedAtUnix = t.Unix()
		}
	}
	logs, err := rt.api.ContainerLogs(ctx, name, client.ContainerLogsOptions{ShowStdout: true, ShowStderr: true, Tail: fmt.Sprint(tunnelLogLines)})
	if err != nil {
		return out, nil //nolint:nilerr // the log is extra
	}
	defer func() { _ = logs.Close() }()
	pr, pw := io.Pipe()
	go func() {
		_, err := stdcopy.StdCopy(pw, pw, logs)
		_ = pw.CloseWithError(err)
	}()
	sc := bufio.NewScanner(pr)
	for sc.Scan() {
		out.Log = append(out.Log, strings.ToValidUTF8(strings.TrimSpace(sc.Text()), "?"))
	}
	_ = pr.Close()
	return out, nil
}

// ---- RPCs ----

func tunnelErr(err error) error {
	if errors.Is(err, errNoTunnel) {
		return connect.NewError(connect.CodeInvalidArgument, err)
	}
	return rpcErr(err)
}

// PrepareTunnel implements AgentService.PrepareTunnel.
func (a *Agent) PrepareTunnel(ctx context.Context, r *connect.Request[agentv1.PrepareTunnelRequest]) (*connect.Response[agentv1.PrepareTunnelResponse], error) {
	rt, err := a.runtime()
	if err != nil {
		return nil, err
	}
	addr, err := rt.PrepareTunnel(ctx, r.Msg.GetProvider())
	if err != nil {
		return nil, tunnelErr(err)
	}
	return connect.NewResponse(&agentv1.PrepareTunnelResponse{HostAddress: addr}), nil
}

// StartTunnel implements AgentService.StartTunnel.
func (a *Agent) StartTunnel(ctx context.Context, r *connect.Request[agentv1.StartTunnelRequest]) (*connect.Response[agentv1.StartTunnelResponse], error) {
	rt, err := a.runtime()
	if err != nil {
		return nil, err
	}
	if err := rt.StartTunnel(ctx, r.Msg.GetProvider(), r.Msg.GetKey()); err != nil {
		return nil, tunnelErr(err)
	}
	return connect.NewResponse(&agentv1.StartTunnelResponse{}), nil
}

// StopTunnel implements AgentService.StopTunnel.
func (a *Agent) StopTunnel(ctx context.Context, r *connect.Request[agentv1.StopTunnelRequest]) (*connect.Response[agentv1.StopTunnelResponse], error) {
	rt, err := a.runtime()
	if err != nil {
		return nil, err
	}
	if err := rt.StopTunnel(ctx, r.Msg.GetProvider()); err != nil {
		return nil, tunnelErr(err)
	}
	return connect.NewResponse(&agentv1.StopTunnelResponse{}), nil
}

// GetTunnel implements AgentService.GetTunnel.
func (a *Agent) GetTunnel(ctx context.Context, r *connect.Request[agentv1.GetTunnelRequest]) (*connect.Response[agentv1.GetTunnelResponse], error) {
	rt, err := a.runtime()
	if err != nil {
		return nil, err
	}
	t, err := rt.Tunnel(ctx, r.Msg.GetProvider())
	if err != nil {
		return nil, tunnelErr(err)
	}
	return connect.NewResponse(t), nil
}
