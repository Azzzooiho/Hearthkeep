// SPDX-License-Identifier: AGPL-3.0-or-later

// Package api is the controller's versioned REST API (/api/v1). The web UI
// uses only this API. The OpenAPI 3.1 description is generated from the Go
// types and served at /api/v1/openapi.json.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"

	"github.com/azzzooiho/hearthkeep/internal/controller/auth"
	"github.com/azzzooiho/hearthkeep/internal/controller/community"
	"github.com/azzzooiho/hearthkeep/internal/controller/discord"
	"github.com/azzzooiho/hearthkeep/internal/controller/gate"
	"github.com/azzzooiho/hearthkeep/internal/controller/gates"
	"github.com/azzzooiho/hearthkeep/internal/controller/httpx"
	"github.com/azzzooiho/hearthkeep/internal/controller/instances"
	"github.com/azzzooiho/hearthkeep/internal/controller/joinsite"
	"github.com/azzzooiho/hearthkeep/internal/controller/mods"
	"github.com/azzzooiho/hearthkeep/internal/controller/network"
	"github.com/azzzooiho/hearthkeep/internal/controller/racing"
	"github.com/azzzooiho/hearthkeep/internal/controller/safety"
	"github.com/azzzooiho/hearthkeep/internal/controller/scheduler"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/tunnels"
	"github.com/azzzooiho/hearthkeep/internal/controller/updates"
	"github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1/agentv1connect"
	"github.com/azzzooiho/hearthkeep/internal/secrets"
	"github.com/azzzooiho/hearthkeep/internal/tailscale"
	"github.com/azzzooiho/hearthkeep/internal/version"
)

// Prefix is where the API is mounted.
const Prefix = "/api/v1"

// Deps are the API's dependencies.
type Deps struct {
	Store      *store.Store
	Sessions   *auth.Sessions
	Hasher     *auth.Hasher
	Limiter    *auth.LoginLimiter
	SetupToken auth.SetupToken
	Agent      agentv1connect.AgentServiceClient
	Instances  *instances.Manager
	// Box seals saved Steam passwords and the CurseForge key.
	Box *secrets.Box
	// Mods are the mod sites by name.
	Mods      map[string]mods.Source
	Scheduler *scheduler.Scheduler
	// SFTP describes the SFTP server; nil when it is turned off.
	SFTP    *SFTPInfo
	Network *network.Service
	// JoinSite is the public join page's website, JoinLimits slows its
	// visitors and those of the panel's own join pages down.
	JoinSite   *joinsite.Service
	JoinLimits *JoinLimits
	// Discord sends messages about servers to a Discord channel.
	Discord *discord.Service
	Gate    *gate.Service
	// Tunnels lets friends join through playit.gg.
	Tunnels *tunnels.Service
	// Gates is the emergency button that shuts off everything public.
	Gates *gates.Service
	// Safety looks whether anything is open that should not be.
	Safety *safety.Service
	// Updates may be nil (when only the API document is built).
	Updates *updates.Installer
	// UpdateCheck is false when the daily release check is turned off.
	UpdateCheck bool
	PublicURL   string
	// Listen is the address the panel listens on, ListenTLS whether it
	// speaks HTTPS there itself.
	Listen    string
	ListenTLS bool
	// Community installs templates from GitHub.
	Community *community.Service
	// Tailscale reads the Tailscale service, TailscaleHelper changes it.
	Tailscale       *tailscale.Client
	TailscaleHelper TailscaleHelper
	// MemoryHelper turns the machine's compressed memory on and off.
	MemoryHelper MemoryHelper
	// Container says that the panel runs from the container image.
	Container bool
	Log       *slog.Logger
}

func init() {
	// Our handlers always return non-nil slices, so arrays are never null.
	// This keeps generated client types simple (T[] rather than T[] | null).
	huma.DefaultArrayNullable = false
}

// Server holds the API handlers.
type Server struct {
	usedMu sync.Mutex
	used   map[permissionUse]int64 // day of the last use that is stored

	d Deps
	// policy caches who must use two-step login.
	policy atomic.Pointer[string]
	// checking is held during a connection check: one at a time.
	checking sync.Mutex
	// searches limits how many file searches run at once.
	searches chan struct{}
	// tickets open live maps.
	tickets mapTickets
}

// New builds the API. The returned handler expects to be mounted at Prefix
// with httpx.Resolver middleware already applied.
func New(d Deps) (http.Handler, huma.API) {
	if d.Log == nil {
		d.Log = slog.Default()
	}
	if d.JoinLimits == nil {
		d.JoinLimits = NewJoinLimits()
	}
	s := &Server{d: d, searches: make(chan struct{}, 2)}
	r := chi.NewRouter()
	r.Use(s.loadSession, s.csrf, s.twoFactorGate)

	cfg := huma.DefaultConfig("Hearthkeep API", version.Version)
	cfg.Info.Description = "REST API of the Hearthkeep game server panel. The web UI uses only this API.\n\n" +
		"Browser clients authenticate with the `hk_session` cookie and must send the session's CSRF token " +
		"in the `X-CSRF-Token` header on every POST, PUT, PATCH and DELETE request."
	cfg.Info.License = &huma.License{Name: "AGPL-3.0-or-later", Identifier: "AGPL-3.0-or-later"}
	cfg.Servers = []*huma.Server{{URL: Prefix}}
	cfg.OpenAPIPath = "/openapi"
	// The built-in docs page loads scripts from a CDN, which the panel's
	// Content-Security-Policy forbids. Load openapi.json into any viewer instead.
	cfg.DocsPath = ""
	// Drop the $schema links Huma adds to responses: they clutter clients.
	cfg.CreateHooks = nil
	cfg.Components.SecuritySchemes = map[string]*huma.SecurityScheme{
		"session": {Type: "apiKey", In: "cookie", Name: auth.CookieName},
	}
	api := humachi.New(r, cfg)

	s.registerSystem(api)
	s.registerAuth(api)
	s.registerHost(api)
	s.registerTour(api)
	s.registerInstances(api)
	s.registerRunning(api)
	s.registerMemoryAdvice(api)
	s.registerGamerules(api)
	s.registerCrops(api)
	s.registerPerformance(api)
	s.registerWorldMap(api, r)
	s.registerFiles(api)
	s.registerContent(api)
	s.registerBackups(api)
	s.registerCopies(api)
	s.registerDiscord(api)
	s.registerAccess(api)
	s.registerPeople(api)
	s.registerJoinPage(api)
	s.registerStats(api)
	s.registerSeasons(api)
	s.registerMemories(api)
	s.registerJoinSite(api)
	s.registerPacks(api)
	s.registerMods(api)
	s.registerBundles(api)
	s.registerLook(api)
	s.registerModpacks(api)
	s.registerRacing(api)
	s.registerRaces(api)
	s.registerSchedules(api)
	s.registerSFTP(api)
	s.registerUsers(api)
	s.registerSteam(api)
	s.registerNetwork(api)
	s.registerTwoFactor(api)
	s.registerAudit(api)
	s.registerActivity(api)
	s.registerRemote(api)
	s.registerMachineMemory(api)
	s.registerGate(api)
	s.registerSafety(api)
	s.registerTunnels(api)
	s.registerGates(api)
	s.registerCommunity(api)
	s.registerMaintenance(api)
	s.registerSearch(api)
	r.Get("/instances/{id}/console", s.consoleWS)
	return r, api
}

type currentKey struct{}

// current returns the authenticated session, or nil.
func current(ctx context.Context) *auth.Current {
	c, _ := ctx.Value(currentKey{}).(*auth.Current)
	return c
}

func (s *Server) loadSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ck, err := r.Cookie(auth.CookieName)
		if err == nil && ck.Value != "" {
			cur, err := s.d.Sessions.Lookup(r.Context(), ck.Value, httpx.Info(r.Context()).IP)
			if err == nil {
				r = r.WithContext(withPermCache(context.WithValue(r.Context(), currentKey{}, cur)))
			} else if !errors.Is(err, auth.ErrNoSession) {
				s.d.Log.Error("session lookup failed", "err", err)
			}
		}
		next.ServeHTTP(w, r)
	})
}

func isSafeMethod(m string) bool {
	return m == http.MethodGet || m == http.MethodHead || m == http.MethodOptions
}

// csrf rejects cross-site state-changing requests. Three layers:
//  1. Origin/Referer, when present, must match the panel's host.
//  2. Bodies must be JSON, which cross-site forms cannot send without a
//     CORS preflight (and we answer no preflights).
//  3. With a session cookie, the X-CSRF-Token header must match the session.
func (s *Server) csrf(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isSafeMethod(r.Method) {
			next.ServeHTTP(w, r)
			return
		}
		ri := httpx.Info(r.Context())
		if !httpx.SameOrigin(r, ri, s.d.PublicURL) {
			writeProblem(w, http.StatusForbidden, "cross-origin request refused")
			return
		}
		if r.ContentLength != 0 {
			ct := strings.ToLower(r.Header.Get("Content-Type"))
			// Uploads are raw bytes. application/octet-stream is not a
			// type cross-site forms can send, so layer 2 still holds.
			upload := r.Method == http.MethodPut && IsUploadPath(r.URL.Path) && strings.HasPrefix(ct, "application/octet-stream")
			if !upload && !strings.HasPrefix(ct, "application/json") && !strings.HasPrefix(ct, "application/merge-patch+json") {
				writeProblem(w, http.StatusUnsupportedMediaType, "request body must be JSON")
				return
			}
		}
		if cur := current(r.Context()); cur != nil && !auth.CheckCSRF(cur, r.Header.Get(auth.CSRFHeader)) {
			writeProblem(w, http.StatusForbidden, "missing or invalid CSRF token")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// IsUploadPath reports whether a path is the file upload endpoint, which
// takes raw bytes and larger bodies.
func IsUploadPath(p string) bool {
	p = strings.TrimPrefix(p, Prefix)
	return p == "/modpacks/upload" || strings.HasPrefix(p, "/instances/") && (strings.HasSuffix(p, "/files/upload") || strings.HasSuffix(p, "/worlds/upload") || strings.HasSuffix(p, "/races/upload") || strings.HasSuffix(p, "/photo"))
}

// MaxBodyBytes is the request body limit for a path.
func MaxBodyBytes(p string) int64 {
	switch {
	case strings.HasSuffix(p, "/races/upload"):
		return racing.MaxResultSize
	case strings.HasSuffix(p, "/photo"):
		return instances.MaxPhotoUpload
	case IsUploadPath(p):
		return instances.MaxUploadChunk
	case strings.HasSuffix(p, "/files/text"):
		return instances.MaxTextSize + 64<<10
	}
	return 1 << 20
}

func writeProblem(w http.ResponseWriter, status int, detail string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"title": http.StatusText(status), "status": status, "detail": detail})
}

// requireUser returns the session or a 401.
func requireUser(ctx context.Context) (*auth.Current, error) {
	if c := current(ctx); c != nil {
		return c, nil
	}
	return nil, huma.Error401Unauthorized("sign in required")
}

// requireAdmin returns the session of an admin or a 401/403.
func requireAdmin(ctx context.Context) (*auth.Current, error) {
	c, err := requireUser(ctx)
	if err != nil {
		return nil, err
	}
	if !c.User.IsAdmin {
		return nil, huma.Error403Forbidden("admin permission required")
	}
	return c, nil
}

var sessionSecurity = []map[string][]string{{"session": {}}}

// audit records an action, logging (not failing) on database errors.
func (s *Server) audit(ctx context.Context, action, target string, details map[string]any) {
	e := store.AuditEntry{Action: action, Target: target, Details: details, IP: httpx.Info(ctx).IP}
	if c := current(ctx); c != nil {
		id := c.User.ID
		e.UserID, e.Username = &id, c.User.Username
	}
	if u, ok := details["username"].(string); ok && e.Username == "" {
		e.Username = u
	}
	write := s.d.Store.Audit
	if action == "auth.login_failed" || action == "auth.login_throttled" {
		write = func(ctx context.Context, e store.AuditEntry) error {
			return s.d.Store.AuditFold(ctx, e, httpx.Visitor(e.IP))
		}
	}
	if err := write(ctx, e); err != nil {
		s.d.Log.Error("audit write failed", "action", action, "err", err)
	}
}
