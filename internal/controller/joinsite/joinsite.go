// SPDX-License-Identifier: AGPL-3.0-or-later

// Package joinsite runs the public join page: a website of its own that can
// do nothing but show the page behind a link and take requests. It listens
// on its own port, so the panel itself never has to be reachable from the
// internet. It is off until an admin turns it on.
package joinsite

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/controller/httpx"
	"github.com/azzzooiho/hearthkeep/internal/say"
)

// DefaultPort is used until another one is chosen.
const DefaultPort = 8443

// maxVisitors is how many connections are open at once; more have to wait.
const maxVisitors = 128

const (
	settingOn      = "joinsite.enabled"
	settingPort    = "joinsite.port"
	settingForward = "joinsite.forward"
)

// Store keeps the settings.
type Store interface {
	GetSetting(ctx context.Context, key string) (string, error)
	SetSetting(ctx context.Context, key, value string) error
}

// Names is the DuckDNS name the page is reached by.
type Names interface {
	// DuckName is the name without .duckdns.org, or "" when DuckDNS is off.
	DuckName(ctx context.Context) string
	SetDuckText(ctx context.Context, text string) error
	Changed()
}

// Deps are the service's collaborators.
type Deps struct {
	Store Store
	Names Names
	// Handler is the website.
	Handler http.Handler
	// Dir keeps the certificate and its keys.
	Dir string
	// OwnPorts are the panel's TCP ports.
	OwnPorts []int
	// Closed reports whether the gates are closed.
	Closed func() bool
	Log    *slog.Logger

	// Replaced by tests: the certificate authority, how it is reached, and
	// how long and where to look whether the text on the name is visible.
	Directory  string
	HTTP       *http.Client
	LookupText func(ctx context.Context, name string) ([]string, error)
	TextWait   time.Duration
	Listen     func(ctx context.Context, port int) (net.Listener, error)
	Now        func() time.Time
}

// Settings are what an admin chooses.
type Settings struct {
	On   bool
	Port int
	// Forward asks the router to let visitors in.
	Forward bool
}

// States of the page.
const (
	StateOff     = "off"
	StateWorking = "working" // getting its certificate
	StateOn      = "on"
	StateFailed  = "failed"
	StateClosed  = "closed" // with the gates
)

// Status is how the page is doing.
type Status struct {
	Settings
	State string
	// Problem says what is wrong, in plain words.
	Problem string
	// URL is the address in front of /join/…, once the page works.
	URL string
	// CertificateUntil is when the certificate runs out.
	CertificateUntil time.Time
}

// ErrInvalid is a setting that cannot be used.
var ErrInvalid = errors.New("invalid request")

// Service runs the page.
type Service struct {
	d    Deps
	cert certs

	kick chan struct{}

	mu      sync.Mutex
	state   string
	problem string
	url     string
}

// New returns the service. Run starts it.
func New(d Deps) *Service {
	if d.HTTP == nil {
		d.HTTP = &http.Client{Timeout: 30 * time.Second}
	}
	if d.LookupText == nil {
		d.LookupText = net.DefaultResolver.LookupTXT
	}
	if d.TextWait == 0 {
		d.TextWait = 2 * time.Minute
	}
	if d.Listen == nil {
		d.Listen = func(ctx context.Context, port int) (net.Listener, error) {
			return (&net.ListenConfig{}).Listen(ctx, "tcp", ":"+strconv.Itoa(port))
		}
	}
	if d.Closed == nil {
		d.Closed = func() bool { return false }
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.Log == nil {
		d.Log = slog.Default()
	}
	s := &Service{d: d, kick: make(chan struct{}, 1), state: StateOff}
	s.cert.d = &s.d
	return s
}

// Settings returns what was chosen.
func (s *Service) Settings(ctx context.Context) Settings {
	out := Settings{Port: DefaultPort}
	v, _ := s.d.Store.GetSetting(ctx, settingOn)
	out.On = v == "on"
	v, _ = s.d.Store.GetSetting(ctx, settingForward)
	out.Forward = v == "on"
	v, _ = s.d.Store.GetSetting(ctx, settingPort)
	if n, err := strconv.Atoi(v); err == nil {
		out.Port = n
	}
	return out
}

// Port returns the port to keep open, 0 while the page is off, and whether
// the router should forward it. It is what the network service asks.
func (s *Service) Port(ctx context.Context) (port int, forward bool) {
	if c := s.Settings(ctx); c.On {
		return c.Port, c.Forward
	}
	return 0, false
}

// Status returns how the page is doing.
func (s *Service) Status(ctx context.Context) Status {
	out := Status{Settings: s.Settings(ctx)}
	s.mu.Lock()
	out.State, out.Problem, out.URL = s.state, s.problem, s.url
	s.mu.Unlock()
	out.CertificateUntil = s.cert.until()
	switch {
	case !out.On:
		out.State, out.Problem, out.URL = StateOff, "", ""
	case s.d.Closed():
		out.State, out.Problem, out.URL = StateClosed, "", ""
	case out.State == StateOff:
		out.State = StateWorking
	}
	return out
}

// Set saves the settings and applies them.
func (s *Service) Set(ctx context.Context, c Settings) error {
	if c.Port < 1024 || c.Port > 65535 {
		return say.Errorf("%w: the port must be between 1024 and 65535", ErrInvalid)
	}
	for _, p := range s.d.OwnPorts {
		if p == c.Port {
			return say.Errorf("%w: port %d belongs to the panel itself, which must stay private; choose another one", ErrInvalid, p)
		}
	}
	old := s.Settings(ctx)
	if c.On && s.d.Names.DuckName(ctx) == "" {
		return say.Errorf("%w: the join page needs your DuckDNS name; set it up on this page first", ErrInvalid)
	}
	if c.On && (!old.On || old.Port != c.Port) {
		lis, err := s.d.Listen(ctx, c.Port)
		if err != nil {
			return say.Errorf("%w: port %d is already used by something else; choose another one", ErrInvalid, c.Port)
		}
		_ = lis.Close()
	}
	for k, v := range map[string]string{settingOn: onOff(c.On), settingForward: onOff(c.Forward), settingPort: strconv.Itoa(c.Port)} {
		if err := s.d.Store.SetSetting(ctx, k, v); err != nil {
			return err
		}
	}
	s.cert.retryNow()
	s.Changed()
	s.d.Names.Changed()
	return nil
}

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

// CloseNow waits until the website is closed with the gates. active is false
// when it was off anyway.
func (s *Service) CloseNow(ctx context.Context) (active bool, err error) {
	if !s.Settings(ctx).On {
		return false, nil
	}
	s.Changed()
	t := time.NewTicker(50 * time.Millisecond)
	defer t.Stop()
	for {
		s.mu.Lock()
		closed := s.state == StateClosed
		s.mu.Unlock()
		if closed {
			return true, nil
		}
		select {
		case <-ctx.Done():
			return true, ctx.Err()
		case <-t.C:
		}
	}
}

// Changed makes the service look at its settings and name again.
func (s *Service) Changed() {
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

func (s *Service) set(state, problem, url string) {
	s.mu.Lock()
	s.state, s.problem, s.url = state, problem, url
	s.mu.Unlock()
}

// running is the website while it listens.
type running struct {
	name string
	port int
	srv  *http.Server
	done chan struct{}
}

func (r *running) stop() {
	if r == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if r.srv.Shutdown(ctx) != nil {
		_ = r.srv.Close()
	}
	<-r.done
}

// Run keeps the website in the state the settings ask for until ctx ends.
func (s *Service) Run(ctx context.Context) {
	var now *running
	defer func() { now.stop() }()
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		now = s.apply(ctx, now)
		var ended chan struct{}
		if now != nil {
			ended = now.done
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-s.kick:
		case <-ended:
			now = nil // it stopped by itself; try again in a moment
			select {
			case <-ctx.Done():
				return
			case <-time.After(5 * time.Second):
			}
		}
	}
}

func (s *Service) apply(ctx context.Context, now *running) *running {
	c, name := s.Settings(ctx), s.d.Names.DuckName(ctx)
	if c.On && s.d.Closed() {
		if now != nil {
			now.stop()
		}
		s.set(StateClosed, "", "")
		return nil
	}
	if name != "" {
		name += ".duckdns.org"
	}
	if now != nil && (!c.On || now.name != name || now.port != c.Port) {
		now.stop()
		now = nil
	}
	switch {
	case !c.On:
		s.set(StateOff, "", "")
		return nil
	case name == "":
		s.set(StateFailed, "DuckDNS was turned off. The join page needs its name.", "")
		return nil
	}
	if now == nil {
		s.set(StateWorking, "", "")
	}
	if err := s.cert.ensure(ctx, name); err != nil {
		if ctx.Err() != nil {
			return now
		}
		if now == nil || !s.cert.valid(name) {
			now.stop()
			s.set(StateFailed, sentence(err), "")
			return nil
		}
		// The old certificate still works; it is tried again later.
		s.d.Log.Warn("join page: the certificate was not renewed yet", "err", err)
	}
	if now == nil {
		r, err := s.serve(ctx, name, c.Port)
		if err != nil {
			s.d.Log.Warn("join page", "err", err)
			s.set(StateFailed, fmt.Sprintf("Port %d is used by something else on this machine. Choose another one.", c.Port), "")
			return nil
		}
		now = r
		s.d.Log.Info("join page listening", "port", c.Port)
	}
	s.set(StateOn, "", fmt.Sprintf("https://%s:%d", name, c.Port))
	return now
}

func sentence(err error) string {
	msg := err.Error()
	msg = strings.ToUpper(msg[:1]) + msg[1:]
	if !strings.HasSuffix(msg, ".") {
		msg += "."
	}
	return msg
}

func (s *Service) serve(ctx context.Context, name string, port int) (*running, error) {
	lis, err := s.d.Listen(ctx, port)
	if err != nil {
		return nil, err
	}
	srv := &http.Server{
		Handler:           onlyName(name, port, s.d.Handler),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		// Long enough for a modpack file on a slow line.
		WriteTimeout:   10 * time.Minute,
		IdleTimeout:    30 * time.Second,
		MaxHeaderBytes: 8 << 10,
		TLSConfig: &tls.Config{
			MinVersion: tls.VersionTLS12,
			GetCertificate: func(h *tls.ClientHelloInfo) (*tls.Certificate, error) {
				return s.cert.get(name, h.ServerName)
			},
		},
		// Robots knock all day; that is not worth a warning each.
		ErrorLog: slog.NewLogLogger(s.d.Log.Handler(), slog.LevelDebug),
	}
	r := &running{name: name, port: port, srv: srv, done: make(chan struct{})}
	go func() {
		defer close(r.done)
		if err := srv.ServeTLS(newLimited(lis, maxVisitors), "", ""); err != nil && !errors.Is(err, http.ErrServerClosed) {
			s.d.Log.Error("join page stopped", "err", err)
		}
	}()
	return r, nil
}

// onlyName answers only visitors who used the page's own address.
func onlyName(name string, port int, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if host := r.Host; !strings.EqualFold(host, name) && !strings.EqualFold(host, net.JoinHostPort(name, strconv.Itoa(port))) {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// limited lets only so many connections be open at once, and only a part
// of them from one address, so a single visitor cannot take them all.
type limited struct {
	net.Listener
	slots chan struct{}

	mu  sync.Mutex
	per map[string]int
}

const maxPerVisitor = 16

func newLimited(l net.Listener, n int) net.Listener {
	return &limited{Listener: l, slots: make(chan struct{}, n), per: map[string]int{}}
}

func (l *limited) Accept() (net.Conn, error) {
	for {
		l.slots <- struct{}{}
		c, err := l.Listener.Accept()
		if err != nil {
			<-l.slots
			return nil, err
		}
		host, _, _ := net.SplitHostPort(c.RemoteAddr().String())
		host = httpx.Visitor(host)
		l.mu.Lock()
		full := l.per[host] >= maxPerVisitor
		if !full {
			l.per[host]++
		}
		l.mu.Unlock()
		if full {
			_ = c.Close()
			<-l.slots
			continue
		}
		return &limitedConn{Conn: c, free: func() {
			l.mu.Lock()
			if l.per[host]--; l.per[host] <= 0 {
				delete(l.per, host)
			}
			l.mu.Unlock()
			<-l.slots
		}}, nil
	}
}

type limitedConn struct {
	net.Conn
	once sync.Once
	free func()
}

func (c *limitedConn) Close() error {
	err := c.Conn.Close()
	c.once.Do(c.free)
	return err
}
