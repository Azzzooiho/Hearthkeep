// SPDX-License-Identifier: AGPL-3.0-or-later

// Package app wires the controller and the node agent into one process.
package app

import (
	"context"
	"crypto/tls"
	"database/sql"
	"encoding/json"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/azzzooiho/hearthkeep/internal/agent"
	"github.com/azzzooiho/hearthkeep/internal/agent/dockerx"
	"github.com/azzzooiho/hearthkeep/internal/agent/sftpd"
	"github.com/azzzooiho/hearthkeep/internal/agentlink"
	"github.com/azzzooiho/hearthkeep/internal/config"
	"github.com/azzzooiho/hearthkeep/internal/container"
	"github.com/azzzooiho/hearthkeep/internal/controller/api"
	"github.com/azzzooiho/hearthkeep/internal/controller/auth"
	"github.com/azzzooiho/hearthkeep/internal/controller/community"
	"github.com/azzzooiho/hearthkeep/internal/controller/discord"
	"github.com/azzzooiho/hearthkeep/internal/controller/gate"
	"github.com/azzzooiho/hearthkeep/internal/controller/gates"
	"github.com/azzzooiho/hearthkeep/internal/controller/httpx"
	"github.com/azzzooiho/hearthkeep/internal/controller/installers/assettoserver"
	"github.com/azzzooiho/hearthkeep/internal/controller/installers/bedrock"
	"github.com/azzzooiho/hearthkeep/internal/controller/installers/download"
	"github.com/azzzooiho/hearthkeep/internal/controller/installers/minecraft"
	"github.com/azzzooiho/hearthkeep/internal/controller/instances"
	"github.com/azzzooiho/hearthkeep/internal/controller/joinsite"
	"github.com/azzzooiho/hearthkeep/internal/controller/mods"
	"github.com/azzzooiho/hearthkeep/internal/controller/network"
	"github.com/azzzooiho/hearthkeep/internal/controller/players"
	"github.com/azzzooiho/hearthkeep/internal/controller/safety"
	"github.com/azzzooiho/hearthkeep/internal/controller/scheduler"
	"github.com/azzzooiho/hearthkeep/internal/controller/sftpaccess"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	"github.com/azzzooiho/hearthkeep/internal/controller/tunnels"
	"github.com/azzzooiho/hearthkeep/internal/controller/tunnels/playit"
	"github.com/azzzooiho/hearthkeep/internal/controller/updates"
	"github.com/azzzooiho/hearthkeep/internal/db"
	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
	"github.com/azzzooiho/hearthkeep/internal/helper"
	"github.com/azzzooiho/hearthkeep/internal/hostcheck"
	"github.com/azzzooiho/hearthkeep/internal/release"
	"github.com/azzzooiho/hearthkeep/internal/secrets"
	"github.com/azzzooiho/hearthkeep/internal/tailscale"
	"github.com/azzzooiho/hearthkeep/internal/version"
	builtintemplates "github.com/azzzooiho/hearthkeep/templates"
	"github.com/azzzooiho/hearthkeep/web"
)

// App is a running panel.
type App struct {
	Cfg   config.Config
	Log   *slog.Logger
	DB    *sql.DB
	Store *store.Store
	Box   *secrets.Box
	Link  *agentlink.Link
	// Instances manages game servers.
	Instances *instances.Manager
	Scheduler *scheduler.Scheduler
	// Network makes the servers reachable.
	Network *network.Service
	// Tunnels lets friends join through playit.gg.
	Tunnels *tunnels.Service
	// Gates is the emergency button.
	Gates *gates.Service
	// JoinSite is the public join page.
	JoinSite *joinsite.Service
	Discord  *discord.Service
	Gate     *gate.Service
	Safety   *safety.Service
	// Updates finds and installs new releases of the panel.
	Updates *updates.Installer

	agent      *agent.Agent
	sftp       *sftpd.Server
	sessions   *auth.Sessions
	limiter    *auth.LoginLimiter
	joinLimits *api.JoinLimits
	ui         fs.FS
	setupToken auth.SetupToken
	docker     *dockerx.Client
	container  *container.Updates // nil unless the panel runs in a container
	handler    http.Handler
	bgOnce     sync.Once
}

// Options tweak New for tests.
type Options struct {
	// UI overrides the embedded web UI.
	UI fs.FS
	// Hasher overrides password hashing (tests use cheap parameters).
	Hasher *auth.Hasher
	// CopiesDir replaces the backup disk (tests).
	CopiesDir string
	// NoDocker skips connecting to Docker.
	NoDocker bool
	// Minecraft overrides the Minecraft version resolver.
	Minecraft *minecraft.Resolver
	// Bedrock and AssettoServer override the version resolvers likewise.
	Bedrock       *bedrock.Resolver
	AssettoServer *assettoserver.Resolver
	Downloads     *download.Resolver
	// Accounts overrides where player names are looked up (tests).
	Accounts *players.Lookup
	// PackHTTP overrides how modpack files are downloaded (tests).
	PackHTTP *http.Client
	// ModBases overrides the mod sites' base URLs by name (tests).
	ModBases map[string]string
	// Updates changes the update installer before it is used (tests).
	Updates func(*updates.Installer)
	// Network changes what the network service uses (tests).
	Network func(*network.Deps)
	// Tunnels changes how tunnels are made (tests).
	Tunnels func(*tunnels.Deps)
	// JoinSite changes how the public join page works (tests).
	JoinSite func(*joinsite.Deps)
	// Discord changes how messages are sent (tests).
	Discord func(*discord.Deps)
	// Gate changes how the firewall and the network are seen.
	Gate func(*gate.Deps)
	// Community changes where templates come from (tests).
	Community func(*community.Service)
	// Tailscale and TailscaleHelper replace the machine's (tests).
	Tailscale       *tailscale.Client
	TailscaleHelper api.TailscaleHelper
	// MemoryStretch makes records of memory use shorter (tests).
	MemoryStretch time.Duration
	// MemoryHelper replaces the machine's (tests).
	MemoryHelper api.MemoryHelper
}

// New opens the database, starts the in-process agent and builds the HTTP
// handler. It does not listen; call Serve.
func New(ctx context.Context, cfg config.Config, log *slog.Logger, opts Options) (*App, error) {
	for _, dir := range []string{cfg.DataDir, cfg.InstancesDir(), cfg.BackupsDir()} {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return nil, fmt.Errorf("create %s: %w", dir, err)
		}
	}
	key, err := secrets.LoadOrCreateKey(cfg.SecretKeyFile)
	if err != nil {
		return nil, err
	}
	box, err := secrets.New(key)
	if err != nil {
		return nil, err
	}
	database, err := db.Open(ctx, cfg.DBPath(), log)
	if err != nil {
		return nil, err
	}
	a := &App{Cfg: cfg, Log: log, DB: database, Store: store.New(database), Box: box}
	a.sessions = auth.NewSessions(a.Store)
	a.limiter = auth.NewLoginLimiter()
	a.setupToken = auth.SetupToken{Path: cfg.SetupTokenPath()}

	if !opts.NoDocker {
		a.docker, err = dockerx.New(cfg.Docker.Host)
		if err != nil {
			_ = database.Close()
			return nil, fmt.Errorf("docker client: %w", err)
		}
	}
	copies := opts.CopiesDir
	if copies == "" {
		copies = config.CopiesDir
	}
	var fw network.Firewall = helper.NewClient(helper.SocketPath)
	var updater updates.Helper = helper.NewClient(helper.SocketPath)
	var hostPath func(context.Context, string) (string, error)
	var ownDisk func(string) bool
	var gateHelper gate.Helper = helper.NewClient(helper.SocketPath)
	var openPorts func(context.Context) ([]hostcheck.Port, error)
	var machineUpdates func(context.Context) ([]hostcheck.Update, error)
	inContainer := container.Active() && a.docker != nil
	if inContainer {
		self := container.NewSelf(a.docker.API())
		if err := self.Check(ctx, cfg.DataDir); err != nil {
			a.Close()
			return nil, err
		}
		jobs := container.NewJobs(self, cfg, agent.AptDir(cfg.DataDir), log.With("component", "helper"))
		hostPath, ownDisk, fw, gateHelper = self.HostPath, self.OwnDisk, helper.NoHost{}, jobs
		openPorts, machineUpdates = jobs.Ports, jobs.HostUpdates
		a.container = container.NewUpdates(self, cfg, log.With("component", "updates"))
		updater = a.container
		if opts.TailscaleHelper == nil {
			opts.TailscaleHelper = helper.NoHost{}
		}
		if opts.MemoryHelper == nil {
			opts.MemoryHelper = helper.NoHost{}
		}
	}
	a.agent = agent.New(agent.Options{
		NodeID: "local", DataDir: cfg.DataDir, InstancesDir: cfg.InstancesDir(), BackupsDir: cfg.BackupsDir(), Docker: a.docker,
		CopiesDir: copies, CopiesAnyDisk: opts.CopiesDir != "", HostPath: hostPath, OwnDisk: ownDisk, OpenPorts: openPorts, MachineUpdates: machineUpdates,
		Log: log.With("component", "agent"),
	})
	a.Link = agentlink.InProcess(a.agent)

	reg, err := templates.Load(builtintemplates.FS(), cfg.Templates.UserDir, log.With("component", "templates"))
	if err != nil {
		a.Close()
		return nil, fmt.Errorf("load templates: %w", err)
	}
	com := community.New(a.Store, reg, log.With("component", "templates"))
	if opts.Community != nil {
		opts.Community(com)
	}
	if err := com.Load(ctx); err != nil {
		a.Close()
		return nil, fmt.Errorf("load community templates: %w", err)
	}
	resolver := opts.Minecraft
	if resolver == nil {
		resolver = minecraft.NewResolver()
	}
	if opts.Bedrock == nil {
		opts.Bedrock = bedrock.NewResolver()
	}
	if opts.AssettoServer == nil {
		opts.AssettoServer = assettoserver.NewResolver()
	}
	if opts.Downloads == nil {
		opts.Downloads = download.NewResolver()
	}
	if opts.Accounts == nil {
		opts.Accounts = players.New()
	}
	cfKey := func(ctx context.Context) (string, error) {
		return a.Store.SecretSetting(ctx, box, store.CurseForgeKeySetting)
	}
	modSources := map[string]mods.Source{
		mods.Modrinth:   mods.NewModrinth(opts.ModBases[mods.Modrinth], nil),
		mods.Hangar:     mods.NewHangar(opts.ModBases[mods.Hangar], nil),
		mods.CurseForge: mods.NewCurseForge(opts.ModBases[mods.CurseForge], nil, cfKey),
		mods.GeyserMC:   mods.NewGeyserMC(opts.ModBases[mods.GeyserMC], nil),
	}
	a.Instances = instances.New(instances.Deps{
		MemoryStretch: opts.MemoryStretch,
		Store:         a.Store, Agent: a.Link.Agent, Templates: reg, Box: box, Minecraft: resolver,
		Bedrock: opts.Bedrock, AssettoServer: opts.AssettoServer, Downloads: opts.Downloads,
		PackDir: filepath.Join(cfg.DataDir, "tmp", "modpacks"), PhotoDir: filepath.Join(cfg.DataDir, "photos"), PackHTTP: opts.PackHTTP,
		Mods: modSources, CurseForgeKey: cfKey, Accounts: opts.Accounts,
		PortsChanged: func() { a.Network.Changed(); a.Tunnels.Changed(); a.Gate.Changed() },
		TunnelToken:  func(ctx context.Context, id string) (string, string) { return a.Tunnels.Token(ctx, id) },
		BeforeStart:  func(ctx context.Context, id string) { a.Tunnels.BeforeStart(ctx, id) },
		Addresses:    func(ctx context.Context) []string { return a.Network.IPs(ctx) },
		Log:          log.With("component", "instances"),
	})
	audit := func(ctx context.Context, action, target string, details map[string]any) {
		if err := a.Store.Audit(ctx, store.AuditEntry{Username: "system", Action: action, Target: target, Details: details}); err != nil {
			log.Error("audit write failed", "action", action, "err", err)
		}
	}
	closed := func() bool { return a.Gates.Closed() }
	nd := network.Deps{
		Store: a.Store, Box: box, Instances: a.Instances, Firewall: fw, OwnPorts: cfg.OwnPorts(),
		Log: log.With("component", "network"), Audit: audit, Closed: closed,
		Tunnel: api.TunnelState(func() *tunnels.Service { return a.Tunnels }),
	}
	nd.Site = func(ctx context.Context) (int, bool) { return a.JoinSite.Port(ctx) }
	if opts.Network != nil {
		opts.Network(&nd)
	}
	a.Network = network.New(nd)
	a.Scheduler = scheduler.New(scheduler.Deps{
		Store: a.Store, Instances: a.Instances, Log: log.With("component", "scheduler"),
		Audit: func(ctx context.Context, action, id string, details map[string]any) {
			if err := a.Store.Audit(ctx, store.AuditEntry{Username: "system", Action: action, Target: "instance:" + id, Details: details}); err != nil {
				log.Error("audit write failed", "action", action, "err", err)
			}
		},
	})

	td := tunnels.Deps{
		Store: a.Store, Box: box, Provider: playit.New(), Agent: a.Link.Agent, Instances: a.Instances, Closed: closed, Audit: audit,
		Apply: func(ctx context.Context) error { return a.Gate.Apply(ctx) }, Log: log.With("component", "tunnels"),
	}
	if opts.Tunnels != nil {
		opts.Tunnels(&td)
	}
	a.Tunnels = tunnels.New(td)

	gd := gate.Deps{
		Store: a.Store, Helper: gateHelper, Networks: a.gameNetworks, NeedsOpen: cfg.TLS.Mode == config.TLSACME,
		Tunnel: a.Tunnels.Ports, Closed: func() (bool, bool) { return a.Gates.Closed(), a.Gates.PanelToo() },
		Log: log.With("component", "gate"),
	}
	if opts.Gate != nil {
		opts.Gate(&gd)
	}
	if a.Gate, err = gate.New(ctx, gd); err != nil {
		a.Close()
		return nil, err
	}
	a.Gates, err = gates.New(ctx, gates.Deps{
		Store: a.Store, Stranger: a.Gate.Stranger, NeedsOpen: gd.NeedsOpen, PanelClosed: a.Gate.PanelClosed,
		Firewall: a.Gate.Apply, Router: a.Network.CloseRouter,
		Tunnels: func(ctx context.Context) (bool, error) {
			active, err := a.Tunnels.Active(ctx)
			if err != nil {
				return false, err
			}
			return active, a.Tunnels.CloseNow(ctx)
		},
		JoinSite: func(ctx context.Context) (bool, error) { return a.JoinSite.CloseNow(ctx) },
		Opened:   func() { a.Tunnels.Changed(); a.Network.Changed(); a.JoinSite.Changed(); a.Gate.Changed() },
		Log:      log.With("component", "gates"),
	})
	if err != nil {
		a.Close()
		return nil, err
	}

	hasher := opts.Hasher
	if hasher == nil {
		hasher = auth.NewHasher(auth.DefaultParams, 2)
	}
	var sftpInfo *api.SFTPInfo
	if cfg.SFTP.Enabled {
		a.sftp, err = sftpd.New(sftpd.Options{
			HostKeyFile: cfg.SFTPHostKeyFile(), DataDir: a.agent.DataDir,
			Auth: &sftpaccess.Access{Store: a.Store, Hasher: hasher, Limiter: a.limiter, Box: box, Log: log.With("component", "sftp")},
			Log:  log.With("component", "sftp"),
		})
		if err != nil {
			a.Close()
			return nil, fmt.Errorf("SFTP server: %w", err)
		}
		sftpInfo = &api.SFTPInfo{Port: cfg.SFTPPort(), Fingerprint: a.sftp.Fingerprint()}
	}
	a.Updates = updates.NewInstaller(updates.New(log.With("component", "updates")), a.Store, updater, cfg.DataDir)
	if inContainer {
		a.Updates.File = release.ImageFile
	}
	a.Updates.Busy = a.Instances.Busy
	a.Updates.Audit = func(ctx context.Context, action string, details map[string]any) {
		if err := a.Store.Audit(ctx, store.AuditEntry{Username: "system", Action: action, Details: details}); err != nil {
			log.Error("audit write failed", "action", action, "err", err)
		}
	}
	if opts.Updates != nil {
		opts.Updates(a.Updates)
	}
	if opts.Tailscale == nil {
		opts.Tailscale = tailscale.New("", "")
	}
	if opts.TailscaleHelper == nil {
		opts.TailscaleHelper = helper.NewClient(helper.SocketPath)
	}
	if opts.MemoryHelper == nil {
		opts.MemoryHelper = helper.NewClient(helper.SocketPath)
	}
	dd := discord.Deps{Store: a.Store, Box: box, Log: log.With("component", "discord")}
	if opts.Discord != nil {
		opts.Discord(&dd)
	}
	a.Discord = discord.New(dd)
	a.Store.OnAudit = a.Discord.OnAudit
	listen, _ := cfg.ResolveListen() // when it fails, starting to listen says why
	ui := opts.UI
	if ui == nil {
		ui = web.Dist()
	}
	a.ui, a.joinLimits = ui, api.NewJoinLimits()
	apiDeps := api.Deps{
		Store: a.Store, Sessions: a.sessions, Hasher: hasher, Limiter: a.limiter,
		SetupToken: a.setupToken, Agent: a.Link.Agent, Instances: a.Instances, Network: a.Network, Tunnels: a.Tunnels, Gates: a.Gates, Scheduler: a.Scheduler, SFTP: sftpInfo, Box: a.Box, Mods: modSources, Updates: a.Updates, UpdateCheck: cfg.Updates.Check, PublicURL: cfg.HTTP.PublicURL,
		Listen: listen, ListenTLS: cfg.TLS.Mode != config.TLSNone, Community: com, Gate: a.Gate, Tailscale: opts.Tailscale, TailscaleHelper: opts.TailscaleHelper, MemoryHelper: opts.MemoryHelper, Container: inContainer,
		JoinLimits: a.joinLimits, Discord: a.Discord, Log: log.With("component", "api"),
	}
	jd := joinsite.Deps{
		Store: a.Store, Names: a.Network, Handler: joinSiteHandler(ui, api.NewJoinSite(apiDeps)), Dir: filepath.Join(cfg.TLSDir(), "join"),
		OwnPorts: cfg.OwnPorts(), Closed: closed, Log: log.With("component", "joinsite"),
	}
	if opts.JoinSite != nil {
		opts.JoinSite(&jd)
	}
	a.JoinSite = joinsite.New(jd)
	apiDeps.JoinSite = a.JoinSite
	sftpPort := 0
	if cfg.SFTP.Enabled {
		sftpPort = cfg.SFTPPort()
	}
	a.Safety = safety.New(safety.Deps{
		Store: a.Store, Agent: a.Link.Agent, Instances: a.Instances, Network: a.Network, Gate: a.Gate, Gates: a.Gates, JoinSite: a.JoinSite, Updates: a.Updates,
		Listen: listen, SFTPPort: sftpPort, TLS: cfg.TLS.Mode != config.TLSNone || strings.HasPrefix(cfg.HTTP.PublicURL, "https://"), ACME: cfg.TLS.Mode == config.TLSACME,
		Log: log.With("component", "safety"),
	})
	apiDeps.Safety = a.Safety
	apiHandler, _ := api.New(apiDeps)

	r := chi.NewRouter()
	r.Use(
		httpx.Resolver{Trusted: cfg.HTTP.TrustedProxyPrefixes(), PublicHTTPS: strings.HasPrefix(cfg.HTTP.PublicURL, "https://")}.Middleware,
		httpx.Door{Refuses: a.Gate.Refuses}.Middleware,
		httpx.SecurityHeaders,
		middleware.Recoverer,
		httpx.PatientBody(bodyWait),
	)
	r.Get("/healthz", a.healthz)
	r.Get("/readyz", a.readyz)
	r.Route(api.Prefix, func(sr chi.Router) {
		sr.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				r.Body = http.MaxBytesReader(w, r.Body, api.MaxBodyBytes(r.URL.Path))
				w.Header().Set("Cache-Control", "no-store")
				next.ServeHTTP(w, r)
			})
		})
		sr.Mount("/", apiHandler)
	})
	r.Handle(api.MapPath+"*", apiHandler)
	r.Handle("/*", spaHandler(ui))
	a.handler = r

	if err := a.prepareSetup(ctx); err != nil {
		a.Close()
		return nil, err
	}
	return a, nil
}

// Limits against someone who holds many slow connections open. A browser
// uses a handful, a page with live charts and a console a few more.
const (
	visitorConns = 100
	totalConns   = 2000
	bodyWait     = time.Minute
)

// gameNetworks asks the agent which interface each game server has.
func (a *App) gameNetworks(ctx context.Context) ([]gate.Network, error) {
	res, err := a.Link.Agent.ListNetworks(ctx, connect.NewRequest(&agentv1.ListNetworksRequest{}))
	if err != nil {
		return nil, err
	}
	var out []gate.Network
	for _, n := range res.Msg.GetNetworks() {
		out = append(out, gate.Network{Instance: n.GetInstanceId(), Interface: n.GetInterface()})
	}
	return out, nil
}

// Handler returns the root HTTP handler.
func (a *App) Handler() http.Handler { return a.handler }

// prepareSetup creates the one-time setup token while no admin exists, and
// removes a stale one otherwise.
func (a *App) prepareSetup(ctx context.Context) error {
	n, err := a.Store.CountUsers(ctx)
	if err != nil {
		return err
	}
	if n > 0 {
		return a.setupToken.Remove()
	}
	tok, err := a.setupToken.Ensure()
	if err != nil {
		return fmt.Errorf("create setup token: %w", err)
	}
	a.Log.Warn("first-run setup required: open the panel in a browser and enter the setup token",
		"setup_token", tok, "token_file", a.setupToken.Path)
	return nil
}

func (a *App) healthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
}

// readyz checks the database and the agent. Docker being down is reported
// but does not make the panel unready: the UI must stay reachable to show
// the problem.
func (a *App) readyz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	checks := map[string]string{}
	status := http.StatusOK
	if err := a.DB.PingContext(ctx); err != nil {
		checks["database"] = "error"
		status = http.StatusServiceUnavailable
	} else {
		checks["database"] = "ok"
	}
	if _, err := a.Link.Agent.Ping(ctx, connect.NewRequest(&agentv1.PingRequest{})); err != nil {
		checks["agent"] = "error"
		status = http.StatusServiceUnavailable
	} else {
		checks["agent"] = "ok"
	}
	if a.docker != nil {
		if a.docker.Info(ctx).Reachable {
			checks["docker"] = "ok"
		} else {
			checks["docker"] = "unreachable"
		}
	}
	state := "ok"
	if status != http.StatusOK {
		state = "unavailable"
	}
	writeJSON(w, status, map[string]any{"status": state, "checks": checks})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// Serve listens and serves until ctx is cancelled, then shuts down
// gracefully. Game containers keep running across panel restarts.
func (a *App) Serve(ctx context.Context) error {
	addr, err := a.Cfg.ResolveListen()
	if err != nil {
		return err
	}
	srv := &http.Server{
		Addr:              addr,
		Handler:           a.handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		ErrorLog:          slog.NewLogLogger(a.Log.Handler(), slog.LevelWarn),
	}
	scheme := "http"
	switch a.Cfg.TLS.Mode {
	case config.TLSSelfSigned:
		cert, err := selfSigned(a.Cfg.TLSDir(), a.Log)
		if err != nil {
			return err
		}
		srv.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{cert}}
		scheme = "https"
	case config.TLSACME:
		m := acmeManager(a.Cfg)
		srv.TLSConfig = acmeTLSConfig(m)
		scheme = "https"
		if _, port, _ := net.SplitHostPort(addr); port != "443" {
			a.Log.Warn("tls.mode acme: Let's Encrypt checks the domain on port 443 (or 80); forward one of them to the panel", "listen", addr)
		}
		acmeHTTP(ctx, m, a.Log)
	}

	lis, err := (&net.ListenConfig{}).Listen(ctx, "tcp", addr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", addr, err)
	}
	lis = httpx.Door{
		Refuses: a.Gate.Refuses, Trusted: a.Cfg.HTTP.TrustedProxyPrefixes(), PerVisitor: visitorConns, Total: totalConns,
	}.Listen(lis)
	a.Log.Info("panel listening", "url", displayURL(scheme, addr), "version", version.Version)

	go a.housekeeping(ctx)
	a.StartBackground(ctx)
	if a.container != nil {
		go func() {
			// The updater, which uses the old image, is gone by then.
			select {
			case <-ctx.Done():
			case <-time.After(5 * time.Minute):
				a.container.Clean(ctx)
			}
		}()
	}
	if a.sftp != nil {
		a.serveSFTP(ctx)
	}

	errc := make(chan error, 1)
	go func() {
		if srv.TLSConfig != nil {
			errc <- srv.ServeTLS(lis, "", "")
		} else {
			errc <- srv.Serve(lis)
		}
	}()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	a.Log.Info("shutting down")
	shutCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return srv.Shutdown(shutCtx)
}

func displayURL(scheme, addr string) string {
	host, port, _ := net.SplitHostPort(addr)
	if host == "" || host == "0.0.0.0" || host == "::" {
		if h, err := os.Hostname(); err == nil {
			host = h
		}
	}
	return (&url.URL{Scheme: scheme, Host: net.JoinHostPort(host, port)}).String()
}

// StartBackground starts the agent's Docker event loop and the instance
// manager. Serve calls it; tests that use only the handler call it
// themselves. It returns at once.
func (a *App) StartBackground(ctx context.Context) {
	a.bgOnce.Do(func() {
		go a.agent.Run(ctx)
		go func() {
			// Servers start inside the fence.
			select {
			case <-a.Gate.Settled():
			case <-time.After(20 * time.Second):
			case <-ctx.Done():
			}
			a.Instances.Run(ctx)
		}()
		go a.Scheduler.Run(ctx)
		go a.Gate.Run(ctx)
		go a.Safety.Run(ctx)
		go a.Network.Run(ctx)
		go a.JoinSite.Run(ctx)
		go func() {
			<-a.Gate.Settled() // never before the firewall
			a.Tunnels.Run(ctx)
		}()
		go a.Discord.Run(ctx)
		if a.Cfg.Updates.Check {
			go a.Updates.Run(ctx)
		}
		go a.Updates.RunAuto(ctx, a.Cfg.Updates.Check)
	})
}

// housekeeping periodically prunes sessions and limiter state.
func (a *App) housekeeping(ctx context.Context) {
	t := time.NewTicker(10 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if n, err := a.Store.DeleteExpiredSessions(ctx, a.sessions.IdleTimeout); err != nil {
				a.Log.Error("prune sessions", "err", err)
			} else if n > 0 {
				a.Log.Debug("pruned sessions", "count", n)
			}
			a.limiter.Sweep()
			a.joinLimits.Sweep()
			if err := a.Store.PruneJoinRequests(ctx, time.Now().AddDate(0, 0, -30)); err != nil {
				a.Log.Error("prune join requests", "err", err)
			}
			if n, err := a.Store.PruneAudit(ctx, time.Now().AddDate(-1, 0, 0)); err != nil {
				a.Log.Error("prune audit log", "err", err)
			} else if n > 0 {
				a.Log.Debug("pruned audit log", "count", n)
			}
		}
	}
}

// Close releases resources.
func (a *App) Close() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if a.Link != nil {
		_ = a.Link.Close(ctx)
	}
	if a.docker != nil {
		_ = a.docker.Close()
	}
	if a.DB != nil {
		_ = a.DB.Close()
	}
}

// serveSFTP starts the SFTP server. A failure to listen is logged, not
// fatal: the panel is still useful without it.
func (a *App) serveSFTP(ctx context.Context) {
	addr, err := a.Cfg.ResolveSFTPListen()
	if err == nil {
		var lis net.Listener
		lis, err = (&net.ListenConfig{}).Listen(ctx, "tcp", addr)
		if err == nil {
			lis = httpx.Door{Refuses: a.Gate.Refuses, PerVisitor: visitorConns}.Listen(lis)
			a.Log.Info("SFTP listening", "addr", addr, "host_key", a.sftp.Fingerprint())
			go func() {
				if err := a.sftp.Serve(ctx, lis); err != nil {
					a.Log.Error("SFTP server stopped", "err", err)
				}
			}()
			return
		}
	}
	a.Log.Error("SFTP is not available: could not listen", "addr", addr, "err", err)
}
