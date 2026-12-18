// SPDX-License-Identifier: AGPL-3.0-or-later

// Package app wires the controller and the node agent into one process.
package app

import (
	"context"
	"crypto/tls"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/azzzooiho/free-amp/internal/agent"
	"github.com/azzzooiho/free-amp/internal/agent/dockerx"
	"github.com/azzzooiho/free-amp/internal/agentlink"
	"github.com/azzzooiho/free-amp/internal/config"
	"github.com/azzzooiho/free-amp/internal/controller/api"
	"github.com/azzzooiho/free-amp/internal/controller/auth"
	"github.com/azzzooiho/free-amp/internal/controller/httpx"
	"github.com/azzzooiho/free-amp/internal/controller/store"
	"github.com/azzzooiho/free-amp/internal/db"
	agentv1 "github.com/azzzooiho/free-amp/internal/gen/hearthkeep/agent/v1"
	"github.com/azzzooiho/free-amp/internal/secrets"
	"github.com/azzzooiho/free-amp/internal/version"
	"github.com/azzzooiho/free-amp/web"
)

// maxAPIBody bounds JSON request bodies. File uploads use their own
// streaming endpoints (milestone 2).
const maxAPIBody = 1 << 20

// App is a running panel.
type App struct {
	Cfg   config.Config
	Log   *slog.Logger
	DB    *sql.DB
	Store *store.Store
	Box   *secrets.Box
	Link  *agentlink.Link

	sessions   *auth.Sessions
	limiter    *auth.LoginLimiter
	setupToken auth.SetupToken
	docker     *dockerx.Client
	handler    http.Handler
}

// Options tweak New for tests.
type Options struct {
	// UI overrides the embedded web UI.
	UI fs.FS
	// Hasher overrides password hashing (tests use cheap parameters).
	Hasher *auth.Hasher
	// NoDocker skips connecting to Docker.
	NoDocker bool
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
	a.Link = agentlink.InProcess(agent.New(agent.Options{
		NodeID: "local", DataDir: cfg.DataDir, InstancesDir: cfg.InstancesDir(), Docker: a.docker,
		Log: log.With("component", "agent"),
	}))

	hasher := opts.Hasher
	if hasher == nil {
		hasher = auth.NewHasher(auth.DefaultParams, 2)
	}
	apiHandler, _ := api.New(api.Deps{
		Store: a.Store, Sessions: a.sessions, Hasher: hasher, Limiter: a.limiter,
		SetupToken: a.setupToken, Agent: a.Link.Agent, PublicURL: cfg.HTTP.PublicURL,
		Log: log.With("component", "api"),
	})
	ui := opts.UI
	if ui == nil {
		ui = web.Dist()
	}

	r := chi.NewRouter()
	r.Use(
		httpx.Resolver{Trusted: cfg.HTTP.TrustedProxyPrefixes(), PublicHTTPS: strings.HasPrefix(cfg.HTTP.PublicURL, "https://")}.Middleware,
		httpx.SecurityHeaders,
		middleware.Recoverer,
	)
	r.Get("/healthz", a.healthz)
	r.Get("/readyz", a.readyz)
	r.Route(api.Prefix, func(sr chi.Router) {
		sr.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				r.Body = http.MaxBytesReader(w, r.Body, maxAPIBody)
				w.Header().Set("Cache-Control", "no-store")
				next.ServeHTTP(w, r)
			})
		})
		sr.Mount("/", apiHandler)
	})
	r.Handle("/*", spaHandler(ui))
	a.handler = r

	if err := a.prepareSetup(ctx); err != nil {
		a.Close()
		return nil, err
	}
	return a, nil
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
		return errors.New("tls.mode acme is not available yet (planned for milestone 7); use self-signed, none, or a reverse proxy")
	}

	lis, err := (&net.ListenConfig{}).Listen(ctx, "tcp", addr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", addr, err)
	}
	a.Log.Info("panel listening", "url", displayURL(scheme, addr), "version", version.Version)

	go a.housekeeping(ctx)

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
