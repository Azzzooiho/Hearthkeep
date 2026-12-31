// SPDX-License-Identifier: AGPL-3.0-or-later

package container

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"

	"github.com/azzzooiho/hearthkeep/internal/config"
	"github.com/azzzooiho/hearthkeep/internal/helper"
	"github.com/azzzooiho/hearthkeep/internal/release"
	"github.com/azzzooiho/hearthkeep/internal/version"
)

// UpdateCommand is the command of the short-lived container that replaces
// the panel's container.
const UpdateCommand = "container-update"

const (
	envPanel   = "HEARTHKEEP_UPDATE_PANEL"   // the panel container's name
	envRestart = "HEARTHKEEP_UPDATE_RESTART" // its restart policy

	updaterSuffix = "-updater"
	oldSuffix     = "-old"
	floatingTag   = ":latest"

	titleLabel   = "org.opencontainers.image.title"
	versionLabel = "org.opencontainers.image.version"
	imageTitle   = "hearthkeep"

	composeLabels     = "com.docker.compose."
	composeImageLabel = "com.docker.compose.image"
)

const repairHint = "Run \"docker compose up -d --force-recreate\" in the folder with compose.yaml to repair the panel."

var imageRef = regexp.MustCompile(`^[a-z0-9.:-]{1,100}(/[a-z0-9._-]{1,100}){1,4}@sha256:[0-9a-f]{64}$`)

// New returns the helper that carries out updates. Its steps (check the
// signature, copy the database, install, watch, go back) are those of the
// packaged install; only what "install" means is different.
func newHelper(cfg config.Config, cfgPath string, s *system) *helper.Helper {
	h := helper.New(filepath.Join(cfg.DataDir, "updater"), cfg.DataDir, s, s.log)
	h.File, h.RepairHint = release.ImageFile, repairHint
	s.cfgPath = cfgPath
	return h
}

// Updates installs updates from inside the panel's container. It takes the
// place of the client of the root helper.
type Updates struct {
	h *helper.Helper
	s *system
}

// NewUpdates returns the panel's side of updating.
func NewUpdates(self *Self, cfg config.Config, log *slog.Logger) *Updates {
	s := &system{self: self, api: self.api, log: log}
	return &Updates{h: newHelper(cfg, "", s), s: s}
}

// UpdateStatus returns the last update's state, or why updating from the
// panel cannot work with this container.
func (u *Updates) UpdateStatus(ctx context.Context) (helper.Status, error) {
	c, err := u.s.self.inspect(ctx)
	if err != nil {
		return helper.Status{}, fmt.Errorf("the panel could not look at its own container: %w", err)
	}
	if !strings.HasSuffix(c.Config.Image, floatingTag) {
		return helper.Status{}, fmt.Errorf("compose.yaml asks for one fixed version (%s); let the image name end in %q", c.Config.Image, floatingTag)
	}
	return u.h.Status(ctx)
}

// Update checks a downloaded release, fetches its image and starts
// replacing the container.
func (u *Updates) Update(ctx context.Context, r helper.UpdateRequest) (helper.State, error) {
	if err := os.MkdirAll(u.h.Dir, 0o700); err != nil {
		return helper.State{}, err
	}
	return u.h.Prepare(ctx, r)
}

// Clean removes images of earlier versions that nothing uses any more.
func (u *Updates) Clean(ctx context.Context) {
	f := client.Filters{}.Add("dangling", "true").Add("label", titleLabel+"="+imageTitle)
	if _, err := u.s.api.ImagePrune(ctx, client.ImagePruneOptions{Filters: f}); err != nil {
		u.s.log.Warn("old images were not removed", "err", err)
	}
}

// Apply is the body of the updater container. Docker starts that container
// again after a power cut, and Apply then puts the old version back.
func Apply(ctx context.Context, api *client.Client, cfg config.Config, cfgPath string, log *slog.Logger) error {
	name := os.Getenv(envPanel)
	if name == "" {
		return errors.New("this command is for the panel itself: use \"Update now\" on the About page")
	}
	s := &system{self: NewSelf(api), api: api, log: log, panel: name}
	err := newHelper(cfg, cfgPath, s).Apply(ctx)
	// Done, one way or the other: this container must not start again.
	if id, ierr := s.self.id(); ierr == nil {
		_, ierr = api.ContainerRemove(ctx, id, client.ContainerRemoveOptions{Force: true})
		err = errors.Join(err, ierr)
	}
	return err
}

// system is helper.System for a panel in a container. "Packages" are small
// files with the name and digest of an image.
type system struct {
	self    *Self
	api     *client.Client
	log     *slog.Logger
	cfgPath string
	// panel is the panel container's name; set in the updater.
	panel string
}

var (
	_ helper.System = (*system)(nil)
	_ helper.Undoer = (*system)(nil)
)

// Installed implements helper.System.
func (*system) Installed(context.Context) (string, error) {
	return release.DebVersion(version.Version), nil
}

// Older implements helper.System.
func (*system) Older(ctx context.Context, a, b string) bool { return helper.Debian{}.Older(ctx, a, b) }

func readRef(file string) (string, error) {
	b, err := os.ReadFile(file) //nolint:gosec // the updater's own folder
	if err != nil {
		return "", err
	}
	ref := strings.TrimSpace(string(b))
	if !imageRef.MatchString(ref) {
		return "", errors.New("the release does not name a container image")
	}
	return ref, nil
}

// PackageInfo implements helper.System. It downloads the image, while the
// panel still runs. Docker checks the content against the digest.
func (s *system) PackageInfo(ctx context.Context, file string) (name, ver, arch string, err error) {
	ref, err := readRef(file)
	if err != nil {
		return "", "", "", err
	}
	img, err := s.api.ImageInspect(ctx, ref)
	if errdefs.IsNotFound(err) {
		if err := s.pull(ctx, ref); err != nil {
			return "", "", "", err
		}
		img, err = s.api.ImageInspect(ctx, ref)
	}
	if err != nil {
		return "", "", "", err
	}
	if img.Config == nil {
		return "", "", "", errors.New("the image has no description")
	}
	l := img.Config.Labels
	return l[titleLabel], release.DebVersion(l[versionLabel]), img.Architecture, nil
}

type imageError struct{ err error }

func (e imageError) Error() string         { return "download the image: " + e.err.Error() }
func (e imageError) Unwrap() error         { return e.err }
func (e imageError) HelperMessage() string { return "the new version's image could not be downloaded" }

func (s *system) pull(ctx context.Context, ref string) error {
	resp, err := s.api.ImagePull(ctx, ref, client.ImagePullOptions{})
	if err != nil {
		return imageError{err}
	}
	defer func() { _ = resp.Close() }()
	if err := resp.Wait(ctx); err != nil {
		return imageError{err}
	}
	return nil
}

// Repair implements helper.System; a container is never half installed.
func (*system) Repair(context.Context) {}

// StartUpdate implements helper.System: it starts the updater, a container
// of the version that runs now with the same folders and rights.
func (s *system) StartUpdate(ctx context.Context) error {
	c, err := s.self.inspect(ctx)
	if err != nil {
		return err
	}
	name := strings.TrimPrefix(c.Name, "/")
	if err := s.remove(ctx, name+updaterSuffix); err != nil {
		return err
	}
	hc := *c.HostConfig
	policy := hc.RestartPolicy.Name
	hc.RestartPolicy = container.RestartPolicy{Name: container.RestartPolicyUnlessStopped}
	cfg := *c.Config
	cfg.Hostname, cfg.Image, cfg.Cmd = "", c.Image, []string{UpdateCommand}
	cfg.Healthcheck = &container.HealthConfig{Test: []string{"NONE"}}
	cfg.Env = append(slices.Clone(cfg.Env), envPanel+"="+name, envRestart+"="+string(policy))
	cfg.Labels = map[string]string{}
	for k, v := range c.Config.Labels {
		// Compose would take it for a second panel.
		if !strings.HasPrefix(k, composeLabels) {
			cfg.Labels[k] = v
		}
	}
	res, err := s.api.ContainerCreate(ctx, client.ContainerCreateOptions{Name: name + updaterSuffix, Config: &cfg, HostConfig: &hc})
	if err != nil {
		return err
	}
	_, err = s.api.ContainerStart(ctx, res.ID, client.ContainerStartOptions{})
	return err
}

func (s *system) remove(ctx context.Context, name string) error {
	_, err := s.api.ContainerRemove(ctx, name, client.ContainerRemoveOptions{Force: true})
	if errdefs.IsNotFound(err) {
		return nil
	}
	return err
}

func (s *system) get(ctx context.Context, name string) (container.InspectResponse, error) {
	res, err := s.api.ContainerInspect(ctx, name, client.ContainerInspectOptions{})
	return res.Container, err
}

func (s *system) setRestart(ctx context.Context, name string, p container.RestartPolicyMode) error {
	_, err := s.api.ContainerUpdate(ctx, name, client.ContainerUpdateOptions{RestartPolicy: &container.RestartPolicy{Name: p}})
	return err
}

// Install implements helper.System: the panel's container steps aside,
// stopped, and a new one from the new image takes its name and settings.
func (s *system) Install(ctx context.Context, file string) error {
	ref, err := readRef(file)
	if err != nil {
		return err
	}
	img, err := s.api.ImageInspect(ctx, ref)
	if err != nil {
		return err
	}
	old, err := s.get(ctx, s.panel)
	if err != nil {
		return err
	}
	was, err := s.api.ImageInspect(ctx, old.Image)
	if err != nil {
		return err
	}
	if was.Config == nil {
		return errors.New("the running image has no description")
	}
	if err := s.remove(ctx, s.panel+oldSuffix); err != nil {
		return err
	}
	// It must not come back by itself next to the new one.
	if err := s.setRestart(ctx, s.panel, container.RestartPolicyDisabled); err != nil {
		return err
	}
	if _, err := s.api.ContainerRename(ctx, s.panel, client.ContainerRenameOptions{NewName: s.panel + oldSuffix}); err != nil {
		return err
	}
	// "docker compose up" then finds the new version under the name in
	// compose.yaml, and leaves it alone.
	if _, err := s.api.ImageTag(ctx, client.ImageTagOptions{Source: img.ID, Target: old.Config.Image}); err != nil {
		return err
	}
	cfg := ownSettings(*old.Config, imageDefaults{
		Env: was.Config.Env, Labels: was.Config.Labels, Entrypoint: was.Config.Entrypoint, Cmd: was.Config.Cmd,
		WorkingDir: was.Config.WorkingDir, User: was.Config.User, StopSignal: was.Config.StopSignal,
	})
	if label, ok := cfg.Labels[composeImageLabel]; ok {
		cfg.Labels[composeImageLabel] = composeID(label,
			imageIDs{was.ID, s.machineID(ctx, old.Image, was.ID)}, imageIDs{img.ID, s.machineID(ctx, ref, img.ID)})
	}
	_, err = s.api.ContainerCreate(ctx, client.ContainerCreateOptions{Name: s.panel, Config: &cfg, HostConfig: old.HostConfig})
	return err
}

// imageIDs are the two names Docker has for an image that comes with more than
// the program (such as its build record): one for all of it, and one for only
// the part for this kind of machine. Otherwise both are the same.
type imageIDs struct{ all, machine string }

// composeID is what this machine's Docker Compose calls the new image. Compose
// 2 uses the ID of all of it and Compose 5 that of the machine's part, so the
// label on the old container shows which one is wanted.
func composeID(label string, was, now imageIDs) string {
	if label == was.all && was.all != was.machine {
		return now.all
	}
	return now.machine
}

func (s *system) machineID(ctx context.Context, ref, id string) string {
	one, err := s.api.ImageInspect(ctx, ref, client.ImageInspectWithPlatform(&ocispec.Platform{OS: "linux", Architecture: release.Arch}))
	if err != nil {
		return id // an older Docker, which has only one ID
	}
	return one.ID
}

type imageDefaults struct {
	Env                          []string
	Labels                       map[string]string
	Entrypoint, Cmd              []string
	WorkingDir, User, StopSignal string
}

// ownSettings leaves out of a container's configuration what only came from
// its image, so that the new image's own values count.
func ownSettings(c container.Config, img imageDefaults) container.Config {
	c.Hostname, c.Healthcheck, c.ExposedPorts = "", nil, nil
	c.Env = slices.DeleteFunc(slices.Clone(c.Env), func(e string) bool { return slices.Contains(img.Env, e) })
	labels := map[string]string{}
	for k, v := range c.Labels {
		if d, ok := img.Labels[k]; !ok || d != v {
			labels[k] = v
		}
	}
	c.Labels = labels
	if slices.Equal(c.Entrypoint, img.Entrypoint) {
		c.Entrypoint = nil
	}
	if slices.Equal(c.Cmd, img.Cmd) {
		c.Cmd = nil
	}
	if c.WorkingDir == img.WorkingDir {
		c.WorkingDir = ""
	}
	if c.User == img.User {
		c.User = ""
	}
	if c.StopSignal == img.StopSignal {
		c.StopSignal = ""
	}
	return c
}

// Undo implements helper.Undoer: the old container gets its place back.
func (s *system) Undo(ctx context.Context) error {
	old, err := s.get(ctx, s.panel+oldSuffix)
	switch {
	case errdefs.IsNotFound(err):
		// It never stepped aside.
		if old, err = s.get(ctx, s.panel); err != nil {
			return err
		}
	case err != nil:
		return err
	default:
		if err := s.remove(ctx, s.panel); err != nil {
			return err
		}
		if _, err := s.api.ContainerRename(ctx, s.panel+oldSuffix, client.ContainerRenameOptions{NewName: s.panel}); err != nil {
			return err
		}
	}
	policy := container.RestartPolicyMode(os.Getenv(envRestart))
	if policy == "" {
		policy = container.RestartPolicyUnlessStopped
	}
	if err := s.setRestart(ctx, s.panel, policy); err != nil {
		return err
	}
	_, err = s.api.ImageTag(ctx, client.ImageTagOptions{Source: old.Image, Target: old.Config.Image})
	return err
}

// Commit implements helper.Undoer.
func (s *system) Commit(ctx context.Context) error { return s.remove(ctx, s.panel+oldSuffix) }

// StopPanel implements helper.System.
func (s *system) StopPanel(ctx context.Context) error {
	_, err := s.api.ContainerStop(ctx, s.panel, client.ContainerStopOptions{})
	if errdefs.IsNotFound(err) {
		return nil
	}
	return err
}

// StartPanel implements helper.System.
func (s *system) StartPanel(ctx context.Context) error {
	_, err := s.api.ContainerStart(ctx, s.panel, client.ContainerStartOptions{})
	return err
}

// Healthy implements helper.System.
func (s *system) Healthy(ctx context.Context) error {
	c, err := s.get(ctx, s.panel)
	if err != nil {
		return err
	}
	if c.State == nil || !c.State.Running || c.State.Restarting {
		return errors.New("the panel is not running")
	}
	return helper.CheckReady(ctx, s.cfgPath)
}

// Crashes implements helper.System.
func (s *system) Crashes(ctx context.Context) int {
	c, err := s.get(ctx, s.panel)
	if err != nil {
		return 0
	}
	return c.RestartCount
}

// PanelLog implements helper.System.
func (s *system) PanelLog(ctx context.Context, since time.Time) string {
	rc, err := s.api.ContainerLogs(ctx, s.panel, client.ContainerLogsOptions{
		ShowStdout: true, ShowStderr: true, Tail: "30", Since: fmt.Sprint(since.Unix()),
	})
	if err != nil {
		return ""
	}
	defer func() { _ = rc.Close() }()
	var b bytes.Buffer
	_, _ = stdcopy.StdCopy(&b, &b, io.LimitReader(rc, 1<<20))
	out := strings.TrimSpace(b.String())
	if len(out) > 4000 {
		out = "…" + strings.ToValidUTF8(out[len(out)-4000:], "")
	}
	return out
}

var errHost = errors.New("the panel runs in a container and cannot do this on the host")

// RunGate implements helper.System.
func (*system) RunGate(context.Context) error { return errHost }

// RunFirewall implements helper.System.
func (*system) RunFirewall(context.Context) error { return errHost }

// StartTailscale implements helper.System.
func (*system) StartTailscale(context.Context) error { return errHost }

// Command implements helper.System.
func (*system) Command(context.Context, string, ...string) (string, error) { return "", errHost }
