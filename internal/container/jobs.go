// SPDX-License-Identifier: AGPL-3.0-or-later

package container

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/client"

	"github.com/azzzooiho/hearthkeep/internal/config"
	"github.com/azzzooiho/hearthkeep/internal/helper"
	"github.com/azzzooiho/hearthkeep/internal/hostcheck"
	"github.com/azzzooiho/hearthkeep/internal/netinfo"
)

// JobCommand is the command of a helper container: one that does a single
// job for the machine and is gone again. It never gets the Docker socket or
// the panel's folders, and only the firewall job has a right at all: to
// change the network. So nothing with rights over the machine keeps running,
// and the helper is always as new as the panel.
const JobCommand = "container-job"

const (
	jobGate     = "gate"
	jobOpenGate = "open-gate"
	jobPorts    = "ports"
	jobUpdates  = "updates"

	jobLabel    = "io.hearthkeep.job"
	jobTimeout  = time.Minute
	aptTimeout  = 4 * time.Minute
	gateDir     = "/var/lib/hearthkeep-gate" // in the helper container
	aptDir      = "/work"
	maxJobReply = 4 << 20
)

// Jobs starts helper containers.
type Jobs struct {
	self *Self
	own  []int
	apt  string
	log  *slog.Logger
	mu   sync.Mutex // one at a time
}

// NewJobs returns the panel's side of the helper containers. aptDir is a
// folder of the panel that keeps the machine's lists of software.
func NewJobs(self *Self, cfg config.Config, aptDir string, log *slog.Logger) *Jobs {
	return &Jobs{self: self, own: cfg.OwnPorts(), apt: aptDir, log: log}
}

type gateJob struct {
	Request  helper.GateRequest `json:"request"`
	OwnPorts []int              `json:"ownPorts"`
}

// jobReply is what a helper container prints.
type jobReply struct {
	Gate    *helper.GateState  `json:"gate,omitempty"`
	Ports   []hostcheck.Port   `json:"ports,omitempty"`
	Updates []hostcheck.Update `json:"updates,omitempty"`
	// NoApt is hostcheck.ErrNoApt.
	NoApt bool `json:"noApt,omitempty"`
	// Refused is a reason for the owner, Error one for the log.
	Refused string `json:"refused,omitempty"`
	Error   string `json:"error,omitempty"`
}

type refusal string

func (r refusal) Error() string         { return string(r) }
func (r refusal) HelperMessage() string { return string(r) }

// Gate reads or sets Hearthkeep's own firewall rules.
func (j *Jobs) Gate(ctx context.Context, r helper.GateRequest) (helper.GateState, error) {
	b, err := json.Marshal(gateJob{r, j.own})
	if err != nil {
		return helper.GateState{}, err
	}
	// Finish even when whoever asked hangs up half-way.
	rep, err := j.run(context.WithoutCancel(ctx), jobTimeout, j.gate(jobGate, string(b)))
	if err != nil {
		return helper.GateState{}, err
	}
	if rep.Gate == nil {
		return helper.GateState{}, errors.New("the helper container gave no answer")
	}
	return *rep.Gate, nil
}

// OpenGate removes the rules, now and for good, and what was kept of them.
func (j *Jobs) OpenGate(ctx context.Context) error {
	if _, err := j.run(ctx, jobTimeout, j.gate(jobOpenGate)); err != nil {
		return err
	}
	name, err := j.volume(ctx)
	if err != nil {
		return err
	}
	_, err = j.self.api.VolumeRemove(ctx, name, client.VolumeRemoveOptions{})
	return err
}

func (j *Jobs) gate(args ...string) job {
	return job{args: args, caps: []string{"NET_ADMIN"}, keep: true}
}

// Ports lists the machine's open ports and which program or container
// opened them. Docker shows the names only to a container that sees the
// machine's own control groups.
func (j *Jobs) Ports(ctx context.Context) ([]hostcheck.Port, error) {
	rep, err := j.run(ctx, jobTimeout, job{args: []string{jobPorts}, user: "65534:65534", cgroups: true})
	return rep.Ports, err
}

// HostUpdates asks the machine's own software sources which updates wait.
func (j *Jobs) HostUpdates(ctx context.Context) ([]hostcheck.Update, error) {
	if err := os.MkdirAll(j.apt, 0o750); err != nil {
		return nil, err
	}
	src, err := j.self.HostPath(ctx, j.apt)
	if err != nil {
		return nil, err
	}
	rep, err := j.run(ctx, aptTimeout, job{
		args: []string{jobUpdates}, user: fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()),
		mounts: append([]mount.Mount{{Type: mount.TypeBind, Source: src, Target: aptDir}}, aptMounts()...),
	})
	if errdefs.IsInvalidArgument(err) || rep.NoApt { // it lacks one of the folders
		return nil, hostcheck.ErrNoApt
	}
	return rep.Updates, err
}

// aptMounts puts the machine's own list of programs and sources, to read
// only, where apt looks for them.
func aptMounts() []mount.Mount {
	var out []mount.Mount
	for _, d := range []string{"/etc/apt", "/var/lib/dpkg", "/usr/share/keyrings"} {
		out = append(out, mount.Mount{Type: mount.TypeBind, Source: d, Target: d, ReadOnly: true})
	}
	return out
}

type job struct {
	args    []string
	user    string // root when empty
	caps    []string
	mounts  []mount.Mount
	cgroups bool // see the machine's control groups
	keep    bool // needs the folder that outlives it
}

// volume is where the firewall job remembers its rules.
func (j *Jobs) volume(ctx context.Context) (string, error) {
	c, err := j.self.inspect(ctx)
	if err != nil {
		return "", err
	}
	return strings.TrimPrefix(c.Name, "/") + "-firewall", nil
}

// proxyEnv is how the owner told the panel to reach the internet.
func proxyEnv() []string {
	var out []string
	for _, n := range []string{"HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "no_proxy"} {
		if v, ok := os.LookupEnv(n); ok {
			out = append(out, n+"="+v)
		}
	}
	return out
}

func (j *Jobs) run(ctx context.Context, limit time.Duration, jb job) (jobReply, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	var rep jobReply
	api := j.self.api
	c, err := j.self.inspect(ctx)
	if err != nil {
		return rep, err
	}
	if jb.keep {
		name, err := j.volume(ctx)
		if err != nil {
			return rep, err
		}
		jb.mounts = append(jb.mounts, mount.Mount{Type: mount.TypeVolume, Source: name, Target: gateDir})
	}
	j.clean(ctx, c.ID)
	pids := int64(128)
	hc := &container.HostConfig{
		NetworkMode: "host", ReadonlyRootfs: true, CapDrop: []string{"ALL"}, CapAdd: jb.caps,
		SecurityOpt: []string{"no-new-privileges:true"}, Mounts: jb.mounts, Tmpfs: map[string]string{"/tmp": ""},
		Resources:     container.Resources{Memory: 512 << 20, PidsLimit: &pids},
		RestartPolicy: container.RestartPolicy{Name: container.RestartPolicyDisabled},
	}
	if jb.cgroups {
		hc.CgroupnsMode = container.CgroupnsModeHost
	}
	res, err := api.ContainerCreate(ctx, client.ContainerCreateOptions{HostConfig: hc, Config: &container.Config{
		Image: c.Image, Entrypoint: []string{"/usr/bin/hearthkeep"}, Cmd: append([]string{JobCommand}, jb.args...), User: jb.user, Env: proxyEnv(),
		Labels:      map[string]string{jobLabel: c.ID},
		Healthcheck: &container.HealthConfig{Test: []string{"NONE"}},
	}})
	if err != nil {
		return rep, err
	}
	defer func() { //nolint:contextcheck // also when the time was up
		rctx, stop := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
		defer stop()
		if _, err := api.ContainerRemove(rctx, res.ID, client.ContainerRemoveOptions{Force: true}); err != nil {
			j.log.Warn("a helper container was not removed", "err", err)
		}
	}()
	wait := api.ContainerWait(ctx, res.ID, client.ContainerWaitOptions{Condition: container.WaitConditionNextExit})
	if _, err := api.ContainerStart(ctx, res.ID, client.ContainerStartOptions{}); err != nil {
		return rep, err
	}
	select {
	case err := <-wait.Error:
		return rep, err
	case <-wait.Result:
	}
	logs, err := api.ContainerLogs(ctx, res.ID, client.ContainerLogsOptions{ShowStdout: true, ShowStderr: true})
	if err != nil {
		return rep, err
	}
	defer func() { _ = logs.Close() }()
	var out, errs bytes.Buffer
	_, _ = stdcopy.StdCopy(&out, &errs, io.LimitReader(logs, maxJobReply))
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		return rep, fmt.Errorf("the helper container failed: %s", lastLine(errs.String()))
	}
	switch {
	case rep.Refused != "":
		return rep, refusal(rep.Refused)
	case rep.Error != "":
		return rep, errors.New(rep.Error)
	}
	return rep, nil
}

func lastLine(s string) string {
	s = strings.TrimSpace(s)
	return s[strings.LastIndexByte(s, '\n')+1:]
}

// clean removes helper containers that a stopped panel left behind.
func (j *Jobs) clean(ctx context.Context, panel string) {
	res, err := j.self.api.ContainerList(ctx, client.ContainerListOptions{All: true, Filters: client.Filters{}.Add("label", jobLabel+"="+panel)})
	if err != nil {
		return
	}
	for _, c := range res.Items {
		_, _ = j.self.api.ContainerRemove(ctx, c.ID, client.ContainerRemoveOptions{Force: true})
	}
}

// RunJob is the body of a helper container.
func RunJob(ctx context.Context, args []string, out io.Writer, log *slog.Logger) error {
	rep, err := doJob(ctx, args, helper.New(gateDir, "", helper.Debian{}, log))
	if err != nil {
		var said interface{ HelperMessage() string }
		switch {
		case errors.Is(err, hostcheck.ErrNoApt):
			rep.NoApt = true
		case errors.As(err, &said):
			rep.Refused = said.HelperMessage()
		default:
			rep.Error = err.Error()
		}
	}
	return json.NewEncoder(out).Encode(rep)
}

func doJob(ctx context.Context, args []string, h *helper.Helper) (rep jobReply, err error) {
	if len(args) == 0 {
		return rep, errors.New("this command is for the panel itself")
	}
	switch args[0] {
	case jobGate:
		var g gateJob
		if len(args) != 2 {
			return rep, errors.New("no request")
		}
		if err := json.Unmarshal([]byte(args[1]), &g); err != nil {
			return rep, err
		}
		h.OwnPorts = g.OwnPorts
		st, err := h.GateHere(ctx, g.Request, netinfo.ReadNeighbourhood())
		rep.Gate = &st
		return rep, err
	case jobOpenGate:
		return rep, h.OpenGate(ctx)
	case jobPorts:
		rep.Ports, err = hostcheck.Ports("/sys/fs/cgroup")
	case jobUpdates:
		rep.Updates, err = hostcheck.Updates(ctx, aptDir)
	default:
		return rep, fmt.Errorf("unknown job %q", args[0])
	}
	return rep, err
}
