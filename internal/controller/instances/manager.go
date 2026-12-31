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
	"net/http"
	"regexp"
	"slices"
	"sync"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/say"

	"connectrpc.com/connect"

	"github.com/azzzooiho/hearthkeep/internal/controller/installers/assettoserver"
	"github.com/azzzooiho/hearthkeep/internal/controller/installers/bedrock"
	"github.com/azzzooiho/hearthkeep/internal/controller/installers/download"
	"github.com/azzzooiho/hearthkeep/internal/controller/installers/minecraft"
	"github.com/azzzooiho/hearthkeep/internal/controller/mods"
	"github.com/azzzooiho/hearthkeep/internal/controller/players"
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
	// StateSleeping is stopped, but a player who joins starts it.
	StateSleeping State = "sleeping"
)

// Errors the API maps to HTTP statuses.
var (
	ErrNotFound        = say.New("instance not found")
	ErrBusy            = say.New("the instance is busy")
	ErrInvalid         = errors.New("invalid request")
	ErrState           = say.New("not possible in the instance's current state")
	ErrPortConflict    = errors.New("port conflict")
	ErrAgent           = say.New("node agent error")
	ErrEULARequired    = say.New("the game's licence must be accepted")
	ErrUnknownTemplate = errors.New("unknown template")
)

// Deps are the manager's dependencies.
type Deps struct {
	// MemoryStretch is how long one record of memory use lasts, when it is
	// not ten minutes (tests).
	MemoryStretch time.Duration
	Store         *store.Store
	Agent         agentv1connect.AgentServiceClient
	Templates     *templates.Registry
	Box           *secrets.Box
	Minecraft     *minecraft.Resolver
	Bedrock       *bedrock.Resolver
	// AssettoServer resolves AssettoServer versions.
	AssettoServer *assettoserver.Resolver
	// Downloads finds versions for the installer "download".
	Downloads *download.Resolver
	// Mods are the mod sites by name (mods.Modrinth, …).
	Mods map[string]mods.Source
	// PackDir is where modpack files are kept for a while.
	PackDir string
	// PhotoDir is where the photos of memories are kept.
	PhotoDir string
	// CropsJar replaces the built-in crop growth plugin in tests.
	CropsJar []byte
	// PackHTTP downloads them; nil is a normal client.
	PackHTTP *http.Client
	// Accounts looks player names up.
	Accounts *players.Lookup
	// Addresses returns the IP addresses players can reach this machine at.
	Addresses func(ctx context.Context) []string
	// CurseForgeKey returns the panel's CurseForge API key, or "".
	CurseForgeKey func(ctx context.Context) (string, error)
	// TunnelToken returns what a server signs in with to let Bedrock players
	// in through the tunnel, and where. It is empty while there is no tunnel.
	TunnelToken func(ctx context.Context, id string) (token, endpoint string)
	// BeforeStart is called just before a stopped server starts.
	BeforeStart func(ctx context.Context, id string)
	Log         *slog.Logger
	// CrashPolicy overrides DefaultCrashPolicy (tests use short delays).
	CrashPolicy *CrashPolicy
	// PortsChanged is called after a server's ports changed or a server
	// was deleted.
	PortsChanged func()
}

// Manager owns instance lifecycles.
type Manager struct {
	d Deps

	policy CrashPolicy

	// doors are the ports held for sleeping servers (see sleep.go).
	doorMu   sync.Mutex
	doors    map[string]*door
	doorKick chan struct{}

	mu   sync.Mutex
	live map[string]*live
	// popular remembers which version most add-ons support, by template
	// and server type; guarded by mu.
	popular map[string]popularVersion
	// modUpdates remembers the last check of each server's mods; guarded
	// by mu.
	modUpdates map[string]modUpdateCheck
	// lagRuns are the running and last lag checks (see lagcheck.go), and
	// pregens what the panel told Chunky (see pregen.go); guarded by mu.
	lagRuns map[string]*lagRun
	mapLive map[string]mapLive
	pregens map[string]*pregenRun
	// pregenMu is held from reading a job to telling Chunky about it, so
	// that an older decision never comes last.
	pregenMu sync.Mutex
	// mapping is held while maps are paused or go on (see worldmap.go).
	mapping sync.Mutex
	// counting is held while players' numbers are read (see stats.go).
	counting sync.Mutex
	// racing is held while race results are imported (see races.go).
	racing sync.Mutex
	// copyMu is held while backups are copied to the backup disk; copies is
	// what is known about it, guarded by mu (see copies.go).
	copyMu       sync.Mutex
	copyKick     chan struct{}
	copyPatience time.Duration
	copies       copyState
	// remembering is held while memories are looked for.
	remembering sync.Mutex
	// seasonCut lets tests cut the power at a step of a season change.
	seasonCut func(step string) bool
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
	// IDs are the players' account IDs by name, when the game tells.
	IDs map[string]string
	At  time.Time
	// Sure is false when players may be online without the panel knowing,
	// as after a panel restart with a game that only logs joins.
	Sure bool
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
	memory      *memBucket
	advice      *cachedAdvice
	// setup is what the running game's need depends on: see memorySetup.
	setup  string
	recent []LivePoint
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
	// The start or install in progress, and what is known to be wrong
	// (see runs.go).
	typicalStart time.Duration
	progress     *Progress
	problem      *store.Problem
	notices      []store.Problem
	// diskMu guards disk, the last measured size of the files.
	diskMu sync.Mutex
	disk   *diskUse
	// emptySince is when the panel first saw the running server empty;
	// wakes are the last times a joining player started it, and sleepErr
	// says why the panel cannot wait for players.
	emptySince time.Time
	wakes      []time.Time
	sleepErr   string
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
	return &Manager{d: d, policy: p, live: map[string]*live{}, lagRuns: map[string]*lagRun{}, mapLive: map[string]mapLive{}, pregens: map[string]*pregenRun{}, modUpdates: map[string]modUpdateCheck{}, ctx: context.Background(), doors: map[string]*door{}, doorKick: make(chan struct{}, 1),
		copyKick: make(chan struct{}, 1), copyPatience: copyMissingFor, copies: copyState{failed: map[string]time.Time{}}}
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
	// Progress is how far a start or install is, when known.
	Progress *Progress
	// TypicalStart is how long this server's starts usually take; 0 when
	// it has not started before. Set while it starts.
	TypicalStart time.Duration
	// Problem explains a crash or a failed start, when the cause is known.
	Problem *store.Problem
	// Notices are problems of this run that did not stop the server.
	Notices []store.Problem
	// EmptyStopAt is when the server stops if nobody joins before.
	EmptyStopAt *time.Time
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
	case in.Asleep:
		st.State = StateSleeping
		if st.Message == "" {
			st.Message = l.sleepErr
		}
	default:
		st.State = StateStopped
	}
	if st.State == StateRunning && in.StopWhenEmpty > 0 && !l.emptySince.IsZero() {
		at := l.emptySince.Add(time.Duration(in.StopWhenEmpty) * time.Minute)
		st.EmptyStopAt = &at
	}
	if st.State == StateStarting && st.StartedAt != nil {
		st.TypicalStart = l.typicalStart
	}
	if p := l.progress; p != nil && (st.State == StateStarting || st.State == StateInstalling) {
		c := *p
		st.Progress = &c
	}
	switch {
	case st.State == StateCrashed, st.State == StateStopped && l.lastError != "":
		st.Problem = l.problem
	case running(rt):
		st.Notices = slices.Clone(l.notices)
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
		return nil, say.Errorf("%w %q (was it removed?)", ErrUnknownTemplate, in.TemplateID)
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
	case "download":
		return t.SettingByKey("version") != nil
	}
	return false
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
	l.progress = nil
	return l, nil
}

func (m *Manager) release(l *live, errMsg string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	l.busy = ""
	l.cancelJob = nil
	l.lastError = errMsg
}

// setLastError shows a problem that did not keep an operation from ending.
func (m *Manager) setLastError(id, msg string) {
	l := m.get(id)
	m.mu.Lock()
	defer m.mu.Unlock()
	if l.lastError == "" {
		l.lastError = msg
	}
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
		return nil, say.Errorf("decrypt instance secrets: %w", err)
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
