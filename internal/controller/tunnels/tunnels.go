// SPDX-License-Identifier: AGPL-3.0-or-later

package tunnels

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"

	"github.com/azzzooiho/hearthkeep/internal/controller/instances"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
	"github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1/agentv1connect"
	"github.com/azzzooiho/hearthkeep/internal/helper"
	"github.com/azzzooiho/hearthkeep/internal/say"
)

// Things the owner can do something about.
var (
	ErrConnected = say.New("an account is connected already. Disconnect it first")
	ErrNoAccount = say.New("connect a playit.gg account first")
	ErrFailed    = say.New("playit.gg did not do it")
)

// How often the state at the provider is looked at: often while something
// is being set up, else rarely.
const (
	busyEvery = 4 * time.Second
	calmEvery = time.Minute
	// busyFor is how long after a change it counts as being set up.
	busyFor = 3 * time.Minute
	// refusedWait is how long a refusal stands before asking again.
	refusedWait = 10 * time.Minute

	linkEvery = 3 * time.Second
	linkFor   = 20 * time.Minute

	startWaitMin = 5 * time.Second
	startWaitMax = 5 * time.Minute
	// lastingRun is how long the program must run to count as working.
	lastingRun = 2 * time.Minute
)

// Deps are what the tunnels need.
type Deps struct {
	Store     *store.Store
	Box       store.Sealer
	Provider  Provider
	Agent     agentv1connect.AgentServiceClient
	Instances *instances.Manager
	// Apply brings the machine's firewall up to date and reports whether it
	// follows. The program never runs without it.
	Apply func(ctx context.Context) error
	// Closed reports whether the gates are closed.
	Closed func() bool
	Audit  func(ctx context.Context, action, target string, details map[string]any)
	Log    *slog.Logger
	Now    func() time.Time
	// Quick makes waits short in tests.
	Quick bool
}

// Service keeps every switched-on server's tunnel as it should be.
type Service struct {
	d    Deps
	poke chan struct{}

	work sync.Mutex // one look at a time

	mu        sync.RWMutex
	link      *link
	account   *Account
	seen      time.Time // when the account was last read
	problem   Problem   // about the connection as a whole
	detail    string
	running   bool
	busyUntil time.Time
	state     map[string]portState // by instance + "/" + port
	host      string               // this machine, as the program sees it

	startAfter time.Time
	startWait  time.Duration
}

// portState is how one tunnel is.
type portState struct {
	remote  *Remote
	problem Problem
	detail  string
	until   time.Time // do not ask again before
}

type link struct {
	code, url string
	state     LinkState
	err       string
	cancel    context.CancelFunc
}

// New makes the service. Run starts it.
func New(d Deps) *Service {
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.Closed == nil {
		d.Closed = func() bool { return false }
	}
	return &Service{d: d, poke: make(chan struct{}, 1), state: map[string]portState{}}
}

func (s *Service) keySetting() string { return "tunnels." + s.d.Provider.Name() + ".key" }

func (s *Service) key(ctx context.Context) (string, error) {
	return s.d.Store.SecretSetting(ctx, s.d.Box, s.keySetting())
}

// Changed says that a server, its ports or its choice changed.
func (s *Service) Changed() {
	s.mu.Lock()
	s.busyUntil = s.d.Now().Add(busyFor)
	for k, st := range s.state {
		st.until = time.Time{}
		s.state[k] = st
	}
	s.mu.Unlock()
	select {
	case s.poke <- struct{}{}:
	default:
	}
}

// Run keeps the tunnels until ctx ends. The program keeps running over a
// restart of the panel, so that nobody is thrown out of a game.
func (s *Service) Run(ctx context.Context) {
	s.Changed()
	<-s.poke
	for {
		s.Reconcile(ctx)
		s.mu.RLock()
		wait := calmEvery
		if s.d.Now().Before(s.busyUntil) {
			wait = busyEvery
		}
		s.mu.RUnlock()
		if s.d.Quick {
			wait = 50 * time.Millisecond
		}
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-s.poke:
			t.Stop()
		case <-t.C:
		}
	}
}

// ---- connecting an account ----

// Connect starts connecting an account and returns the page to approve it.
func (s *Service) Connect(ctx context.Context) (string, error) {
	if k, err := s.key(ctx); err != nil {
		return "", err
	} else if k != "" {
		return "", ErrConnected
	}
	code, err := s.d.Provider.NewCode()
	if err != nil {
		return "", err
	}
	s.StopConnecting()
	lctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), linkFor)
	l := &link{code: code, url: s.d.Provider.ApprovalURL(code), state: LinkWaiting, cancel: cancel}
	s.mu.Lock()
	s.link = l
	s.mu.Unlock()
	go s.follow(lctx, l)
	return l.url, nil
}

// StopConnecting forgets a try that is not approved yet.
func (s *Service) StopConnecting() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.link != nil {
		s.link.cancel()
		s.link = nil
	}
}

func (s *Service) follow(ctx context.Context, l *link) {
	defer l.cancel()
	every := linkEvery
	if s.d.Quick {
		every = 20 * time.Millisecond
	}
	set := func(st LinkState, msg string) bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.link != l {
			return false
		}
		if st != "" {
			l.state = st
		}
		l.err = msg
		return true
	}
	for {
		st, key, err := s.d.Provider.Poll(ctx, l.code)
		switch {
		case ctx.Err() != nil:
			set(LinkExpired, "")
			return
		case err != nil:
			// The code is as good as the key: it must not reach the log.
			set("", strings.ReplaceAll(err.Error(), l.code, "…"))
		case st == LinkApproved:
			if !set("", "") {
				return // cancelled meanwhile
			}
			if err := s.SetKey(ctx, key); err != nil {
				s.d.Log.Error("save the tunnel's key", "err", err)
				set(LinkRejected, err.Error())
				return
			}
			s.mu.Lock()
			if s.link == l {
				s.link = nil
			}
			s.mu.Unlock()
			return
		default:
			set(st, "")
			if st == LinkRejected || st == LinkExpired {
				return
			}
		}
		select {
		case <-ctx.Done():
		case <-time.After(every):
		}
	}
}

// SetKey stores an account's key, encrypted.
func (s *Service) SetKey(ctx context.Context, key string) error {
	if err := s.d.Store.SetSecretSetting(ctx, s.d.Box, s.keySetting(), key); err != nil {
		return err
	}
	s.mu.Lock()
	s.problem, s.detail, s.account = "", "", nil
	s.mu.Unlock()
	s.audit(ctx, "tunnel.connected", "", nil)
	s.Changed()
	return nil
}

func (s *Service) audit(ctx context.Context, action, target string, details map[string]any) {
	if s.d.Audit != nil {
		s.d.Audit(ctx, action, target, details)
	}
}

// Disconnect removes the panel's tunnels and forgets the key. left is true
// when the provider could not be asked, so that tunnels may remain there.
func (s *Service) Disconnect(ctx context.Context) (left bool, err error) {
	s.StopConnecting()
	s.work.Lock()
	defer s.work.Unlock()
	key, err := s.key(ctx)
	if err != nil {
		return false, err
	}
	if err := s.stopProgram(ctx); err != nil {
		return false, err
	}
	rows, err := s.d.Store.Tunnels(ctx, s.d.Provider.Name())
	if err != nil {
		return false, err
	}
	for _, r := range rows {
		if key == "" {
			break
		}
		if err := s.d.Provider.Delete(ctx, key, r.RemoteID); err != nil && !errors.Is(err, ErrGone) {
			s.d.Log.Warn("remove a tunnel", "instance", r.InstanceID, "port", r.PortName, "err", err)
			left = true
		}
	}
	if err := s.d.Store.ForgetTunnels(ctx, s.d.Provider.Name()); err != nil {
		return left, err
	}
	if err := s.d.Store.SetSecretSetting(ctx, s.d.Box, s.keySetting(), ""); err != nil {
		return left, err
	}
	s.mu.Lock()
	s.account, s.problem, s.detail = nil, "", ""
	clear(s.state)
	s.mu.Unlock()
	s.applied(ctx)
	return left, nil
}

// applied tells the firewall about fewer ports; it follows later if it
// cannot now, and the program is stopped anyway.
func (s *Service) applied(ctx context.Context) {
	if err := s.d.Apply(ctx); err != nil {
		s.d.Log.Warn("take the tunnel's ports out of the firewall", "err", err)
	}
}

// ---- the program ----

func (s *Service) stopProgram(ctx context.Context) error {
	_, err := s.d.Agent.StopTunnel(ctx, connect.NewRequest(&agentv1.StopTunnelRequest{Provider: s.d.Provider.Name()}))
	if err == nil {
		s.mu.Lock()
		s.running = false
		s.startWait, s.startAfter = 0, time.Time{}
		s.mu.Unlock()
	}
	return err
}

// CloseNow stops the program at once. The tunnels keep their addresses.
func (s *Service) CloseNow(ctx context.Context) error {
	s.work.Lock()
	defer s.work.Unlock()
	return s.stopProgram(ctx)
}

// Active reports whether any server uses the tunnel.
func (s *Service) Active(ctx context.Context) (bool, error) {
	if k, err := s.key(ctx); err != nil || k == "" {
		return false, err
	}
	all, err := s.d.Store.Instances(ctx)
	return slices.ContainsFunc(all, func(in store.Instance) bool { return in.Tunnel }), err
}

func (s *Service) startProgram(ctx context.Context, key string) error {
	name := s.d.Provider.Name()
	st, err := s.d.Agent.GetTunnel(ctx, connect.NewRequest(&agentv1.GetTunnelRequest{Provider: name}))
	if err != nil {
		return err
	}
	now := s.d.Now()
	s.mu.Lock()
	s.running = st.Msg.GetRunning()
	if s.running {
		if now.Unix()-st.Msg.GetStartedAtUnix() > int64(lastingRun.Seconds()) {
			s.startWait = 0
		}
		s.mu.Unlock()
		return nil
	}
	if now.Before(s.startAfter) {
		s.mu.Unlock()
		return errProgram
	}
	s.startWait = min(max(s.startWait*2, startWaitMin), startWaitMax)
	s.startAfter = now.Add(s.startWait)
	s.mu.Unlock()
	if l := st.Msg.GetLog(); len(l) > 0 {
		s.d.Log.Warn("the tunnel's program ended; starting it again", "said", l[len(l)-1])
	}
	if _, err := s.d.Agent.StartTunnel(ctx, connect.NewRequest(&agentv1.StartTunnelRequest{Provider: name, Key: key})); err != nil {
		return err
	}
	s.mu.Lock()
	s.running = true
	s.mu.Unlock()
	return nil
}

var errProgram = errors.New("the tunnel's program does not keep running")

// ---- keeping the tunnels right ----

// Ports lists what the program may reach. The firewall asks for it, also
// right after a start, so it depends on nothing but what is stored.
func (s *Service) Ports(ctx context.Context) ([]helper.GatePort, error) {
	if s.d.Closed() {
		return nil, nil
	}
	if k, err := s.key(ctx); err != nil || k == "" {
		return nil, err
	}
	all, err := s.d.Store.Instances(ctx)
	if err != nil {
		return nil, err
	}
	var out []helper.GatePort
	for _, in := range all {
		if !in.Tunnel {
			continue
		}
		t, err := s.d.Instances.Template(in)
		if err != nil {
			continue
		}
		for _, g := range groups(in, t) {
			out = append(out, g.firewall()...)
		}
	}
	return out, nil
}

type want struct {
	in   store.Instance
	g    group
	game string
}

func stateKey(instance, port string) string { return instance + "/" + port }

// Reconcile looks at everything once and puts right what it can.
func (s *Service) Reconcile(ctx context.Context) {
	s.work.Lock()
	defer s.work.Unlock()
	if err := s.reconcile(ctx); err != nil && ctx.Err() == nil {
		s.d.Log.Warn("tunnels", "err", err)
	}
}

func (s *Service) fail(p Problem, detail string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.problem, s.detail = p, detail
}

func (s *Service) reconcile(ctx context.Context) error {
	key, err := s.key(ctx)
	if err != nil {
		return err
	}
	if key == "" || s.d.Closed() {
		s.mu.RLock()
		running := s.running
		s.mu.RUnlock()
		if running || key != "" {
			return s.stopIfRunning(ctx)
		}
		return nil
	}
	all, err := s.d.Store.Instances(ctx)
	if err != nil {
		return err
	}
	wanted := map[string]want{}
	for _, in := range all {
		if !in.Tunnel {
			continue
		}
		t, err := s.d.Instances.Template(in)
		if err != nil {
			continue // its tunnel stays as it is
		}
		for _, g := range groups(in, t) {
			wanted[stateKey(in.ID, g.port.Name)] = want{in, g, t.Name}
		}
	}
	rows, err := s.d.Store.Tunnels(ctx, s.d.Provider.Name())
	if err != nil {
		return err
	}
	have := map[string]store.Tunnel{}
	for _, r := range rows {
		have[stateKey(r.InstanceID, r.PortName)] = r
	}

	host := ""
	if len(wanted) == 0 {
		if err := s.stopIfRunning(ctx); err != nil {
			return err
		}
	} else {
		if host, err = s.prepare(ctx, key); err != nil {
			return nil //nolint:nilerr // written down as the problem
		}
	}

	a, err := s.d.Provider.Account(ctx, key)
	if err != nil {
		p, code := problemOf(err)
		s.fail(p, code)
		if p == ProblemKey {
			// The computer was removed at the provider: nothing works with
			// this key any more.
			return s.stopIfRunning(ctx)
		}
		return nil
	}
	s.mu.Lock()
	s.account, s.seen, s.problem, s.detail, s.host = &a, s.d.Now(), "", "", host
	for k := range s.state {
		if _, ok := wanted[k]; !ok {
			delete(s.state, k)
		}
	}
	s.mu.Unlock()

	for k, w := range wanted {
		s.keep(ctx, key, host, a, k, w, have[k])
	}
	// What is not wanted any more, also of servers that were deleted.
	for k, r := range have {
		if _, ok := wanted[k]; ok || s.stays(all, r) {
			continue
		}
		if err := s.d.Provider.Delete(ctx, key, r.RemoteID); err != nil && !errors.Is(err, ErrGone) {
			s.d.Log.Warn("remove a tunnel; trying again later", "instance", r.InstanceID, "port", r.PortName, "err", err)
			continue
		}
		if err := s.d.Store.ForgetTunnel(ctx, r); err != nil {
			return err
		}
		s.d.Log.Info("tunnel removed", "instance", r.InstanceID, "port", r.PortName)
	}
	return nil
}

// stays keeps the tunnel of a server whose template cannot be read now.
func (s *Service) stays(all []store.Instance, r store.Tunnel) bool {
	i := slices.IndexFunc(all, func(in store.Instance) bool { return in.ID == r.InstanceID })
	if i < 0 || !all[i].Tunnel {
		return false
	}
	_, err := s.d.Instances.Template(all[i])
	return err != nil
}

func (s *Service) stopIfRunning(ctx context.Context) error {
	st, err := s.d.Agent.GetTunnel(ctx, connect.NewRequest(&agentv1.GetTunnelRequest{Provider: s.d.Provider.Name()}))
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.running = st.Msg.GetRunning()
	s.mu.Unlock()
	if !st.Msg.GetRunning() && st.Msg.GetStartedAtUnix() == 0 {
		return nil // nothing there
	}
	if err := s.stopProgram(ctx); err != nil {
		return err
	}
	s.applied(ctx)
	return nil
}

// prepare gets the program running, behind the firewall.
func (s *Service) prepare(ctx context.Context, key string) (string, error) {
	res, err := s.d.Agent.PrepareTunnel(ctx, connect.NewRequest(&agentv1.PrepareTunnelRequest{Provider: s.d.Provider.Name()}))
	if err != nil {
		s.fail(ProblemProgram, plain(err))
		return "", err
	}
	if err := s.d.Apply(ctx); err != nil {
		// Without the firewall, someone in the owner's account at the
		// provider could lead a tunnel to the panel.
		s.fail(ProblemFirewall, err.Error())
		if serr := s.stopIfRunning(ctx); serr != nil {
			s.d.Log.Error("stop the tunnel's program", "err", serr)
		}
		return "", err
	}
	if err := s.startProgram(ctx, key); err != nil {
		s.fail(ProblemProgram, plain(err))
		return "", err
	}
	return res.Msg.GetHostAddress(), nil
}

func plain(err error) string {
	var c *connect.Error
	if errors.As(err, &c) {
		return c.Message()
	}
	return err.Error()
}

// keep creates or corrects one tunnel.
func (s *Service) keep(ctx context.Context, key, host string, a Account, k string, w want, row store.Tunnel) {
	s.mu.RLock()
	st := s.state[k]
	s.mu.RUnlock()
	save := func(n portState) {
		s.mu.Lock()
		s.state[k] = n
		s.mu.Unlock()
	}
	m := mark(w.in.ID, w.g.port.Name)
	r, ok := own(a.Tunnels, row.RemoteID, m)
	to := Target{Host: host, Port: w.g.port.Port, RealAddresses: w.in.TunnelReal && w.g.tpl.Game == templates.TunnelJava}
	if !ok {
		switch {
		case w.g.apart:
			save(portState{problem: ProblemPortsApart})
			return
		case s.d.Provider.NeedsPaid(w.g.kind) && !a.Paid:
			save(portState{problem: ProblemPaid})
			return
		case s.d.Now().Before(st.until):
			return
		}
		id, err := s.d.Provider.Create(ctx, key, Want{Name: tunnelName(w.in.Name, m), Software: w.game, Kind: w.g.kind, To: to})
		if err != nil {
			p, code := problemOf(err)
			n := portState{problem: p, detail: code, until: s.d.Now().Add(refusedWait)}
			if p == ProblemNotReady || p == ProblemOffline {
				n.until = time.Time{} // the program was started seconds ago
			}
			save(n)
			s.d.Log.Warn("create a tunnel", "instance", w.in.ID, "port", w.g.port.Name, "err", err)
			return
		}
		s.d.Log.Info("tunnel created", "instance", w.in.ID, "port", w.g.port.Name)
		if err := s.d.Store.SaveTunnel(ctx, store.Tunnel{Provider: s.d.Provider.Name(), InstanceID: w.in.ID, PortName: w.g.port.Name, RemoteID: id}); err != nil {
			s.d.Log.Error("write a tunnel down", "err", err) // found again by its name
		}
		save(portState{remote: &Remote{ID: id, Pending: true}})
		s.mu.Lock()
		s.busyUntil = s.d.Now().Add(busyFor)
		s.mu.Unlock()
		return
	}
	n := portState{remote: &r, problem: r.Problem, detail: r.Detail}
	if r.To != to {
		if err := s.d.Provider.Point(ctx, key, r.ID, to); err != nil {
			p, code := problemOf(err)
			n.problem, n.detail = cmp.Or(n.problem, p), code
			s.d.Log.Warn("point a tunnel", "instance", w.in.ID, "port", w.g.port.Name, "err", err)
		} else {
			r.To = to
		}
	}
	addr := join(r, w.g)
	if row.RemoteID != r.ID || row.Address != addr.Address || row.Host != addr.Host || row.Port != r.Port {
		if err := s.d.Store.SaveTunnel(ctx, store.Tunnel{
			Provider: s.d.Provider.Name(), InstanceID: w.in.ID, PortName: w.g.port.Name, RemoteID: r.ID, Address: addr.Address, Host: addr.Host, Port: r.Port,
		}); err != nil {
			s.d.Log.Error("write a tunnel down", "err", err)
		}
	}
	save(n)
}

// join is what players type for a tunnel.
func join(r Remote, g group) instances.At {
	at := instances.At{Address: r.Address, Host: r.Host, Port: r.Port}
	if g.tpl.JoinPort > 0 && r.Host != "" {
		at.Port, at.Address = g.tpl.JoinPort, r.Host
	}
	return at
}

// BeforeStart gives a server the port its tunnel has on the internet, for
// games that tell players their port.
func (s *Service) BeforeStart(ctx context.Context, id string) {
	in, err := s.d.Store.Instance(ctx, id)
	if err != nil || !in.Tunnel {
		return
	}
	t, err := s.d.Instances.Template(in)
	if err != nil {
		return
	}
	rows, err := s.d.Store.Tunnels(ctx, s.d.Provider.Name())
	if err != nil {
		return
	}
	ports := map[string]int{}
	for _, g := range groups(in, t) {
		if !g.tpl.SamePort {
			continue
		}
		for _, r := range rows {
			if r.InstanceID == id && r.PortName == g.port.Name && r.Port != 0 && r.Port != g.port.Port {
				ports[g.port.Name] = r.Port
				for _, w := range g.with {
					if t.PortByName(w.Name).Follows == "" {
						ports[w.Name] = r.Port
					}
				}
			}
		}
	}
	if len(ports) == 0 {
		return
	}
	if _, err := s.d.Instances.SetPorts(ctx, id, ports); err != nil {
		s.d.Log.Warn("give a server the port of its tunnel", "instance", id, "err", err)
		return
	}
	s.audit(ctx, "tunnel.port", "instance:"+id, map[string]any{"ports": ports})
}

// Token returns what a server signs in with to let Bedrock players in.
func (s *Service) Token(_ context.Context, id string) (token, endpoint string) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for k, st := range s.state {
		if strings.HasPrefix(k, id+"/") && st.remote != nil && st.remote.Token != "" {
			return st.remote.Token, st.remote.TokenEndpoint
		}
	}
	return "", ""
}

// ---- what the panel shows ----

// ProblemPortsApart means a game's two ports have different numbers, which a
// tunnel cannot carry.
const ProblemPortsApart Problem = "ports_apart"

// Status is the connection as a whole.
type Status struct {
	Provider  string
	Connected bool
	// LinkURL and LinkState are about a try to connect an account.
	LinkURL   string
	LinkState LinkState
	LinkError string
	// Account is nil until it was read once.
	Account *Account
	Problem Problem
	Detail  string
	Running bool
	Closed  bool
	// Servers lists who uses it.
	Servers []string
}

// Status describes the connection.
func (s *Service) Status(ctx context.Context) (Status, error) {
	key, err := s.key(ctx)
	if err != nil {
		return Status{}, err
	}
	st := Status{Provider: s.d.Provider.Name(), Connected: key != "", Closed: s.d.Closed(), Servers: []string{}}
	all, err := s.d.Store.Instances(ctx)
	if err != nil {
		return st, err
	}
	for _, in := range all {
		if in.Tunnel {
			st.Servers = append(st.Servers, in.ID)
		}
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.link != nil {
		st.LinkURL, st.LinkState, st.LinkError = s.link.url, s.link.state, s.link.err
	}
	st.Account, st.Problem, st.Detail, st.Running = s.account, s.problem, s.detail, s.running
	return st, nil
}

// Server is a server's use of the tunnel.
type Server struct {
	// Possible is false for games without a port for players.
	Possible bool
	View     instances.TunnelView
	Ports    []PortView
	// Problem is about the connection as a whole.
	Problem Problem
	Detail  string
	// Ready means players can join through every tunnel now.
	Ready bool
}

// PortView is one tunnel of a server.
type PortView struct {
	Name, Label  string
	Protocol     string
	Port         int
	Address      string // empty until there is one
	Host         string
	JoinPort     int
	NeedsPaid    bool
	Experimental bool
	Untested     bool
	// NewPort is the port the server gets at its next start.
	NewPort int
	Pending bool
	Problem Problem
	Detail  string
}

// Server describes a server's tunnels, or what they would be.
func (s *Service) Server(ctx context.Context, id string) (Server, error) {
	v, err := s.d.Instances.Tunnel(ctx, id)
	if err != nil {
		return Server{}, err
	}
	in, err := s.d.Store.Instance(ctx, id)
	if err != nil {
		return Server{}, err
	}
	t, err := s.d.Instances.Template(in)
	if err != nil {
		return Server{}, err
	}
	rows, err := s.d.Store.Tunnels(ctx, s.d.Provider.Name())
	if err != nil {
		return Server{}, err
	}
	out := Server{View: v, Ports: []PortView{}}
	s.mu.RLock()
	defer s.mu.RUnlock()
	paid := s.account != nil && s.account.Paid
	out.Problem, out.Detail = s.problem, s.detail
	gs := groups(in, t)
	out.Possible = len(gs) > 0
	out.Ready = in.Tunnel && out.Possible && s.problem == "" && s.running && !s.d.Closed()
	for _, g := range gs {
		p := PortView{
			Name: g.port.Name, Label: g.label, Protocol: g.kind.Protocol, Port: g.port.Port,
			NeedsPaid: s.d.Provider.NeedsPaid(g.kind) && !paid, Experimental: g.tpl.Experimental, Untested: g.tpl.Untested || s.d.Provider.NeedsPaid(g.kind),
		}
		if g.apart {
			p.Problem = ProblemPortsApart
		}
		if in.Tunnel {
			for _, r := range rows {
				if r.InstanceID == id && r.PortName == g.port.Name {
					p.Address, p.Host, p.JoinPort = r.Address, r.Host, cmp.Or(g.tpl.JoinPort, r.Port)
					if g.tpl.SamePort && r.Port != 0 && r.Port != g.port.Port {
						p.NewPort = r.Port
					}
				}
			}
			st, known := s.state[stateKey(id, g.port.Name)]
			p.Problem, p.Detail = cmp.Or(st.problem, p.Problem), st.detail
			p.Pending = !known || st.remote == nil && st.problem == "" || st.remote != nil && st.remote.Pending
			if p.Problem != "" || p.Pending || p.Address == "" || p.NewPort != 0 {
				out.Ready = false
			}
		}
		out.Ports = append(out.Ports, p)
	}
	return out, nil
}

// Addresses returns where players find each port of a server through the
// tunnel, or nil when it does not use one. Ports without a working address
// are missing.
func (s *Service) Addresses(ctx context.Context, id string) (map[string]instances.At, error) {
	in, err := s.d.Store.Instance(ctx, id)
	if err != nil || !in.Tunnel {
		return nil, err
	}
	t, err := s.d.Instances.Template(in)
	if err != nil {
		return nil, err
	}
	rows, err := s.d.Store.Tunnels(ctx, s.d.Provider.Name())
	if err != nil {
		return nil, err
	}
	out := map[string]instances.At{}
	for _, g := range groups(in, t) {
		for _, r := range rows {
			if r.InstanceID != id || r.PortName != g.port.Name || r.Address == "" {
				continue
			}
			at := instances.At{Address: r.Address, Host: r.Host, Port: cmp.Or(g.tpl.JoinPort, r.Port)}
			for _, name := range portNames(g) {
				x := at
				if f := t.PortByName(name); f.Follows == g.port.Name {
					x.Port++
					x.Address = net.JoinHostPort(x.Host, strconv.Itoa(x.Port))
				}
				out[name] = x
			}
		}
	}
	return out, nil
}

// Set changes how a server uses the tunnel.
func (s *Service) Set(ctx context.Context, id string, c instances.TunnelChoice) error {
	if c.On {
		if k, err := s.key(ctx); err != nil {
			return err
		} else if k == "" {
			return ErrNoAccount
		}
		v, err := s.Server(ctx, id)
		if err != nil {
			return err
		}
		if v.Possible && !slices.ContainsFunc(v.Ports, func(p PortView) bool { return !p.NeedsPaid }) {
			return ErrPaid
		}
	}
	if err := s.d.Instances.SetTunnel(ctx, id, c); err != nil {
		return err
	}
	s.Changed()
	return nil
}

// String keeps the code out of logs.
func (l *link) String() string { return fmt.Sprintf("link(%s)", l.state) }
