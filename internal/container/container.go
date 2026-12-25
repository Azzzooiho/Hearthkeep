// SPDX-License-Identifier: AGPL-3.0-or-later

// Package container is what is different when the panel itself runs in a
// Docker container instead of being installed as a Debian package: dropping
// root at the start, finding out where its folders are on the host, and
// updating by replacing its own container.
package container

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"strings"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

// envActive is set in the image.
const envActive = "HEARTHKEEP_CONTAINER"

// SocketPath is where the image expects the Docker socket.
const SocketPath = "/var/run/docker.sock"

// Active reports whether this process runs from Hearthkeep's own image.
func Active() bool { return os.Getenv(envActive) == "1" }

// Self is the container this process runs in.
type Self struct {
	api *client.Client
	// mountinfo is /proc/self/mountinfo; tests replace it.
	mountinfo string
}

// NewSelf returns the running container, as seen through api.
func NewSelf(api *client.Client) *Self {
	return &Self{api: api, mountinfo: "/proc/self/mountinfo"}
}

type mountLine struct{ root, target string }

func mounts(file string) ([]mountLine, error) {
	b, err := os.ReadFile(file) //nolint:gosec // /proc/self/mountinfo
	if err != nil {
		return nil, err
	}
	var out []mountLine
	for l := range strings.Lines(string(b)) {
		// id parent major:minor root target …
		if f := strings.Fields(l); len(f) > 5 {
			out = append(out, mountLine{root: f[3], target: f[4]})
		}
	}
	return out, nil
}

// id finds the container's ID. With host networking the host name says
// nothing, but Docker mounts a few files from the container's own folder.
func (s *Self) id() (string, error) {
	ms, err := mounts(s.mountinfo)
	if err != nil {
		return "", err
	}
	for _, m := range ms {
		if m.target != "/etc/hostname" && m.target != "/etc/resolv.conf" && m.target != "/etc/hosts" {
			continue
		}
		if _, rest, ok := strings.Cut(m.root, "/containers/"); ok {
			if id, _, _ := strings.Cut(rest, "/"); len(id) == 64 {
				return id, nil
			}
		}
	}
	return "", errors.New("could not find out which container the panel runs in; it has to be started with Docker")
}

func (s *Self) inspect(ctx context.Context) (container.InspectResponse, error) {
	id, err := s.id()
	if err != nil {
		return container.InspectResponse{}, err
	}
	res, err := s.api.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
	return res.Container, err
}

// HostPath turns a path in this container into the same folder's path on
// the host. Docker needs that one to give the folder to a game's container.
func (s *Self) HostPath(ctx context.Context, p string) (string, error) {
	c, err := s.inspect(ctx)
	if err != nil {
		return "", err
	}
	return hostPath(c.Mounts, p)
}

func hostPath(ms []container.MountPoint, p string) (string, error) {
	p = path.Clean(p)
	best, src := "", ""
	for _, m := range ms {
		d := path.Clean(m.Destination)
		if (p == d || strings.HasPrefix(p, strings.TrimSuffix(d, "/")+"/")) && len(d) > len(best) {
			best, src = d, m.Source
		}
	}
	if best == "" || src == "" {
		return "", fmt.Errorf("%s is not a folder of the host: compose.yaml has to list it under volumes", p)
	}
	return path.Join(src, strings.TrimPrefix(p, best)), nil
}

// Check finds mistakes in compose.yaml that would lose data or keep
// players out. A Docker that does not answer is not one: the panel starts
// and says so on its own pages.
func (s *Self) Check(ctx context.Context, dataDir string) error {
	c, err := s.inspect(ctx)
	if client.IsErrConnectionFailed(err) || errors.Is(err, os.ErrPermission) {
		return nil
	}
	if err != nil {
		return err
	}
	if c.HostConfig == nil || !c.HostConfig.NetworkMode.IsHost() {
		return errors.New("compose.yaml has to say \"network_mode: host\": without it the panel cannot reach the game servers")
	}
	if _, err := hostPath(c.Mounts, dataDir); err != nil {
		return fmt.Errorf("worlds and settings would be lost with the container: %w", err)
	}
	return nil
}

// OwnDisk reports whether dir is where a whole disk is mounted, and not
// just a folder of the host's system disk.
func (s *Self) OwnDisk(dir string) bool {
	ms, err := mounts(s.mountinfo)
	if err != nil {
		return false
	}
	own := false
	for _, m := range ms {
		if m.target == dir {
			own = m.root == "/" // the last one is on top
		}
	}
	return own
}
