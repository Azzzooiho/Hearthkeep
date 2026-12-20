// SPDX-License-Identifier: AGPL-3.0-or-later

// Package instances manages game server instances: creating them from
// templates, installing, starting and stopping them through the agent,
// and tracking their state, players and resource usage.
package instances

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"sync"
	"time"

	"connectrpc.com/connect"

	"github.com/azzzooiho/hearthkeep/internal/controller/installers/assettoserver"
	"github.com/azzzooiho/hearthkeep/internal/controller/installers/bedrock"
	"github.com/azzzooiho/hearthkeep/internal/controller/installers/minecraft"
	"github.com/azzzooiho/hearthkeep/internal/controller/mods"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
	"github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1/agentv1connect"
	"github.com/azzzooiho/hearthkeep/internal/secrets"
)

// State is what the UI shows for an instance.
type State string

// States.
const (
	StateNew           State = "new"
	StateInstalling    State = "installing"
	StateInstallFailed State = "install_failed"
	StateStopped       State = "stopped"
	StateStarting      State = "starting"
	StateRunning       State = "running"
	StateStopping      State = "stopping"
	StateCrashed       State = "crashed"
)

// Errors the API maps to HTTP statuses.
var (
	ErrNotFound        = errors.New("instance not found")
	ErrBusy            = errors.New("the instance is busy")
	ErrInvalid         = errors.New("invalid request")
	ErrState           = errors.New("not possible in the instance's current state")
	ErrPortConflict    = errors.New("port conflict")
	ErrAgent           = errors.New("node agent error")
	ErrEULARequired    = errors.New("the game's licence must be accepted")
	ErrUnknownTemplate = errors.New("unknown template")
)

// Deps are the manager's dependencies.
type Deps struct {
	Store     *store.Store
	Agent     agentv1connect.AgentServiceClient
	Templates *templates.Registry
	Box       *secrets.Box
	Minecraft *minecraft.Resolver
	Bedrock   *bedrock.Resolver
	// AssettoServer resolves AssettoServer versions.
	AssettoServer *assettoserver.Resolver
	// Mods are the mod sites by name (mods.Modrinth, …).
	Mods map[string]mods.Source
	// CurseForgeKey returns the panel's CurseForge API key, or "".
	CurseForgeKey func(ctx context.Context) (string, error)
	Log           *slog.Logger
	// CrashPolicy overrides DefaultCrashPolicy (tests use short delays).
	CrashPolicy *CrashPolicy
}

// Manager owns instance lifecycles.
type Manager struct {
	d Deps

	policy CrashPolicy

	mu   sync.Mutex
	live map[string]*live
	// ctx is the manager's lifetime; background jobs derive from it. Set
	// by Run, guarded by mu.
	ctx context.Context
}

// bg returns the manager's lifetime context.
func (m *Manager) bg() context.Context {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.ctx
}

// Players is the last player list read over RCON.
type Players struct {
	Online int
	Max    int
	Names  []string
	At     time.Time
}

// Usage is the latest resource usage.
type Usage struct {
	CPUPercent  float64
	MemoryBytes uint64
	MemoryLimit uint64
	At          time.Time
}

type live struct {
	rt          *agentv1.InstanceRuntime
	ready       bool
	busy        string
	cancelJob   context.CancelFunc
	stopMonitor context.CancelFunc
	lastError   string
	players     *Players
	usage       *Usage
	bucket      *minuteBucket
	recent      []LivePoint
	// Crash supervision (see supervisor.go).
	crashes      []time.Time
	streak       int
	restartTimer *time.Timer
	restartAt    time.Time
	restartGen   uint64
	stopTypedAt  time.Time
	// prompt is a question the install waits on; answer receives it.
	prompt *Prompt
	answer chan string
}

// LivePoint is a recent sample kept in memory for the live graph.
type LivePoint struct {
	At          time.Time
	CPUPercent  float64
	MemoryBytes uint64
	Players     *int
}

// New returns a manager. Call Run to start background work.
func New(d Deps) *Manager {
	if d.Log == nil {
		d.Log = slog.Default()
	}
	p := DefaultCrashPolicy
	if d.CrashPolicy != nil {
		p = *d.CrashPolicy
	}
	return &Manager{d: d, policy: p, live: map[string]*live{}, ctx: context.Background()}
}

func (m *Manager) get(id string) *live {
	m.mu.Lock()
	defer m.mu.Unlock()
	l, ok := m.live[id]
	if !ok {
		l = &live{rt: &agentv1.InstanceRuntime{InstanceId: id, State: agentv1.ContainerState_CONTAINER_STATE_ABSENT}}
		m.live[id] = l
	}
	return l
}

// Status is an instance's current state.
type Status struct {
	State     State
	Message   string
	Busy      string
	StartedAt *time.Time
	ExitCode  *int
	OOMKilled bool
	Players   *Players
	Usage     *Usage
	// CrashLoop is set when the server crashed too often to be restarted.
	CrashLoop bool
	// RestartAt is when a crashed server is restarted automatically.
	RestartAt *time.Time
	// Prompt is a question the install is waiting on.
	Prompt *Prompt
}

func running(rt *agentv1.InstanceRuntime) bool {
	return rt.GetState() == agentv1.ContainerState_CONTAINER_STATE_RUNNING
}

// Status computes an instance's state from what is stored and what the
// agent last reported.
func (m *Manager) Status(in store.Instance) Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	l := m.live[in.ID]
	if l == nil {
		l = &live{rt: &agentv1.InstanceRuntime{State: agentv1.ContainerState_CONTAINER_STATE_ABSENT}}
	}
	st := Status{Busy: l.busy, Message: l.lastError}
	if l.prompt != nil {
		p := *l.prompt
		st.Prompt = &p
	}
	rt := l.rt
	if running(rt) && rt.GetStartedAtUnix() > 0 {
		t := time.Unix(rt.GetStartedAtUnix(), 0)
		st.StartedAt = &t
		st.Usage = l.usage
		if l.ready {
			st.Players = l.players
		}
	}
	if rt.GetState() == agentv1.ContainerState_CONTAINER_STATE_EXITED {
		c := int(rt.GetExitCode())
		st.ExitCode = &c
		st.OOMKilled = rt.GetOomKilled()
	}
	switch {
	case l.busy == "installing" || in.InstallState == store.Installing:
		st.State = StateInstalling
	case in.InstallState == store.InstallNew:
		st.State = StateNew
	case in.InstallState == store.InstallFailed:
		st.State = StateInstallFailed
		if st.Message == "" {
			st.Message = in.InstallError
		}
	case running(rt):
		switch {
		case l.busy == "stopping" || l.busy == "restarting":
			st.State = StateStopping
		case l.ready:
			st.State = StateRunning
		default:
			st.State = StateStarting
		}
	case l.busy == "stopping":
		// The container has exited but the stop is still finishing: say so
		// until it is done, so "stopped" always means actions are allowed.
		st.State = StateStopping
	case l.busy == "starting" || l.busy == "restarting":
		st.State = StateStarting
	case in.WantRunning && rt.GetState() == agentv1.ContainerState_CONTAINER_STATE_EXITED:
		st.State = StateCrashed
		switch {
		case in.CrashLoopAt != nil:
			st.CrashLoop = true
			st.Message = m.policy.crashLoopMessage()
		case !l.restartAt.IsZero():
			t := l.restartAt
			st.RestartAt = &t
			st.Message = crashMessage(rt) + " It restarts automatically."
		case st.Message == "":
			st.Message = crashMessage(rt)
		}
	default:
		st.State = StateStopped
	}
	return st
}

func crashMessage(rt *agentv1.InstanceRuntime) string {
	if rt.GetOomKilled() {
		return "The server ran out of memory and was stopped. Give it more memory in Settings."
	}
	return fmt.Sprintf("The server stopped unexpectedly (exit code %d). Check the console for errors.", rt.GetExitCode())
}

// Get returns a stored instance.
func (m *Manager) Get(ctx context.Context, id string) (store.Instance, error) {
	in, err := m.d.Store.Instance(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return in, ErrNotFound
	}
	return in, err
}

// List returns all instances.
func (m *Manager) List(ctx context.Context) ([]store.Instance, error) {
	return m.d.Store.Instances(ctx)
}

// Template returns an instance's template.
func (m *Manager) Template(in store.Instance) (*templates.Template, error) {
	t, ok := m.d.Templates.Get(in.TemplateID)
	if !ok {
		return nil, fmt.Errorf("%w %q (was it removed?)", ErrUnknownTemplate, in.TemplateID)
	}
	return t, nil
}

// Templates returns the template registry.
func (m *Manager) Templates() *templates.Registry { return m.d.Templates }

// Minecraft returns the Minecraft version resolver.
func (m *Manager) Minecraft() *minecraft.Resolver { return m.d.Minecraft }

// HasVersions says whether the template's versions can be listed.
func HasVersions(t *templates.Template) bool {
	switch t.Installer {
	case "minecraft-java", "minecraft-bedrock", "assettoserver":
		return true
	}
	return false
}

// ErrNoVersions means a template has no version list.
var ErrNoVersions = errors.New("this template has no version list")

// Versions lists the versions a template can install, newest first.
// flavor is the server type for templates that have one.
func (m *Manager) Versions(ctx context.Context, t *templates.Template, flavor string) ([]string, error) {
	switch {
	case t.Installer == "minecraft-java" && m.d.Minecraft != nil:
		return m.d.Minecraft.Versions(ctx, flavor)
	case t.Installer == "minecraft-bedrock" && m.d.Bedrock != nil:
		return m.d.Bedrock.Versions(ctx)
	case t.Installer == "assettoserver" && m.d.AssettoServer != nil:
		return m.d.AssettoServer.Versions(ctx)
	}
	return nil, ErrNoVersions
}

// claim marks an instance busy with an operation, or fails if it already is.
func (m *Manager) claim(id, op string) (*live, error) {
	l := m.get(id)
	m.mu.Lock()
	defer m.mu.Unlock()
	if l.busy != "" {
		return nil, fmt.Errorf("%w: %s", ErrBusy, l.busy)
	}
	l.busy = op
	l.lastError = ""
	return l, nil
}

func (m *Manager) release(l *live, errMsg string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	l.busy = ""
	l.cancelJob = nil
	l.lastError = errMsg
}

// panel writes a message from the panel into the instance's console.
func (m *Manager) panel(ctx context.Context, id string, text string) {
	m.consoleLines(ctx, id, agentv1.ConsoleStream_CONSOLE_STREAM_PANEL, text)
}

func (m *Manager) consoleLines(ctx context.Context, id string, stream agentv1.ConsoleStream, texts ...string) {
	lines := make([]*agentv1.ConsoleLine, len(texts))
	now := time.Now().UnixMilli()
	for i, t := range texts {
		lines[i] = &agentv1.ConsoleLine{TimeUnixMs: now, Stream: stream, Text: t}
	}
	_, err := m.d.Agent.AppendConsole(context.WithoutCancel(ctx), connect.NewRequest(&agentv1.AppendConsoleRequest{InstanceId: id, Lines: lines}))
	if err != nil {
		m.d.Log.Warn("console append failed", "instance", id, "err", err)
	}
}

// ---- secrets ----

const secretAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789"

func randomString(n int) string {
	b := make([]byte, n)
	r := make([]byte, n)
	_, _ = rand.Read(r)
	for i := range b {
		b[i] = secretAlphabet[int(r[i])%len(secretAlphabet)]
	}
	return b2s(b)
}

func b2s(b []byte) string { return string(b) }

func secretsAAD(id string) []byte { return []byte("instance-secrets:" + id) }

func (m *Manager) sealSecrets(id string, s map[string]string) ([]byte, error) {
	b, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	return m.d.Box.Seal(b, secretsAAD(id))
}

func (m *Manager) openSecrets(in store.Instance) (map[string]string, error) {
	out := map[string]string{}
	if len(in.SecretsEnc) == 0 {
		return out, nil
	}
	b, err := m.d.Box.Open(in.SecretsEnc, secretsAAD(in.ID))
	if err != nil {
		return nil, fmt.Errorf("decrypt instance secrets: %w", err)
	}
	return out, json.Unmarshal(b, &out)
}

// ensureSecrets creates any secrets the template declares that the
// instance does not have yet (for example after a template update).
func (m *Manager) ensureSecrets(ctx context.Context, in *store.Instance, t *templates.Template) (map[string]string, error) {
	sec, err := m.openSecrets(*in)
	if err != nil {
		return nil, err
	}
	changed := false
	for _, s := range t.Secrets {
		if sec[s.Name] == "" {
			sec[s.Name] = randomString(s.Length)
			changed = true
		}
	}
	if changed {
		enc, err := m.sealSecrets(in.ID, sec)
		if err != nil {
			return nil, err
		}
		if err := m.d.Store.SetSecrets(ctx, in.ID, enc); err != nil {
			return nil, err
		}
		in.SecretsEnc = enc
	}
	return sec, nil
}

// newID returns a short random instance ID (lowercase letters and digits).
func newID() string {
	const alpha = "abcdefghijkmnpqrstuvwxyz23456789"
	b := make([]byte, 8)
	r := make([]byte, 8)
	_, _ = rand.Read(r)
	for i := range b {
		b[i] = alpha[int(r[i])%len(alpha)]
	}
	return string(b)
}

var readyCache sync.Map // pattern -> *regexp.Regexp

func compiled(pattern string) *regexp.Regexp {
	if v, ok := readyCache.Load(pattern); ok {
		return v.(*regexp.Regexp)
	}
	re := regexp.MustCompile(pattern) // validated when the template loaded
	readyCache.Store(pattern, re)
	return re
}
