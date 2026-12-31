// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/azzzooiho/hearthkeep/internal/say"
	"github.com/azzzooiho/hearthkeep/internal/trouble"

	"connectrpc.com/connect"

	"github.com/azzzooiho/hearthkeep/internal/controller/installers/bedrock"
	"github.com/azzzooiho/hearthkeep/internal/controller/installers/download"
	"github.com/azzzooiho/hearthkeep/internal/controller/installers/minecraft"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
)

// Operation names, shown as "busy".
const (
	opInstalling = "installing"
	opStarting   = "starting"
	opStopping   = "stopping"
	opRestarting = "restarting"
	opCloning    = "cloning"
	opDeleting   = "deleting"
	// opConfiguring is over in a moment: files are being written.
	opConfiguring = "configuring"
)

// defaultPidsLimit bounds processes per game container.
const defaultPidsLimit = 4096

// CreateInput is what the creation wizard sends.
type CreateInput struct {
	Name       string
	TemplateID string
	Settings   map[string]any
	// Ports maps template port names to host ports; missing ones are
	// picked automatically.
	Ports      map[string]int
	AcceptEULA bool
	Autostart  bool
	// Modpack makes the server run a modpack, which decides the server
	// type and the versions.
	Modpack *ModpackRef
	// AcceptLowMemory installs a modpack that needs more memory than
	// there is room for.
	AcceptLowMemory bool
	// By is the username of whoever creates the instance.
	By string
	// back makes a server again from the backup disk (see copies.go).
	back *bringBack
}

func validName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 64 || strings.ContainsAny(name, "\r\n\t") {
		return "", say.Errorf("%w: the name must be 1 to 64 characters on one line", ErrInvalid)
	}
	return name, nil
}

// Create stores a new instance and starts installing it.
func (m *Manager) Create(ctx context.Context, ci CreateInput) (store.Instance, error) {
	name, err := validName(ci.Name)
	if err != nil {
		return store.Instance{}, err
	}
	t, ok := m.d.Templates.Get(ci.TemplateID)
	if !ok {
		return store.Instance{}, fmt.Errorf("%w %q", ErrUnknownTemplate, ci.TemplateID)
	}
	if t.EULA != nil && !ci.AcceptEULA {
		return store.Instance{}, ErrEULARequired
	}
	var pack *openPack
	if ci.Modpack != nil {
		if t.ID != ModpackTemplate {
			return store.Instance{}, say.Errorf("%w: modpacks are for Minecraft Java Edition", ErrInvalid)
		}
		if pack, err = m.openModpack(ctx, *ci.Modpack); err != nil {
			return store.Instance{}, err
		}
		defer pack.Close()
		p, err := m.guardModpack(ctx, pack, ci.AcceptLowMemory)
		if err != nil {
			return store.Instance{}, err
		}
		set := map[string]any{p.Memory.Setting: p.Memory.MiB}
		maps.Copy(set, ci.Settings)
		set["flavor"], set["version"], set["loader_version"] = pack.Flavor, pack.Minecraft, pack.LoaderVersion
		ci.Settings = set
	}
	vals, err := t.Apply(t.WithDefaults(nil), ci.Settings)
	if err != nil {
		return store.Instance{}, errors.Join(ErrInvalid, err)
	}
	id, pt := newID(), t
	if ci.back != nil {
		id, pt = ci.back.id, ci.back.template(t)
		ci.Ports = ci.back.ports(pt)
	}
	ports, err := m.allocatePorts(ctx, pt, ci.Ports)
	if err != nil {
		return store.Instance{}, err
	}
	in := store.Instance{
		ID: id, Name: name, TemplateID: t.ID, NodeID: "local",
		Settings: vals, Install: map[string]string{}, InstallState: store.InstallNew,
		Autostart: ci.Autostart, RestartOnCrash: true, Ports: ports,
		BackupKeepLast: store.DefaultKeepLast, BackupKeepDaily: store.DefaultKeepDaily,
	}
	if b := ci.back; b != nil && b.server.BackupKeepLast >= 1 && b.server.BackupKeepLast <= MaxKeepLast &&
		b.server.BackupKeepDaily >= 0 && b.server.BackupKeepDaily <= MaxKeepDaily {
		in.BackupKeepLast, in.BackupKeepDaily = b.server.BackupKeepLast, b.server.BackupKeepDaily
	}
	if t.EULA != nil {
		now := time.Now()
		in.EULAAcceptedAt, in.EULAAcceptedBy = &now, ci.By
	}
	sec := map[string]string{}
	for _, s := range t.Secrets {
		sec[s.Name] = randomString(s.Length)
	}
	if in.SecretsEnc, err = m.sealSecrets(in.ID, sec); err != nil {
		return store.Instance{}, err
	}
	if _, err := m.d.Agent.PrepareInstance(ctx, connect.NewRequest(&agentv1.PrepareInstanceRequest{InstanceId: in.ID})); err != nil {
		return store.Instance{}, say.Errorf("%w: prepare data directory: %w", ErrAgent, err)
	}
	if err := m.d.Store.CreateInstance(ctx, in); err != nil {
		if errors.Is(err, store.ErrPortInUse) {
			return store.Instance{}, fmt.Errorf("%w: %w", ErrPortConflict, err)
		}
		return store.Instance{}, err
	}
	if pack != nil {
		pack.meta.Pending, pack.meta.By = true, ci.By
		err := m.keepUpload(ctx, in.ID, modpackFile, pack)
		if err == nil {
			err = m.writeModpack(ctx, in.ID, modpackState, pack.meta)
		}
		if err != nil {
			m.discard(ctx, in.ID)
			return store.Instance{}, err
		}
	}
	if ci.back != nil {
		ref, err := json.Marshal(ci.back.ref)
		if err == nil {
			err = m.d.Store.SetSetting(ctx, settingBringBack+in.ID, string(ref))
		}
		if err != nil {
			m.discard(ctx, in.ID)
			return store.Instance{}, err
		}
	}
	m.d.Log.Info("instance created", "instance", in.ID, "template", t.ID, "by", ci.By)
	if err := m.Install(ctx, in.ID); err != nil {
		m.d.Log.Warn("could not start install", "instance", in.ID, "err", err)
	}
	return m.Get(ctx, in.ID)
}

// Install installs the instance or, when it is installed, updates it as
// its settings ask. It never moves an installed Minecraft server to another
// Minecraft version or server type: that needs ChangeVersion, which shows
// what happens to plugins and worlds first. The instance must be stopped.
// The install runs in the background; progress goes to the console.
func (m *Manager) Install(ctx context.Context, id string) error {
	in, t, err := m.getWithTemplate(ctx, id)
	if err != nil {
		return err
	}
	if in.InstallState == store.InstallInstalled {
		if err := m.guardVersion(ctx, in, t); err != nil {
			return err
		}
	}
	return m.installOp(ctx, in, t, installPlan{})
}

// UpdateBuild installs the newest build of the version an instance runs,
// whatever its settings ask for. Scheduled updates use it, so they never
// change the Minecraft version on their own.
func (m *Manager) UpdateBuild(ctx context.Context, id string) error {
	in, t, err := m.getWithTemplate(ctx, id)
	if err != nil {
		return err
	}
	return m.installOp(ctx, in, t, installPlan{pin: pinned(in, t)})
}

func (m *Manager) getWithTemplate(ctx context.Context, id string) (store.Instance, *templates.Template, error) {
	in, err := m.Get(ctx, id)
	if err != nil {
		return in, nil, err
	}
	t, err := m.Template(in)
	return in, t, err
}

// installPlan is what an install does besides installing the server.
type installPlan struct {
	// pin installs this instead of what the settings say.
	pin *minecraft.Request
	// change moves plugins along with a new version.
	change *versionChange
	// modpack moves the server to another version of its modpack.
	modpack *modpackChange
}

func (m *Manager) installOp(ctx context.Context, in store.Instance, t *templates.Template, plan installPlan) error {
	id := in.ID
	l, err := m.claim(id, opInstalling)
	if err != nil {
		return err
	}
	m.mu.Lock()
	isRunning := running(l.rt)
	m.mu.Unlock()
	if isRunning {
		m.release(l, "")
		return say.Errorf("%w: stop the server before updating it", ErrState)
	}
	if err := m.undoUnfinished(ctx, in); err != nil {
		m.release(l, "")
		return err
	}
	wasInstalled := in.InstallState == store.InstallInstalled
	if err := m.d.Store.SetInstallState(ctx, id, store.Installing, ""); err != nil {
		m.release(l, "")
		return err
	}
	jobCtx, cancel := context.WithCancel(m.bg())
	m.mu.Lock()
	l.cancelJob = cancel
	m.mu.Unlock()
	go func() {
		defer cancel()
		if plan.modpack != nil {
			defer plan.modpack.pack.Close()
		}
		var err error
		if wasInstalled {
			// Keep a copy of the working server before the update changes it.
			err = m.preUpdateBackup(jobCtx, in, t)
		}
		if err == nil {
			switch {
			case plan.modpack != nil:
				err = m.runModpackUpdate(jobCtx, in, t, plan.modpack)
			case plan.change != nil:
				err = m.runVersionChange(jobCtx, in, t, plan.change)
			default:
				err = m.runInstall(jobCtx, in, t, plan.pin)
			}
		}
		ctx := context.WithoutCancel(jobCtx)
		if err == nil {
			m.release(l, "")
			return
		}
		msg := err.Error()
		if errors.Is(err, context.Canceled) {
			msg = "The install was cancelled."
		}
		m.panel(ctx, id, "Install failed: "+msg)
		// People read the first line; the page keeps the rest one click away.
		if p := trouble.Words(err); p != nil {
			msg = p.Error() + ".\n" + msg
		}
		m.d.Log.Warn("install failed", "instance", id, "err", err)
		state := store.InstallFailed
		if wasInstalled {
			state = store.InstallInstalled
			msg = "The update failed: " + msg
		}
		if serr := m.d.Store.SetInstallState(ctx, id, state, msg); serr != nil {
			m.d.Log.Error("record install failure", "instance", id, "err", serr)
		}
		m.release(l, msg)
	}()
	return nil
}

func (m *Manager) runInstall(ctx context.Context, in store.Instance, t *templates.Template, pin *minecraft.Request) error {
	back, err := m.pendingBack(ctx, in.ID)
	if err != nil {
		return err
	}
	if back != nil {
		if err := m.unpackCopy(ctx, in.ID, back); err != nil {
			return err
		}
		// The version the world was last used with, not the newest.
		was := in
		was.Install = back.Install
		pin = pinned(was, t)
	}
	vals := t.WithDefaults(in.Settings)
	sec, err := m.ensureSecrets(ctx, &in, t)
	if err != nil {
		return err
	}
	ops := &installOps{m: m, id: in.ID, image: func(java int) (string, error) {
		rc := renderContext(in, vals, sec)
		rc.Install["java"] = strconv.Itoa(java)
		return renderImage(t, rc)
	}}
	var result map[string]string
	switch t.Installer {
	case "minecraft-java":
		req := minecraftRequest(vals)
		if pin != nil {
			req = *pin
		}
		res, err := minecraft.Install(ctx, m.d.Minecraft, ops, req)
		if err != nil {
			return err
		}
		result = res
		pack, err := m.ensureModpack(ctx, in)
		if err != nil {
			return err
		}
		if pack != "" {
			result[installKeyModpack] = pack
		}
	case "minecraft-bedrock":
		if m.d.Bedrock == nil {
			return say.New("the Bedrock installer is not available")
		}
		res, err := bedrock.Install(ctx, m.d.Bedrock, ops, templates.Format(vals["version"]))
		if err != nil {
			return err
		}
		result = res
	case "assettoserver":
		if m.d.AssettoServer == nil {
			return say.New("the AssettoServer installer is not available")
		}
		v, err := m.d.AssettoServer.Resolve(ctx, templates.Format(vals["version"]))
		if err != nil {
			return err
		}
		ops.Log("Using AssettoServer " + v + ".")
		result = map[string]string{"version": v}
	case "download":
		if m.d.Downloads == nil {
			return say.New("the download installer is not available")
		}
		f, err := m.d.Downloads.Resolve(ctx, t.Download, templates.Format(vals["version"]))
		if err != nil {
			return err
		}
		rc := renderContext(in, vals, sec)
		rc.Install["version"] = f.Version
		from, err := templates.Render(t.Download.From, rc)
		if err != nil {
			return fmt.Errorf("download.from: %w", err)
		}
		if err := download.Install(ctx, ops, t.Download, f, from); err != nil {
			return err
		}
		result = map[string]string{"version": f.Version}
	case "steamcmd":
		res, err := m.steamInstall(ctx, in, t, vals, ops)
		if err != nil {
			return err
		}
		result = res
	case "manual":
		// The user uploads the server files; nothing to download.
		result = map[string]string{"version": "uploaded"}
	default:
		return fmt.Errorf("unknown installer %q", t.Installer)
	}
	if err := m.writeSeedFiles(ctx, in.ID, t); err != nil {
		return err
	}
	// Fetch the container image now, so a missing image shows up here
	// rather than at the first start.
	if t.Installer != "minecraft-java" {
		rc := renderContext(in, vals, sec)
		maps.Copy(rc.Install, result)
		image, err := renderImage(t, rc)
		if err != nil {
			return fmt.Errorf("image: %w", err)
		}
		if err := m.pullImage(ctx, in.ID, image); err != nil {
			return err
		}
	}
	for i := range t.Settings {
		if s := &t.Settings[i]; s.Reinstall {
			result[requestedPrefix+s.Key] = templates.Format(vals[s.Key])
		}
	}
	in.Install = result
	// A first install writes every file-backed setting so the game starts
	// with what the wizard chose; an update keeps the files as they are.
	firstInstall := in.InstalledAt == nil && back == nil
	if err := m.writeConfig(ctx, in, t, vals, sec, firstInstall); err != nil {
		return err
	}
	if err := m.d.Store.SetInstalled(ctx, in.ID, result); err != nil {
		return err
	}
	if back != nil {
		if err := m.d.Store.DeleteSetting(ctx, settingBringBack+in.ID); err != nil {
			return err
		}
	}
	m.panel(ctx, in.ID, "Ready to start.")
	return nil
}

// Start starts an installed instance. Checks that can fail fast happen
// before it returns; the rest (image download, container start) continues
// in the background.
func (m *Manager) Start(ctx context.Context, id string) error {
	return m.start(ctx, id, false)
}

// StartAnyway starts an instance even when memory is short.
func (m *Manager) StartAnyway(ctx context.Context, id string) error {
	return m.start(ctx, id, true)
}

func (m *Manager) start(ctx context.Context, id string, force bool) error {
	in, err := m.Get(ctx, id)
	if err != nil {
		return err
	}
	if err := m.checkMaintenance(ctx, in); err != nil {
		return err
	}
	// Starting by hand clears a crash loop.
	if err := m.resetCrashes(ctx, in); err != nil {
		return err
	}
	return m.startOp(ctx, id, force)
}

// startOp starts an instance in the background; force skips the memory
// check.
func (m *Manager) startOp(ctx context.Context, id string, force bool) error {
	in, t, err := m.startable(ctx, id)
	if err != nil {
		return err
	}
	l, err := m.claim(id, opStarting)
	if err != nil {
		return err
	}
	m.mu.Lock()
	isRunning := running(l.rt)
	m.mu.Unlock()
	if isRunning {
		m.release(l, "")
		return say.Errorf("%w: the server is already running", ErrState)
	}
	if err := m.checkStartPorts(ctx, in); err != nil {
		m.release(l, "")
		return err
	}
	if !force {
		if err := m.checkMemory(ctx, in, t); err != nil {
			m.release(l, "")
			return err
		}
	}
	jobCtx, cancel := context.WithCancel(m.bg())
	m.mu.Lock()
	l.cancelJob = cancel
	m.mu.Unlock()
	go func() {
		defer cancel()
		m.finishStart(jobCtx, l, in, t)
	}()
	return nil
}

func (m *Manager) startable(ctx context.Context, id string) (store.Instance, *templates.Template, error) {
	if m.d.BeforeStart != nil && !m.isRunning(id) {
		m.d.BeforeStart(ctx, id) // may change ports, so before anything is read
	}
	in, err := m.Get(ctx, id)
	if err != nil {
		return in, nil, err
	}
	t, err := m.Template(in)
	if err != nil {
		return in, nil, err
	}
	if err := m.checkMaintenance(ctx, in); err != nil {
		return in, nil, err
	}
	if in.InstallState != store.InstallInstalled {
		return in, nil, say.Errorf("%w: install the server first", ErrState)
	}
	if t.EULA != nil && in.EULAAcceptedAt == nil {
		return in, nil, ErrEULARequired
	}
	if err := m.undoUnfinished(ctx, in); err != nil {
		return in, nil, err
	}
	if err := m.resumeSeason(ctx, id); err != nil {
		return in, nil, err
	}
	if err := m.checkRequired(ctx, in.ID, t); err != nil {
		return in, nil, err
	}
	return in, t, nil
}

// checkRequired makes sure files the game needs to start are there, such
// as server files the user uploads.
func (m *Manager) checkRequired(ctx context.Context, id string, t *templates.Template) error {
	req := slices.Clone(t.Start.Requires)
	if t.Upload != nil {
		req = append(req, t.Upload.Requires...)
	}
	var missing []string
	for _, p := range req {
		ok, err := m.exists(ctx, id, p)
		if err != nil {
			return err
		}
		if !ok && !slices.Contains(missing, p) {
			missing = append(missing, p)
		}
	}
	if len(missing) > 0 {
		return say.Errorf("%w: upload the server files first (missing: %s)", ErrState, strings.Join(missing, ", "))
	}
	return nil
}

func (m *Manager) finishStart(ctx context.Context, l *live, in store.Instance, t *templates.Template) {
	err := m.doStart(ctx, in, t)
	if err == nil {
		m.release(l, "")
		return
	}
	msg := err.Error()
	m.panel(ctx, in.ID, "Could not start the server: "+msg)
	if title, fix, ok := t.Explain([]string{msg}); ok {
		m.setProblem(context.WithoutCancel(ctx), in.ID, 0, store.Problem{Title: title, Fix: fix})
	} else {
		m.mu.Lock()
		l.problem = nil
		m.mu.Unlock()
	}
	m.d.Log.Warn("start failed", "instance", in.ID, "err", err)
	if serr := m.d.Store.SetWantRunning(context.WithoutCancel(ctx), in.ID, false); serr != nil {
		m.d.Log.Error("record start failure", "instance", in.ID, "err", serr)
	}
	m.release(l, "Could not start the server: "+msg)
}

func (m *Manager) doStart(ctx context.Context, in store.Instance, t *templates.Template) error {
	vals := t.WithDefaults(in.Settings)
	sec, err := m.ensureSecrets(ctx, &in, t)
	if err != nil {
		return err
	}
	rc := renderContext(in, vals, sec)
	if m.d.Addresses != nil {
		rc.Addresses = m.d.Addresses(ctx)
	}
	rc.Tunnel = m.tunnelInfo(ctx, in, t)
	image, err := renderImage(t, rc)
	if err != nil {
		return fmt.Errorf("image: %w", err)
	}
	cmdline, err := templates.Render(t.Start.Command, rc)
	if err != nil {
		return fmt.Errorf("start command: %w", err)
	}
	cmd, err := templates.SplitWords(cmdline)
	if err != nil {
		return fmt.Errorf("start command: %w", err)
	}
	if len(cmd) == 0 {
		return say.New("the start command is empty")
	}
	var env []string
	for k, expr := range t.Runtime.Env {
		v, err := templates.Render(expr, rc)
		if err != nil {
			return fmt.Errorf("environment %s: %w", k, err)
		}
		env = append(env, k+"="+v)
	}
	cluster := ""
	if t.Runtime.Cluster != "" {
		if cluster, err = templates.Render(t.Runtime.Cluster, rc); err != nil {
			return fmt.Errorf("cluster: %w", err)
		}
		cluster = strings.TrimSpace(cluster)
	}
	workdir := ""
	if t.Runtime.Workdir != "" {
		workdir = "/data/" + strings.TrimPrefix(t.Runtime.Workdir, "/")
	}
	var ports []*agentv1.PortBinding
	for _, p := range in.Ports {
		b := &agentv1.PortBinding{Name: p.Name, Protocol: protoOf(p.Protocol), ContainerPort: uint32(p.Port)} //nolint:gosec // validated range
		if p.Public {
			b.HostPort = uint32(p.Port) //nolint:gosec // validated range
		}
		ports = append(ports, b)
	}

	if err := m.pullImage(ctx, in.ID, image); err != nil {
		return err
	}
	if err := m.writeConfig(ctx, in, t, vals, sec, false); err != nil {
		return err
	}
	if err := m.writeTunnelConfig(ctx, in, t, rc); err != nil {
		return err
	}
	if err := m.updateCrops(ctx, in); err != nil {
		// The version that is there still works.
		m.d.Log.Warn("update the crop plugin", "instance", in.ID, "err", err)
	}
	if t.Worlds != nil {
		// A world that was uploaded but never imported.
		if err := m.removeIfThere(ctx, in.ID, worldsWork); err != nil {
			m.d.Log.Warn("remove an unused upload", "instance", in.ID, "err", err)
		}
	}
	if err := m.d.Store.SetWantRunning(ctx, in.ID, true); err != nil {
		return err
	}
	if in.Asleep {
		// Free the port for the game. From here on the server no longer
		// sleeps, even if the start fails.
		if err := m.d.Store.SetAsleep(ctx, in.ID, false); err != nil {
			return err
		}
		m.closeDoor(in.ID)
	}
	m.panel(ctx, in.ID, "Starting the server…")
	compress := in.CompressedMemory && t.Runtime.Memory.Compress
	if compress && m.compressedMemory(ctx).Size == 0 {
		m.panel(ctx, in.ID, "Compressed memory is switched on for this server, but this machine is not set up for it yet. The server starts without it. The Overview page shows how to set it up.")
	}
	res, err := m.d.Agent.StartInstance(ctx, connect.NewRequest(&agentv1.StartInstanceRequest{Spec: &agentv1.InstanceSpec{
		InstanceId:  in.ID,
		Image:       image,
		Command:     cmd,
		Env:         env,
		Workdir:     workdir,
		Ports:       ports,
		MemoryBytes: t.MemoryLimitBytes(vals),
		PidsLimit:   defaultPidsLimit,
		HostNetwork: t.Runtime.Network == templates.NetworkHost,
		Cluster:     cluster,

		CompressedMemory: compress,
	}}))
	if err != nil {
		return err
	}
	m.setRuntime(res.Msg.GetRuntime(), true)
	return nil
}

// Stop stops a running instance gracefully, killing it if it does not stop
// within the template's timeout.
func (m *Manager) Stop(ctx context.Context, id string) error {
	return m.stop(ctx, id, false)
}

// stop stops an instance. With sleep, it waits for players afterwards.
func (m *Manager) stop(ctx context.Context, id string, sleep bool) error {
	in, err := m.Get(ctx, id)
	if err != nil {
		return err
	}
	t, err := m.Template(in)
	if err != nil {
		return err
	}
	l, err := m.claim(id, opStopping)
	if err != nil {
		return err
	}
	m.cancelRestart(id)
	if err := m.d.Store.SetWantRunning(ctx, id, false); err != nil {
		m.release(l, "")
		return err
	}
	m.mu.Lock()
	isRunning := running(l.rt)
	m.mu.Unlock()
	if !isRunning {
		err := m.endSleep(ctx, in)
		m.release(l, "")
		return err
	}
	go func() {
		ctx := m.bg()
		err := m.doStop(ctx, in, t)
		msg := ""
		switch {
		case err != nil:
			msg = "Could not stop the server: " + err.Error()
			m.panel(ctx, id, msg)
		case sleep:
			if err := m.d.Store.SetAsleep(context.WithoutCancel(ctx), id, true); err != nil {
				m.d.Log.Error("record sleep", "instance", id, "err", err)
			}
			defer m.kickDoors()
		}
		m.release(l, msg)
	}()
	return nil
}

func stopTimeout(t *templates.Template) time.Duration {
	if t.Lifecycle.Stop.TimeoutSeconds > 0 {
		return time.Duration(t.Lifecycle.Stop.TimeoutSeconds) * time.Second
	}
	return 60 * time.Second
}

func (m *Manager) doStop(ctx context.Context, in store.Instance, t *templates.Template) error {
	timeout := stopTimeout(t)
	m.panel(ctx, in.ID, "Stopping the server…")
	m.holdMap(ctx, in.ID)
	cmd := t.Lifecycle.Stop.Command
	for _, b := range t.Lifecycle.Stop.Before {
		if _, err := m.rconTimeout(ctx, in, t, b, 60*time.Second); err != nil {
			m.panel(ctx, in.ID, "Could not send "+b+" over RCON: "+err.Error())
		}
	}
	if t.Console.Input == "rcon" && cmd != "" {
		// The game reads commands over RCON only: send the stop command
		// there and let the agent wait, sending SIGTERM if it times out.
		if _, err := m.rcon(ctx, in, t, cmd); err != nil {
			m.panel(ctx, in.ID, "Could not send the stop command over RCON: "+err.Error())
		}
		cmd = ""
		if m.waitStopped(ctx, in.ID, timeout) {
			return nil
		}
	}
	res, err := m.d.Agent.StopInstance(ctx, connect.NewRequest(&agentv1.StopInstanceRequest{
		InstanceId: in.ID, StopCommand: cmd, TimeoutSeconds: uint32(timeout / time.Second), //nolint:gosec // small
	}))
	if err != nil {
		return err
	}
	m.setRuntime(res.Msg.GetRuntime(), false)
	return nil
}

// waitStopped polls until the instance's container is no longer running.
func (m *Manager) waitStopped(ctx context.Context, id string, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		l := m.get(id)
		m.mu.Lock()
		r := running(l.rt)
		m.mu.Unlock()
		if !r {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(time.Second):
		}
	}
	return false
}

// Restart stops the instance if it runs, then starts it.
func (m *Manager) Restart(ctx context.Context, id string) error {
	return m.restart(ctx, id, false, nil)
}

// RestartAnyway restarts an instance even when memory is short.
func (m *Manager) RestartAnyway(ctx context.Context, id string) error {
	return m.restart(ctx, id, true, nil)
}

// restart stops and starts an instance. between runs while it is stopped;
// when that fails, the server starts anyway and the problem is shown.
func (m *Manager) restart(ctx context.Context, id string, force bool, between func(context.Context) error) error {
	in, t, err := m.startable(ctx, id)
	if err != nil {
		return err
	}
	if err := m.resetCrashes(ctx, in); err != nil {
		return err
	}
	l, err := m.claim(id, opRestarting)
	if err != nil {
		return err
	}
	if !force {
		if err := m.checkMemory(ctx, in, t); err != nil {
			m.release(l, "")
			return err
		}
	}
	go func() {
		ctx := m.bg()
		m.mu.Lock()
		isRunning := running(l.rt)
		m.mu.Unlock()
		if isRunning {
			if err := m.doStop(ctx, in, t); err != nil {
				msg := "Could not stop the server: " + err.Error()
				m.panel(ctx, id, msg)
				m.release(l, msg)
				return
			}
		}
		if between != nil {
			if err := between(ctx); err != nil {
				m.panel(ctx, id, err.Error())
				defer m.setLastError(id, err.Error())
			}
		}
		if err := m.checkStartPorts(ctx, in); err != nil {
			m.panel(ctx, id, err.Error())
			m.release(l, err.Error())
			return
		}
		m.finishStart(ctx, l, in, t)
	}()
	return nil
}

// Kill stops the instance immediately, without saving. It also cancels a
// running install or start.
func (m *Manager) Kill(ctx context.Context, id string) error {
	in, err := m.Get(ctx, id)
	if err != nil {
		return err
	}
	m.cancelRestart(id)
	if err := m.d.Store.SetWantRunning(ctx, id, false); err != nil {
		return err
	}
	l := m.get(id)
	m.mu.Lock()
	if l.cancelJob != nil && l.busy != opStopping {
		l.cancelJob()
	}
	isRunning := running(l.rt)
	m.mu.Unlock()
	if !isRunning {
		return m.endSleep(ctx, in)
	}
	m.panel(ctx, id, "Killing the server (the world is not saved)…")
	if _, err := m.d.Agent.KillInstance(ctx, connect.NewRequest(&agentv1.KillInstanceRequest{InstanceId: id})); err != nil && !isNotFound(err) {
		return fmt.Errorf("%w: %w", ErrAgent, err)
	}
	return nil
}

// Delete removes a stopped instance, its container and its files.
func (m *Manager) Delete(ctx context.Context, id string) error {
	in, err := m.Get(ctx, id)
	if err != nil {
		return err
	}
	m.cancelRestart(id)
	l := m.get(id)
	m.mu.Lock()
	if l.busy == opInstalling && l.cancelJob != nil {
		l.cancelJob()
	}
	m.mu.Unlock()
	// Give a cancelled install a moment to finish.
	for i := 0; i < 50; i++ {
		m.mu.Lock()
		b := l.busy
		m.mu.Unlock()
		if b != opInstalling {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	l, err = m.claim(id, opDeleting)
	if err != nil {
		return err
	}
	m.mu.Lock()
	isRunning := running(l.rt)
	m.mu.Unlock()
	if isRunning {
		m.release(l, "")
		return say.Errorf("%w: stop the server before deleting it", ErrState)
	}
	if err := m.endSleep(ctx, in); err != nil {
		m.release(l, "")
		return err
	}
	// Reading players' numbers opens the server's folder, which would bring
	// it back.
	m.counting.Lock()
	defer m.counting.Unlock()
	if _, err := m.d.Agent.RemoveInstance(ctx, connect.NewRequest(&agentv1.RemoveInstanceRequest{InstanceId: id, DeleteData: true, DeleteBackups: true})); err != nil && !isNotFound(err) {
		m.release(l, "")
		return say.Errorf("%w: remove container and files: %w", ErrAgent, err)
	}
	if err := m.d.Store.DeleteInstance(ctx, id); err != nil && !errors.Is(err, store.ErrNotFound) {
		m.release(l, "")
		return err
	}
	m.mu.Lock()
	if l.stopMonitor != nil {
		l.stopMonitor()
	}
	delete(m.live, id)
	delete(m.modUpdates, id)
	delete(m.lagRuns, id)
	delete(m.pregens, id)
	m.mu.Unlock()
	if err := m.d.Store.DeleteSetting(ctx, settingBringBack+id); err != nil {
		m.d.Log.Warn("forget an unfinished restore", "instance", id, "err", err)
	}
	m.portsChanged()
	m.sweepPhotos(ctx)
	m.d.Log.Info("instance deleted", "instance", id)
	return nil
}

// discard removes a server that could not be made.
func (m *Manager) discard(ctx context.Context, id string) {
	ctx = context.WithoutCancel(ctx)
	_, _ = m.d.Agent.RemoveInstance(ctx, connect.NewRequest(&agentv1.RemoveInstanceRequest{InstanceId: id, DeleteData: true}))
	_ = m.d.Store.DeleteInstance(ctx, id)
}

// Clone copies a stopped instance's files and settings into a new instance
// with its own ports and secrets.
func (m *Manager) Clone(ctx context.Context, id, name, by string) (store.Instance, error) {
	src, err := m.Get(ctx, id)
	if err != nil {
		return store.Instance{}, err
	}
	t, err := m.Template(src)
	if err != nil {
		return store.Instance{}, err
	}
	if name == "" {
		name = src.Name + " (copy)"
	}
	if name, err = validName(name); err != nil {
		return store.Instance{}, err
	}
	if src.InstallState == store.Installing {
		return store.Instance{}, say.Errorf("%w: wait for the install to finish", ErrBusy)
	}
	l, err := m.claim(id, opCloning)
	if err != nil {
		return store.Instance{}, err
	}
	defer m.release(l, "")
	m.mu.Lock()
	isRunning := running(l.rt)
	m.mu.Unlock()
	if isRunning {
		return store.Instance{}, say.Errorf("%w: stop the server before cloning it, so its files are consistent", ErrState)
	}
	// The copy has the same add-ons, so it needs the same optional ports.
	ct := *t
	ct.Ports = slices.Clone(t.Ports)
	for i := range ct.Ports {
		if slices.ContainsFunc(src.Ports, func(p store.Port) bool { return p.Name == ct.Ports[i].Name }) {
			ct.Ports[i].Optional = false
		}
	}
	ports, err := m.allocatePorts(ctx, &ct, nil)
	if err != nil {
		return store.Instance{}, err
	}
	in := src
	in.ID, in.Name, in.Ports = newID(), name, ports
	in.WantRunning, in.Autostart, in.AutoForward, in.Tunnel, in.TunnelReal, in.TunnelGeyser, in.CrashLoopAt, in.Asleep = false, false, false, false, false, false, nil, false
	if src.EULAAcceptedAt != nil {
		now := time.Now()
		in.EULAAcceptedAt, in.EULAAcceptedBy = &now, by
	}
	sec := map[string]string{}
	for _, s := range t.Secrets {
		sec[s.Name] = randomString(s.Length)
	}
	if in.SecretsEnc, err = m.sealSecrets(in.ID, sec); err != nil {
		return store.Instance{}, err
	}
	if err := m.d.Store.CreateInstance(ctx, in); err != nil {
		return store.Instance{}, err
	}
	cleanup := func() { m.discard(ctx, in.ID) }
	if _, err := m.d.Agent.CopyInstanceData(ctx, connect.NewRequest(&agentv1.CopyInstanceDataRequest{
		SourceInstanceId: src.ID, TargetInstanceId: in.ID,
	})); err != nil {
		cleanup()
		return store.Instance{}, say.Errorf("%w: copy files: %w", ErrAgent, err)
	}
	// The seasons are the original's.
	if err := m.removeIfThere(ctx, in.ID, seasonsDir); err != nil {
		cleanup()
		return store.Instance{}, err
	}
	if err := m.d.Store.CopyLook(ctx, src.ID, in.ID); err != nil {
		cleanup()
		return store.Instance{}, err
	}
	// Point the copy's config files at its own ports and secrets.
	if in.InstallState == store.InstallInstalled {
		if err := m.writeConfig(ctx, in, t, t.WithDefaults(in.Settings), sec, false); err != nil {
			cleanup()
			return store.Instance{}, err
		}
	}
	m.d.Log.Info("instance cloned", "instance", in.ID, "from", src.ID, "by", by)
	return m.Get(ctx, in.ID)
}

// Rename changes an instance's display name.
func (m *Manager) Rename(ctx context.Context, id, name string) error {
	name, err := validName(name)
	if err != nil {
		return err
	}
	if err := m.d.Store.RenameInstance(ctx, id, name); errors.Is(err, store.ErrNotFound) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	return nil
}

// SetAutostart changes whether the instance starts with the panel.
func (m *Manager) SetAutostart(ctx context.Context, id string, on bool) error {
	if err := m.d.Store.SetAutostart(ctx, id, on); errors.Is(err, store.ErrNotFound) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	return nil
}
