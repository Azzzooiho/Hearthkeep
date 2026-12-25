// SPDX-License-Identifier: AGPL-3.0-or-later

// Package dockerx wraps the Docker Engine client for the node agent.
package dockerx

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/moby/moby/client"
)

// Client is a thin wrapper around the Docker Engine API client.
type Client struct {
	api *client.Client
}

// Info summarises the Docker engine.
type Info struct {
	Reachable         bool
	Error             string
	ServerVersion     string
	APIVersion        string
	StorageDriver     string
	CgroupDriver      string
	CgroupVersion     string
	Rootless          bool
	ContainersRunning int
	OSName            string // the operating system Docker runs on
}

// New connects to host (empty means DOCKER_HOST or the default socket).
// The connection is lazy: New does not fail if the daemon is down.
func New(host string) (*Client, error) {
	opts := []client.Opt{client.FromEnv}
	if host != "" {
		opts = append(opts, client.WithHost(host))
	}
	api, err := client.New(opts...)
	if err != nil {
		return nil, err
	}
	return &Client{api: api}, nil
}

// API exposes the underlying client for agent subsystems.
func (c *Client) API() *client.Client { return c.api }

// Close releases the client's resources.
func (c *Client) Close() error { return c.api.Close() }

// Info queries the daemon, with a short timeout so a hung daemon does not
// block the caller.
func (c *Client) Info(ctx context.Context) Info {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	res, err := c.api.Info(ctx, client.InfoOptions{})
	if err != nil {
		return Info{Error: friendlyError(err)}
	}
	in := res.Info
	out := Info{
		Reachable:         true,
		ServerVersion:     in.ServerVersion,
		OSName:            in.OperatingSystem,
		StorageDriver:     in.Driver,
		CgroupDriver:      in.CgroupDriver,
		CgroupVersion:     in.CgroupVersion,
		ContainersRunning: in.ContainersRunning,
		Rootless:          slices.ContainsFunc(in.SecurityOptions, func(s string) bool { return strings.Contains(s, "rootless") }),
	}
	if v, err := c.api.ServerVersion(ctx, client.ServerVersionOptions{}); err == nil {
		out.APIVersion = v.APIVersion
	}
	return out
}

func friendlyError(err error) string {
	msg := err.Error()
	switch {
	case strings.Contains(msg, "permission denied"):
		return "permission denied on the Docker socket: add the hearthkeep user to the docker group (" + msg + ")"
	case strings.Contains(msg, "no such file or directory"), strings.Contains(msg, "connection refused"):
		return "Docker daemon is not running or not installed (" + msg + ")"
	default:
		return msg
	}
}

// Labels set on every container the panel creates.
const (
	// LabelManaged marks a container as managed by Hearthkeep.
	LabelManaged = "io.hearthkeep.managed"
	// LabelInstance holds the instance ID.
	LabelInstance = "io.hearthkeep.instance"
	// LabelNode holds the node ID.
	LabelNode = "io.hearthkeep.node"
)

// RemoveManagedContainers force-removes every container carrying
// LabelManaged, running or not. It returns how many were removed.
func (c *Client) RemoveManagedContainers(ctx context.Context) (int, error) {
	res, err := c.api.ContainerList(ctx, client.ContainerListOptions{
		All:     true,
		Filters: client.Filters{}.Add("label", LabelManaged+"=true"),
	})
	if err != nil {
		return 0, err
	}
	n := 0
	for _, ct := range res.Items {
		if _, err := c.api.ContainerRemove(ctx, ct.ID, client.ContainerRemoveOptions{Force: true}); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}
