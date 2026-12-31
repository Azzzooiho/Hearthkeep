// SPDX-License-Identifier: AGPL-3.0-or-later

// Package safety looks whether anything is open that should not be, and
// says so in plain words. Judge holds the rules; this file collects the
// facts and carries out what the page offers to do.
package safety

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"

	"github.com/azzzooiho/hearthkeep/internal/controller/gate"
	"github.com/azzzooiho/hearthkeep/internal/controller/gates"
	"github.com/azzzooiho/hearthkeep/internal/controller/instances"
	"github.com/azzzooiho/hearthkeep/internal/controller/joinsite"
	"github.com/azzzooiho/hearthkeep/internal/controller/network"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	"github.com/azzzooiho/hearthkeep/internal/controller/updates"
	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
	"github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1/agentv1connect"
	"github.com/azzzooiho/hearthkeep/internal/helper"
	"github.com/azzzooiho/hearthkeep/internal/netinfo"
	"github.com/azzzooiho/hearthkeep/internal/say"
)

// Settings.
const (
	// sinceSetting is when permission use began to be recorded.
	sinceSetting = "safety.since"
	doneSetting  = "safety.done"
)

// Problems the owner can do something about.
var (
	ErrUnknownFix = say.New("this cannot be done from here any more. Look at the page again")
	ErrBusy       = say.New("a check is already running. Wait until it is done")
)

// Deps are the service's collaborators.
type Deps struct {
	Store     *store.Store
	Agent     agentv1connect.AgentServiceClient
	Instances *instances.Manager
	Network   *network.Service
	Gate      *gate.Service
	Gates     *gates.Service
	JoinSite  *joinsite.Service
	Updates   *updates.Installer
	// Listen is the address the panel listens on, SFTPPort 0 when SFTP is off.
	Listen    string
	SFTPPort  int
	TLS, ACME bool
	Log       *slog.Logger
	Now       func() time.Time
}

// Service is the safety check.
type Service struct {
	d Deps

	looking sync.Mutex // one thorough look at a time

	mu      sync.Mutex
	outside *Outside
	machine MachineUpdates
	router  Router
}

// New returns the service.
func New(d Deps) *Service {
	if d.Now == nil {
		d.Now = time.Now
	}
	return &Service{d: d}
}

// Report is the page.
type Report struct {
	Status  string
	Unknown int // checks without an answer
	Checks  []Check
	// Looked is when the slow parts were last looked at, or zero.
	Looked  time.Time
	Outside *Outside
	Done    []Done
}

// Look answers every question with what is known now; it takes no time.
func (s *Service) Look(ctx context.Context) (Report, error) {
	f, err := s.facts(ctx)
	if err != nil {
		return Report{}, err
	}
	r := Report{Checks: Judge(f), Looked: f.Router.At, Outside: f.Outside}
	r.Status, r.Unknown = Overall(r.Checks)
	r.Done, err = s.done(ctx)
	return r, err
}

// How often the slow parts are looked at without being asked.
const (
	firstLook = 2 * time.Minute
	lookEvery = 24 * time.Hour
)

// Run looks at the slow parts once a day.
func (s *Service) Run(ctx context.Context) {
	if _, err := s.since(ctx); err != nil {
		s.d.Log.Error("safety check", "err", err)
	}
	t := time.NewTimer(firstLook)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if s.looking.TryLock() {
			s.slow(ctx)
			s.looking.Unlock()
		}
		t.Reset(lookEvery)
	}
}

// maxTried is how many ports a website is asked to try.
const maxTried = 10

// Check looks at the slow parts again: updates, the router and, when the
// owner agreed, the way in from the internet.
func (s *Service) Check(ctx context.Context, outside bool) error {
	if !s.looking.TryLock() {
		return ErrBusy
	}
	defer s.looking.Unlock()
	var wg sync.WaitGroup
	var err error
	wg.Go(func() { s.slow(ctx) })
	if outside {
		wg.Go(func() { err = s.tryOutside(ctx) })
	}
	wg.Wait()
	return err
}

func (s *Service) slow(ctx context.Context) {
	var wg sync.WaitGroup
	wg.Go(func() {
		m := MachineUpdates{At: s.d.Now()}
		res, err := s.d.Agent.CheckMachineUpdates(ctx, connect.NewRequest(&agentv1.CheckMachineUpdatesRequest{}))
		if err != nil {
			s.d.Log.Warn("look for updates of the system", "err", err)
			m.Failed = true
		} else {
			m.Unsupported = res.Msg.GetUnsupported()
			for _, u := range res.Msg.GetUpdates() {
				switch {
				case u.GetSecurity():
					m.Security = append(m.Security, u.GetPackage())
				case u.GetDocker():
					m.Docker = append(m.Docker, u.GetPackage())
				default:
					m.Others++
				}
			}
		}
		if ctx.Err() == nil {
			s.mu.Lock()
			s.machine = m
			s.mu.Unlock()
		}
	})
	wg.Go(func() {
		answers, err := s.d.Network.RouterAnswers(ctx)
		if err != nil {
			s.d.Log.Debug("ask the router", "err", err)
		}
		if ctx.Err() == nil {
			s.mu.Lock()
			s.router = Router{At: s.d.Now(), Answers: answers}
			s.mu.Unlock()
		}
	})
	wg.Wait()
}

func (s *Service) tryOutside(ctx context.Context) error {
	f, err := s.facts(ctx)
	if err != nil {
		return err
	}
	all, err := s.d.Instances.List(ctx)
	if err != nil {
		return err
	}
	probes := map[int]string{}
	for _, in := range all {
		t, err := s.d.Instances.Template(in)
		if err != nil {
			continue
		}
		for _, p := range in.Ports {
			if tp := t.PortByName(p.Name); tp != nil && p.Protocol == "tcp" {
				probes[p.Port] = tp.Probe
			}
		}
	}
	// The panel first; then what nobody should reach, then the games.
	ports := []network.OutsidePort{}
	add := func(p int) {
		if p != 0 && len(ports) < maxTried && !slices.ContainsFunc(ports, func(o network.OutsidePort) bool { return o.Port == p }) {
			ports = append(ports, network.OutsidePort{Port: p, Probe: probes[p]})
		}
	}
	add(f.PanelPort)
	add(f.SFTPPort)
	for _, games := range []bool{false, true} {
		for _, p := range f.Ports {
			if p.Protocol == "tcp" && !p.LoopbackOnly && (p.Instance != "") == games {
				add(p.Port)
			}
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 100*time.Second)
	defer cancel()
	open, closed, err := s.d.Network.TryOutside(ctx, ports)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.outside = &Outside{At: s.d.Now(), Open: open, Closed: closed}
	s.mu.Unlock()
	return nil
}

// since returns when permission use began to be recorded.
func (s *Service) since(ctx context.Context) (time.Time, error) {
	v, err := s.d.Store.GetSetting(ctx, sinceSetting)
	if errors.Is(err, store.ErrNotFound) {
		now := s.d.Now()
		return now, s.d.Store.SetSetting(ctx, sinceSetting, strconv.FormatInt(now.Unix(), 10))
	}
	if err != nil {
		return time.Time{}, err
	}
	n, err := strconv.ParseInt(v, 10, 64)
	return time.Unix(n, 0), err
}

func firewallState(err error) string {
	switch {
	case err == nil:
		return FirewallOK
	case errors.Is(err, helper.ErrUnavailable):
		return FirewallHelper
	}
	return FirewallFailed
}

func (s *Service) facts(ctx context.Context) (Facts, error) {
	f := Facts{Now: s.d.Now(), SFTPPort: s.d.SFTPPort, TLS: s.d.TLS, ACME: s.d.ACME}
	if a, err := netip.ParseAddrPort(s.d.Listen); err == nil {
		f.PanelPort, f.PanelLoopback = int(a.Port()), a.Addr().IsLoopback()
	} else if _, p, ok := strings.Cut(s.d.Listen, ":"); ok {
		f.PanelPort, _ = strconv.Atoi(p)
	}
	g, err := s.d.Gate.State(ctx)
	if err != nil {
		return f, err
	}
	f.PanelLocal, f.Fence, f.Firewall = g.PanelLocal, g.Fence, firewallState(g.Err)
	if s.d.Gates.Closed() {
		f.GatesClosed, f.PanelLocal = true, f.PanelLocal || s.d.Gates.PanelToo()
	}
	f.OnInternet = netinfo.OnInternet(s.d.Gate.Neighbourhood())
	if st := s.d.JoinSite.Settings(ctx); st.On {
		f.JoinPort, f.JoinForward = st.Port, st.Forward
	}
	f.DuckName = s.d.Network.DuckName(ctx)

	all, err := s.d.Instances.List(ctx)
	if err != nil {
		return f, err
	}
	for _, in := range all {
		if t, err := s.d.Instances.Template(in); err == nil {
			f.Servers = append(f.Servers, server(in, t))
		}
	}
	if err := s.ports(ctx, &f); err != nil {
		s.d.Log.Warn("list open ports", "err", err)
		f.NoPorts = true
	}
	if err := s.people(ctx, &f); err != nil {
		return f, err
	}
	if s.d.Updates != nil {
		i := s.d.Updates.Info()
		f.PanelLooked = !i.CheckedAt.IsZero() && i.Err == ""
		if i.Available {
			f.PanelLatest = i.Latest
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	f.Outside, f.Machine, f.Router = s.outside, s.machine, s.router
	return f, nil
}

func server(in store.Instance, t *templates.Template) Server {
	v := Server{ID: in.ID, Name: in.Name, AutoForward: in.AutoForward, Tunnel: in.Tunnel, HomeAccess: in.HomeAccess, HostNetwork: t.Runtime.Network == templates.NetworkHost}
	for _, p := range in.Ports {
		if p.Public {
			v.Public = append(v.Public, p)
		} else {
			v.Private = append(v.Private, p)
		}
	}
	if t.Worlds == nil || t.Access == nil || t.Access.Allowlist == nil {
		return v
	}
	v.Minecraft = t.Worlds.Edition
	set := t.WithDefaults(in.Settings)
	flag := func(key string) *bool {
		if b, ok := set[key].(bool); ok {
			return &b
		}
		return nil
	}
	v.Whitelist, v.Online = flag(t.Access.Setting), flag(onlineSetting)
	return v
}

// onlineSetting is called the same in both Minecraft templates.
const onlineSetting = "online_mode"

func (s *Service) ports(ctx context.Context, f *Facts) error {
	res, err := s.d.Agent.ListOpenPorts(ctx, connect.NewRequest(&agentv1.ListOpenPortsRequest{}))
	if err != nil {
		return err
	}
	links := addressLinks()
	for _, p := range res.Msg.GetPorts() {
		o := Port{
			Protocol: p.GetProtocol(), Port: int(p.GetPort()), LoopbackOnly: p.GetLoopbackOnly(), Unit: p.GetUnit(),
			Container: p.GetContainer(), Instance: p.GetInstanceId(), Published: p.GetPublished(), Network: networkOf(p.GetAddresses(), links),
		}
		if o.Instance == "" && o.Container == "" {
			// The panel itself answers for a server that sleeps.
			for _, in := range f.Servers {
				if slices.ContainsFunc(in.Public, func(x store.Port) bool { return x.Port == o.Port && x.Protocol == o.Protocol }) {
					o.Instance = in.ID
				}
			}
		}
		f.Ports = append(f.Ports, o)
	}
	return nil
}

// addressLinks returns which network card each of the machine's addresses is on.
func addressLinks() map[netip.Addr]string {
	out := map[netip.Addr]string{}
	cards, err := net.Interfaces()
	if err != nil {
		return out
	}
	for _, c := range cards {
		addrs, _ := c.Addrs()
		for _, a := range addrs {
			if p, err := netip.ParsePrefix(a.String()); err == nil {
				out[p.Addr().Unmap()] = c.Name
			}
		}
	}
	return out
}

// networkOf says who gets an answer on a port with these addresses.
func networkOf(addrs []string, links map[netip.Addr]string) string {
	kinds := map[string]bool{}
	for _, v := range addrs {
		a, err := netip.ParseAddr(v)
		if err != nil || a.IsUnspecified() {
			return NetAll
		}
		if a = a.Unmap().WithZone(""); a.IsLoopback() {
			continue
		}
		switch card := links[a]; {
		case strings.HasPrefix(card, "docker"), strings.HasPrefix(card, "br-"):
			kinds[NetContainers] = true
		case strings.HasPrefix(card, "tailscale"):
			kinds[NetTailscale] = true
		default:
			kinds[NetHome] = true
		}
	}
	if len(kinds) > 1 {
		delete(kinds, NetContainers) // the other one says more
	}
	if len(kinds) != 1 {
		return NetAll
	}
	for k := range kinds {
		return k
	}
	return NetAll
}

func (s *Service) people(ctx context.Context, f *Facts) error {
	users, err := s.d.Store.ListUsers(ctx)
	if err != nil {
		return err
	}
	seen, err := s.d.Store.LastActive(ctx)
	if err != nil {
		return err
	}
	for _, u := range users {
		if !u.Disabled {
			f.Users = append(f.Users, User{ID: u.ID, Name: u.Username, Admin: u.IsAdmin, TwoFactor: u.TwoFactor, Created: u.CreatedAt, Seen: seen[u.ID]})
		}
	}
	if f.Grants, err = s.d.Store.AllGrants(ctx); err != nil {
		return err
	}
	if f.Uses, err = s.d.Store.PermissionUses(ctx); err != nil {
		return err
	}
	f.UseSince, err = s.since(ctx)
	return err
}

// ---- Fix it ----

// Done is something the page did, which can be undone.
type Done struct {
	ID     string    `json:"id"`
	Kind   string    `json:"kind"`
	Target string    `json:"target"`
	Name   string    `json:"name"` // of the server, then
	At     time.Time `json:"at"`
	By     string    `json:"by"`
}

// keepDone is how many are remembered.
const keepDone = 20

func (s *Service) done(ctx context.Context) ([]Done, error) {
	v, err := s.d.Store.GetSetting(ctx, doneSetting)
	if errors.Is(err, store.ErrNotFound) {
		return []Done{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := []Done{}
	return out, json.Unmarshal([]byte(v), &out)
}

func (s *Service) saveDone(ctx context.Context, l []Done) error {
	b, err := json.Marshal(l[:min(len(l), keepDone)])
	if err != nil {
		return err
	}
	return s.d.Store.SetSetting(ctx, doneSetting, string(b))
}

// Fix does what the page offers. people are put on the whitelist first.
func (s *Service) Fix(ctx context.Context, x Fix, people []string, by string) error {
	r, err := s.Look(ctx)
	if err != nil {
		return err
	}
	offered := slices.ContainsFunc(r.Checks, func(c Check) bool {
		return c.Fix != nil && *c.Fix == x || slices.ContainsFunc(c.Items, func(i Item) bool { return i.Fix != nil && *i.Fix == x })
	})
	if !offered || x.Kind == FixPanel { // closing the panel has its own way
		return ErrUnknownFix
	}
	name := ""
	if in, err := s.d.Instances.Get(ctx, x.Target); err == nil {
		name = in.Name
	}
	if x.Kind == FixWhitelist {
		for _, p := range people {
			if err := s.allow(ctx, x.Target, p); err != nil {
				return err
			}
		}
	}
	if err := s.set(ctx, x, true); err != nil {
		return err
	}
	return s.saveDone(ctx, append([]Done{{ID: strconv.FormatInt(s.d.Now().UnixNano(), 36), Kind: x.Kind, Target: x.Target, Name: name, At: s.d.Now(), By: by}}, r.Done...))
}

// Undo puts back what a fix changed.
func (s *Service) Undo(ctx context.Context, id string) (Done, error) {
	l, err := s.done(ctx)
	if err != nil {
		return Done{}, err
	}
	i := slices.IndexFunc(l, func(d Done) bool { return d.ID == id })
	if i < 0 {
		return Done{}, ErrUnknownFix
	}
	d := l[i]
	if err := s.set(ctx, Fix{d.Kind, d.Target}, false); err != nil {
		return d, err
	}
	return d, s.saveDone(ctx, slices.Delete(l, i, i+1))
}

// set does a fix, or puts back how it was.
func (s *Service) set(ctx context.Context, x Fix, fixed bool) error {
	switch x.Kind {
	case FixFence:
		return s.d.Gate.SetFence(ctx, fixed)
	case FixHome:
		if err := s.d.Store.SetHomeAccess(ctx, x.Target, !fixed); err != nil {
			return err
		}
		s.d.Gate.Changed()
		return nil
	case FixForward:
		if x.Target != SiteTarget {
			return s.d.Network.SetForwarding(ctx, x.Target, !fixed)
		}
		st := s.d.JoinSite.Settings(ctx)
		st.Forward = !fixed
		return s.d.JoinSite.Set(ctx, st)
	case FixWhitelist:
		in, err := s.d.Instances.Get(ctx, x.Target)
		if err != nil {
			return err
		}
		t, err := s.d.Instances.Template(in)
		if err != nil {
			return err
		}
		if t.Access == nil || t.Access.Setting == "" {
			return ErrUnknownFix
		}
		_, err = s.d.Instances.SaveSettings(ctx, x.Target, map[string]any{t.Access.Setting: fixed})
		return err
	}
	return ErrUnknownFix
}

func (s *Service) allow(ctx context.Context, id, name string) error {
	p, err := s.d.Instances.People(ctx, id)
	if err != nil {
		return err
	}
	for _, x := range p.Players {
		if x.Name == name {
			_, err := s.d.Instances.PlayerAction(ctx, id, instances.PlayerRequest{Action: instances.ActionAllow, Name: x.Name, AccountID: x.AccountID})
			return err
		}
	}
	return ErrUnknownFix
}
