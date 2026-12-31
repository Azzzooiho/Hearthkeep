// SPDX-License-Identifier: AGPL-3.0-or-later

// Package network helps friends reach the game servers: it knows the
// addresses to give them, keeps a DuckDNS name pointed at the home
// connection, asks the router to forward ports, and finds out what is in
// the way when someone cannot connect.
package network

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	"github.com/azzzooiho/hearthkeep/internal/helper"
	"github.com/azzzooiho/hearthkeep/internal/netinfo"
	"github.com/azzzooiho/hearthkeep/internal/portmap"
)

// Store is what the service keeps.
type Store interface {
	GetSetting(ctx context.Context, key string) (string, error)
	SetSetting(ctx context.Context, key, value string) error
	SecretSetting(ctx context.Context, box store.Sealer, key string) (string, error)
	SetSecretSetting(ctx context.Context, box store.Sealer, key, value string) error
	SetAutoForward(ctx context.Context, id string, on bool) error
	OpenedPorts(ctx context.Context, place string) ([]store.OpenedPort, error)
	SaveOpenedPort(ctx context.Context, p store.OpenedPort) error
	ForgetOpenedPort(ctx context.Context, p store.OpenedPort) error
}

// Instances is what the service asks the instance manager.
type Instances interface {
	Get(ctx context.Context, id string) (store.Instance, error)
	List(ctx context.Context) ([]store.Instance, error)
	Template(in store.Instance) (*templates.Template, error)
	Listeners(ctx context.Context, id string) (map[string]bool, error)
	OnHost(ctx context.Context, in store.Instance) (map[string]bool, error)
	// Running reports whether the server runs, and whether it finished
	// starting.
	Running(in store.Instance) (running, ready bool)
}

// Firewall is the privileged helper.
type Firewall interface {
	Firewall(ctx context.Context, r helper.FirewallRequest) (helper.FirewallResult, error)
}

// Router forwards ports.
type Router interface {
	ExternalIP(ctx context.Context) (netip.Addr, error)
	Add(ctx context.Context, p portmap.Port, lease time.Duration) (time.Duration, error)
	Remove(ctx context.Context, p portmap.Port) error
}

// Deps are the service's collaborators.
type Deps struct {
	Store     Store
	Box       store.Sealer
	Instances Instances
	Firewall  Firewall
	// OwnPorts are the panel's TCP ports. They are never opened.
	OwnPorts []int
	// Site is the port of the public join page, 0 while it is off, and
	// whether the router should forward it. It may be nil.
	Site func(ctx context.Context) (port int, forward bool)
	// Closed reports whether the gates are closed: the router then keeps no
	// rule of the panel's.
	Closed func() bool
	// Tunnel returns how a server's tunnel is, or nil when it uses none.
	Tunnel func(ctx context.Context, id string) (*Tunnel, error)
	// Ping asks a Minecraft server for its status; tests replace it.
	Ping func(ctx context.Context, host string, port int) error
	// Audit records what the service does by itself.
	Audit func(ctx context.Context, action, target string, details map[string]any)
	Log   *slog.Logger

	// The rest is replaced by tests.
	HTTP       *http.Client
	Net        func() netinfo.Info
	FindRouter func(ctx context.Context, in netinfo.Info) (Router, error)
	// Lookups answer with the caller's public address as plain text.
	Lookups []string
	DuckDNS string
	Outside Outside
	Resolve func(ctx context.Context, name string) ([]netip.Addr, error)
	Now     func() time.Time
}

// Service is the network service.
type Service struct {
	d Deps

	mu       sync.Mutex
	public   publicAnswer
	forwards map[string]Forward // by instance
	kick     chan struct{}
	working  sync.Mutex // one reconcile at a time
	duck     sync.Mutex // one DuckDNS update at a time
}

// ErrInvalid is a request that cannot be carried out as it is.
var ErrInvalid = errors.New("invalid request")

// New returns the service.
func New(d Deps) *Service {
	if d.HTTP == nil {
		d.HTTP = ipv4Client()
	}
	if d.Net == nil {
		d.Net = netinfo.Get
	}
	if d.FindRouter == nil {
		d.FindRouter = func(ctx context.Context, in netinfo.Info) (Router, error) {
			r, err := portmap.Finder{Gateway: in.Gateway, Local: in.LAN}.Find(ctx)
			if err != nil {
				return nil, err // not r: a nil *portmap.Router is not a nil Router
			}
			return r, nil
		}
	}
	if d.Lookups == nil {
		d.Lookups = publicLookups
	}
	if d.DuckDNS == "" {
		d.DuckDNS = duckDNSURL
	}
	if d.Resolve == nil {
		d.Resolve = resolve
	}
	if d.Outside == nil {
		d.Outside = newOutside(d.HTTP)
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.Closed == nil {
		d.Closed = func() bool { return false }
	}
	if d.Ping == nil {
		d.Ping = PingJava
	}
	if d.Site == nil {
		d.Site = func(context.Context) (int, bool) { return 0, false }
	}
	if d.Audit == nil {
		d.Audit = func(context.Context, string, string, map[string]any) {}
	}
	if d.Log == nil {
		d.Log = slog.Default()
	}
	return &Service{d: d, forwards: map[string]Forward{}, kick: make(chan struct{}, 1)}
}

// Run keeps DuckDNS and the router's rules up to date until ctx ends.
func (s *Service) Run(ctx context.Context) {
	go every(ctx, 5*time.Minute, nil, func() { s.duckTick(ctx) })
	every(ctx, 15*time.Minute, s.kick, func() { s.Reconcile(ctx) })
}

// Changed makes the service look at the servers' ports again soon.
func (s *Service) Changed() {
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

func every(ctx context.Context, d time.Duration, kick <-chan struct{}, f func()) {
	t := time.NewTicker(d)
	defer t.Stop()
	for {
		f()
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-kick:
		}
	}
}

func (s *Service) own(protocol string, port int) bool {
	return protocol == "tcp" && slices.Contains(s.d.OwnPorts, port)
}

// publicPorts are the ports of a server that players use.
func publicPorts(in store.Instance) []store.Port {
	var out []store.Port
	for _, p := range in.Ports {
		if p.Public {
			out = append(out, p)
		}
	}
	return out
}
