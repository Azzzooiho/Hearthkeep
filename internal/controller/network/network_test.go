// SPDX-License-Identifier: AGPL-3.0-or-later

package network

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	"github.com/azzzooiho/hearthkeep/internal/db"
	"github.com/azzzooiho/hearthkeep/internal/helper"
	"github.com/azzzooiho/hearthkeep/internal/netinfo"
	"github.com/azzzooiho/hearthkeep/internal/portmap"
	"github.com/azzzooiho/hearthkeep/internal/secrets"
)

const token = "a7c4d0ad-114e-40ef-ba1d-d217904a50f2"

type fakeInstances struct {
	st             *store.Store
	running, ready bool
	listeners      map[string]bool
	host           map[string]bool
}

func (f *fakeInstances) Get(ctx context.Context, id string) (store.Instance, error) {
	return f.st.Instance(ctx, id)
}
func (f *fakeInstances) List(ctx context.Context) ([]store.Instance, error) {
	return f.st.Instances(ctx)
}
func (f *fakeInstances) Template(in store.Instance) (*templates.Template, error) {
	t := &templates.Template{ID: in.TemplateID}
	for _, p := range in.Ports {
		tp := templates.Port{Name: p.Name, Protocol: p.Protocol, Default: p.Port, Public: p.Public}
		if in.TemplateID == "bedrock" {
			t.Runtime.Network = templates.NetworkHost
			tp.OnDemand = p.Protocol == "udp"
		}
		t.Ports = append(t.Ports, tp)
	}
	return t, nil
}
func (f *fakeInstances) Listeners(context.Context, string) (map[string]bool, error) {
	if f.listeners == nil {
		return nil, errors.New("no")
	}
	return f.listeners, nil
}
func (f *fakeInstances) OnHost(context.Context, store.Instance) (map[string]bool, error) {
	return f.host, nil
}
func (f *fakeInstances) Running(store.Instance) (bool, bool) { return f.running, f.ready }

type fakeRouter struct {
	wan      netip.Addr
	err      error // Add and Remove fail with it
	missing  bool  // no router answers
	lease    time.Duration
	open     map[portmap.Port]int // how often it was added
	searches int
}

func (r *fakeRouter) ExternalIP(context.Context) (netip.Addr, error) {
	if !r.wan.IsValid() {
		return r.wan, errors.New("unknown")
	}
	return r.wan, nil
}
func (r *fakeRouter) Add(_ context.Context, p portmap.Port, _ time.Duration) (time.Duration, error) {
	if r.err != nil {
		return 0, r.err
	}
	r.open[p]++
	return r.lease, nil
}
func (r *fakeRouter) Remove(_ context.Context, p portmap.Port) error {
	if r.err != nil {
		return r.err
	}
	delete(r.open, p)
	return nil
}

type fakeFirewall struct {
	res   helper.FirewallResult
	err   error
	calls []string
}

func (f *fakeFirewall) Firewall(_ context.Context, r helper.FirewallRequest) (helper.FirewallResult, error) {
	f.calls = append(f.calls, fmt.Sprintf("%s %s %d", r.Action, r.Protocol, r.Port))
	if f.err != nil {
		return helper.FirewallResult{}, f.err
	}
	if r.Action == helper.FirewallOpen {
		f.res.State = helper.PortOpen
	}
	return f.res, nil
}

type fakeOutside struct {
	open bool
	err  error
	n    int
}

func (f *fakeOutside) Reachable(context.Context, netip.Addr, int, string, string) (bool, error) {
	f.n++
	return f.open, f.err
}

type fixture struct {
	*Service
	st      *store.Store
	inst    *fakeInstances
	router  *fakeRouter
	fw      *fakeFirewall
	outside *fakeOutside
	info    netinfo.Info
	now     time.Time
	log     *bytes.Buffer
	audits  []string

	mu       sync.Mutex
	publicIP string // what the lookup site answers
	duck     string // what DuckDNS answers
	duckAsks []string
	resolved []netip.Addr
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	database, err := db.Open(t.Context(), filepath.Join(t.TempDir(), "x.db"), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	box, err := secrets.New(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{
		st: store.New(database), router: &fakeRouter{lease: time.Hour, open: map[portmap.Port]int{}, wan: netip.MustParseAddr("81.2.3.4")},
		fw: &fakeFirewall{res: helper.FirewallResult{State: helper.PortOpen}}, outside: &fakeOutside{open: true},
		info: netinfo.Info{Gateway: netip.MustParseAddr("127.0.0.1"), LAN: netip.MustParseAddr("127.0.0.1")},
		now:  time.Unix(1_800_000_000, 0), log: &bytes.Buffer{}, publicIP: "81.2.3.4", duck: "OK",
		resolved: []netip.Addr{netip.MustParseAddr("81.2.3.4")},
	}
	f.inst = &fakeInstances{st: f.st, running: true, ready: true, listeners: map[string]bool{}, host: map[string]bool{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if r.URL.Path == "/update" {
			f.duckAsks = append(f.duckAsks, r.URL.RawQuery)
			_, _ = w.Write([]byte(f.duck))
			return
		}
		_, _ = w.Write([]byte(f.publicIP + "\n"))
	}))
	t.Cleanup(srv.Close)
	f.Service = New(Deps{
		Store: f.st, Box: box, Instances: f.inst, Firewall: f.fw, OwnPorts: []int{8420, 2022},
		Net: func() netinfo.Info { return f.info },
		FindRouter: func(context.Context, netinfo.Info) (Router, error) {
			f.router.searches++
			if f.router.missing {
				return nil, portmap.ErrNoRouter
			}
			return f.router, nil
		},
		Lookups: []string{srv.URL + "/ip"}, DuckDNS: srv.URL + "/update", Outside: f.outside,
		Resolve: func(context.Context, string) ([]netip.Addr, error) { return f.resolved, nil },
		Now:     func() time.Time { return f.now },
		Audit: func(_ context.Context, a, target string, _ map[string]any) {
			f.audits = append(f.audits, a+" "+target)
		},
		Log: slog.New(slog.NewTextHandler(f.log, &slog.HandlerOptions{Level: slog.LevelDebug})),
	})
	return f
}

func (f *fixture) add(t *testing.T, id, template string, ports ...store.Port) {
	t.Helper()
	if err := f.st.CreateInstance(t.Context(), store.Instance{ID: id, Name: id, TemplateID: template, NodeID: "local",
		Settings: map[string]any{}, Install: map[string]string{}, InstallState: store.InstallInstalled, Ports: ports}); err != nil {
		t.Fatal(err)
	}
	for _, p := range ports {
		k := fmt.Sprintf("%d/%s", p.Port, p.Protocol)
		f.inst.listeners[k], f.inst.host[k] = false, true
	}
}

func port(name, proto string, n int, public bool) store.Port {
	return store.Port{Name: name, Protocol: proto, Port: n, Public: public}
}

// ---- forwarding ----

func TestForwardingFollowsTheServers(t *testing.T) {
	f, ctx := newFixture(t), t.Context()
	f.add(t, "java", "x", port("game", "tcp", 25565, true), port("rcon", "tcp", 25575, false))
	f.add(t, "other", "x", port("game", "tcp", 25566, true))
	f.Reconcile(ctx)
	if f.router.searches != 0 {
		t.Fatal("looked for a router although nobody wants forwarding")
	}
	game := portmap.Port{Protocol: "tcp", Port: 25565}
	if err := f.SetForwarding(ctx, "java", true); err != nil {
		t.Fatal(err)
	}
	if len(f.router.open) != 1 || f.router.open[game] != 1 || f.ForwardStatus("java").State != ForwardOK {
		t.Fatalf("%v %+v", f.router.open, f.ForwardStatus("java"))
	}
	f.Reconcile(ctx) // renews, without another log entry
	if f.router.open[game] != 2 || len(f.audits) != 1 {
		t.Fatalf("%v %v", f.router.open, f.audits)
	}
	// Another port: the old one is closed.
	if err := f.st.SetPorts(ctx, "java", []store.Port{port("game", "tcp", 25570, true)}); err != nil {
		t.Fatal(err)
	}
	f.Reconcile(ctx)
	if len(f.router.open) != 1 || f.router.open[portmap.Port{Protocol: "tcp", Port: 25570}] != 1 {
		t.Fatalf("%v", f.router.open)
	}
	// Deleted while the router is away: closed when it is back.
	if err := f.st.DeleteInstance(ctx, "java"); err != nil {
		t.Fatal(err)
	}
	f.router.missing = true
	f.Reconcile(ctx)
	if ps, _ := f.st.OpenedPorts(ctx, store.PlaceRouter); len(ps) != 1 {
		t.Fatalf("forgot the port: %v", ps)
	}
	f.router.missing = false
	f.Reconcile(ctx)
	if ps, _ := f.st.OpenedPorts(ctx, store.PlaceRouter); len(ps) != 0 || len(f.router.open) != 0 {
		t.Fatalf("%v %v", ps, f.router.open)
	}
}

func TestForwardingOff(t *testing.T) {
	f, ctx := newFixture(t), t.Context()
	f.router.lease = 0 // a router that never forgets
	f.add(t, "ac", "x", port("tcp", "tcp", 9600, true), port("udp", "udp", 9600, true))
	if err := f.SetForwarding(ctx, "ac", true); err != nil || len(f.router.open) != 2 {
		t.Fatal(err, f.router.open)
	}
	f.now = f.now.Add(1000 * time.Hour)
	f.router.missing = true
	f.Reconcile(ctx)
	if ps, _ := f.st.OpenedPorts(ctx, store.PlaceRouter); len(ps) != 2 {
		t.Fatalf("forgot permanent rules: %v", ps)
	}
	f.router.missing = false
	if err := f.SetForwarding(ctx, "ac", false); err != nil || len(f.router.open) != 0 {
		t.Fatal(err, f.router.open)
	}
}

func TestThePanelsPortsAreNeverForwarded(t *testing.T) {
	f := newFixture(t)
	f.add(t, "bad", "x", port("a", "tcp", 8420, true), port("b", "tcp", 2022, true), port("c", "udp", 8420, true))
	if err := f.SetForwarding(t.Context(), "bad", true); err != nil {
		t.Fatal(err)
	}
	if len(f.router.open) != 1 || f.router.open[portmap.Port{Protocol: "udp", Port: 8420}] != 1 {
		t.Fatalf("%v", f.router.open)
	}
}

func TestForwardProblemsAreExplained(t *testing.T) {
	f := newFixture(t)
	f.add(t, "java", "x", port("game", "tcp", 25565, true))
	for err, want := range map[error]string{portmap.ErrRefused: "refused", portmap.ErrTaken: "another device", errors.New("x"): "by hand"} {
		f.router.err = fmt.Errorf("UPnP: %w", err)
		if err := f.SetForwarding(t.Context(), "java", true); err != nil {
			t.Fatal(err)
		}
		if s := f.ForwardStatus("java"); s.State != ForwardFailed || !strings.Contains(s.Message, want) || !strings.Contains(s.Message, "25565 (TCP)") {
			t.Errorf("%v: %+v", err, s)
		}
	}
	f.router.missing = true
	f.Reconcile(t.Context())
	if s := f.ForwardStatus("java"); !strings.Contains(s.Message, "did not answer") {
		t.Errorf("%+v", s)
	}
}

func TestFirewallIsClosedAgain(t *testing.T) {
	f, ctx := newFixture(t), t.Context()
	f.fw.res = helper.FirewallResult{Firewall: "ufw", State: helper.PortBlocked, CanOpen: true}
	f.add(t, "be", "bedrock", port("game", "udp", 19132, true))
	if err := f.OpenFirewall(ctx, "be"); err != nil {
		t.Fatal(err)
	}
	f.Reconcile(ctx)
	if got := strings.Join(f.fw.calls, ", "); got != "check udp 19132, open udp 19132" {
		t.Fatal(got)
	}
	f.fw.calls = nil
	if err := f.st.DeleteInstance(ctx, "be"); err != nil {
		t.Fatal(err)
	}
	f.Reconcile(ctx)
	f.Reconcile(ctx)
	if got := strings.Join(f.fw.calls, ", "); got != "close udp 19132" {
		t.Fatal(got)
	}
}

// ---- DuckDNS and addresses ----

func TestDuckDNS(t *testing.T) {
	f, ctx := newFixture(t), t.Context()
	for _, bad := range [][2]string{{"my name", token}, {"-x", token}, {"home", ""}, {"home", "short"}, {"home&token=x", token}} {
		if err := f.SetDuck(ctx, bad[0], bad[1]); !errors.Is(err, ErrInvalid) {
			t.Errorf("%v: %v", bad, err)
		}
	}
	if err := f.SetDuck(ctx, " Home.duckdns.org ", token); err != nil {
		t.Fatal(err)
	}
	d := f.Duck(ctx)
	if d.Name != "home" || !d.HasToken || d.State.Error != "" || d.State.IP.String() != "81.2.3.4" || !d.State.UpdatedAt.Equal(f.now) {
		t.Fatalf("%+v", d)
	}
	if want := "domains=home&ip=81.2.3.4&token=" + token; len(f.duckAsks) != 1 || f.duckAsks[0] != want {
		t.Fatalf("%v", f.duckAsks)
	}
	if a := f.Addresses(ctx); a.Internet != "home.duckdns.org" {
		t.Fatalf("%+v", a)
	}
	step := func(d time.Duration, asks int) {
		t.Helper()
		f.now = f.now.Add(d)
		f.duckTick(ctx)
		if len(f.duckAsks) != asks {
			t.Fatalf("asked %d times, want %d", len(f.duckAsks), asks)
		}
	}
	step(5*time.Minute, 1) // nothing changed
	f.publicIP = "81.2.3.99"
	step(5*time.Minute, 2)
	step(25*time.Hour, 3) // once a day anyway
	f.duck, f.publicIP = "KO", "81.2.3.100"
	step(5*time.Minute, 4)
	if d := f.Duck(ctx); !strings.Contains(d.State.Error, "refused") || d.State.IP.String() != "81.2.3.99" {
		t.Fatalf("%+v", d.State)
	}
	f.duck = "OK"
	step(5*time.Minute, 5)
	if d := f.Duck(ctx); d.State.Error != "" || d.State.IP.String() != "81.2.3.100" {
		t.Fatalf("%+v", d.State)
	}
	// A new name without typing the token again.
	if err := f.SetDuck(ctx, "other", ""); err != nil || f.Duck(ctx).Name != "other" {
		t.Fatal(err)
	}
	if err := f.SetDuck(ctx, "", ""); err != nil || f.Duck(ctx).HasToken {
		t.Fatal("the token was kept", err)
	}
	f.publicIP = "81.2.3.101"
	n := len(f.duckAsks)
	step(time.Hour, n)
}

// The token must not appear in the log, the state or the database, even
// when DuckDNS cannot be reached (Go's errors contain the whole address).
func TestDuckTokenStaysSecret(t *testing.T) {
	f, ctx := newFixture(t), t.Context()
	f.d.DuckDNS = "http://127.0.0.1:1/update"
	if err := f.SetDuck(ctx, "home", token); err != nil {
		t.Fatal(err)
	}
	d := f.Duck(ctx)
	if d.State.Error == "" {
		t.Fatal("no error")
	}
	raw, _ := f.st.GetSetting(ctx, settingDuckToken)
	for where, s := range map[string]string{"state": fmt.Sprintf("%+v", d), "log": f.log.String(), "database": raw} {
		if strings.Contains(s, token) || strings.Contains(s, "a7c4d0ad") {
			t.Errorf("the token is in the %s: %s", where, s)
		}
	}
}

func TestPublicAddress(t *testing.T) {
	f, ctx := newFixture(t), t.Context()
	f.info.Tailscale = netip.MustParseAddr("100.101.102.103")
	a := f.Addresses(ctx)
	if a.Home != "127.0.0.1" || a.Internet != "81.2.3.4" || a.Tailscale != "100.101.102.103" {
		t.Fatalf("%+v", a)
	}
	f.publicIP = "<html>login</html>"
	if a := f.Addresses(ctx); a.Internet != "81.2.3.4" {
		t.Fatalf("not remembered: %+v", a)
	}
	f.now = f.now.Add(time.Hour)
	if a := f.Addresses(ctx); a.Internet != "" || a.InternetError == "" {
		t.Fatalf("%+v", a)
	}
	f.publicIP = "192.168.1.1"
	f.now = f.now.Add(time.Hour)
	if a := f.Addresses(ctx); a.Internet != "" {
		t.Fatalf("a private address was believed: %+v", a)
	}
	if err := f.SetLookup(ctx, false); err != nil {
		t.Fatal(err)
	}
	f.publicIP = "81.2.3.4"
	f.now = f.now.Add(time.Hour)
	if a := f.Addresses(ctx); a.Internet != "" || a.InternetError != "" {
		t.Fatalf("asked although it is off: %+v", a)
	}
}

// ---- the doctor ----

// check returns "id=status" for every step, and the last one that ran.
func (f *fixture) check(t *testing.T, id string, outside bool) (string, Step) {
	t.Helper()
	steps, err := f.Check(t.Context(), id, outside)
	if err != nil {
		t.Fatal(err)
	}
	var s []string
	var last Step
	for _, st := range steps {
		s = append(s, st.ID+"="+st.Status)
		if st.Status != StepSkipped {
			last = st
		}
	}
	return strings.Join(s, " "), last
}

func TestDoctor(t *testing.T) {
	f := newFixture(t)
	lis, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lis.Close() }()
	n := lis.Addr().(*net.TCPAddr).Port
	key := fmt.Sprintf("%d/tcp", n)
	f.add(t, "java", "x", port("game", "tcp", n, true))

	expect := func(what, want, text, action string) {
		t.Helper()
		got, last := f.check(t, "java", true)
		if got != want || !strings.Contains(last.Detail+strings.Join(last.Fixes, " "), text) || last.Action != action {
			t.Errorf("%s:\n got %s\nwant %s\n%+v", what, got, want, last)
		}
	}
	allOK := "server=ok home=ok firewall=ok provider=ok internet=ok"
	expect("fine", allOK, "answers from the internet", "")
	if got, _ := f.check(t, "java", false); got != "server=ok home=ok firewall=ok provider=ok internet=skipped" || f.outside.n != 1 {
		t.Errorf("without permission: %s, asked %d times", got, f.outside.n)
	}

	stops := func(at string) string {
		out, hit := []string{}, false
		for s := range strings.FieldsSeq("server home firewall provider internet") {
			switch {
			case hit:
				s += "=skipped"
			case s == at:
				s, hit = s+"=fail", true
			default:
				s += "=ok"
			}
			out = append(out, s)
		}
		return strings.Join(out, " ")
	}
	f.inst.running = false
	expect("stopped", stops("server"), "not running", FixStart)
	f.inst.running, f.inst.ready = true, false
	expect("starting", stops("server"), "still starting", "")
	f.inst.ready = true
	f.inst.listeners[key] = true
	expect("private", stops("server"), "only for programs on this machine", "")
	delete(f.inst.listeners, key)
	expect("not listening", stops("server"), "does not listen", "")
	f.inst.listeners[key] = false
	f.inst.host[key] = false
	expect("not published", stops("server"), "Docker does not pass it on", "")
	f.inst.host[key] = true
	f.inst.listeners = nil
	expect("cannot look", strings.Replace(allOK, "server=ok", "server=unsure", 1), "", "")
	f.inst.listeners = map[string]bool{key: false}

	f.fw.res = helper.FirewallResult{Firewall: "ufw", State: helper.PortBlocked, CanOpen: true}
	expect("ufw", stops("firewall"), "blocks port", FixFirewall)
	f.fw.res = helper.FirewallResult{Firewall: "nftables", State: helper.PortBlocked, Command: "nft …"}
	expect("nftables", stops("firewall"), "written by hand", "")
	f.fw.res = helper.FirewallResult{Firewall: "nftables", State: helper.PortUnknown}
	expect("special rules", strings.Replace(allOK, "firewall=ok", "firewall=unsure", 1), "", "")
	f.fw.err = helper.ErrUnavailable
	expect("no helper", strings.Replace(allOK, "firewall=ok", "firewall=unsure", 1), "", "")
	f.fw.err, f.fw.res = nil, helper.FirewallResult{State: helper.PortOpen}

	for wan, text := range map[string]string{"100.70.1.2": "You're behind CGNAT", "192.168.0.10": "two routers", "82.1.1.1": "VPN"} {
		f.router.wan = netip.MustParseAddr(wan)
		expect(wan, stops("provider"), text, "")
	}
	f.router.missing = true
	expect("silent router", strings.Replace(allOK, "provider=ok", "provider=unsure", 1), "", "")
	f.router.missing, f.router.wan = false, netip.MustParseAddr("81.2.3.4")

	f.outside.open = false
	expect("closed", stops("internet"), "to 127.0.0.1", FixForward)
	if err := f.SetForwarding(t.Context(), "java", true); err != nil {
		t.Fatal(err)
	}
	expect("router claims it is open", stops("internet"), "Your router said it opened", "")
	f.outside.err = errNoTest
	expect("other UDP game", strings.Replace(allOK, "internet=ok", "internet=unsure", 1), "Ask a friend", "")
	f.outside.err, f.outside.open = nil, true

	if err := f.SetDuck(t.Context(), "home", token); err != nil {
		t.Fatal(err)
	}
	expect("name is right", strings.Replace(allOK, "internet", "name=ok internet", 1), "", "")
	f.resolved = []netip.Addr{netip.MustParseAddr("81.2.3.5")}
	expect("name is wrong", "server=ok home=ok firewall=ok provider=ok name=fail internet=skipped", "does not point to", FixDuckDNS)

	_ = lis.Close()
	expect("nothing at home", "server=ok home=fail firewall=skipped provider=skipped name=skipped internet=skipped", "Nothing answers", "")
}

// A Bedrock server opens its UDP port only when someone joins, and answers
// no test message there. That must not look like a fault.
func TestCheckBedrock(t *testing.T) {
	f := newFixture(t)
	lis, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lis.Close() }()
	n := lis.Addr().(*net.TCPAddr).Port
	f.add(t, "be", "bedrock", port("game", "tcp", n, true), port("game_udp", "udp", n, true))
	key := fmt.Sprintf("%d/udp", n)
	delete(f.inst.listeners, key)
	delete(f.inst.host, key)
	f.outside.err = nil
	steps, err := f.Check(t.Context(), "be", true)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range steps {
		if s.Status == StepFail {
			t.Errorf("%s: %s", s.ID, s.Detail)
		}
	}
	if d := steps[0].Detail; strings.Contains(d, "UDP") || !strings.Contains(d, "TCP") {
		t.Error(d)
	}
	delete(f.inst.listeners, fmt.Sprintf("%d/tcp", n))
	if steps, _ = f.Check(t.Context(), "be", false); steps[0].Status != StepFail {
		t.Error("a closed TCP port went unnoticed")
	}
}

func TestWebsites(t *testing.T) {
	var result string
	polls, asked := 0, []time.Time{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/v2/status/java/81.2.3.4:25565"):
			_, _ = w.Write([]byte(`{"online":true}`))
		case strings.HasPrefix(r.URL.Path, "/v2/status/java/81.2.3.4:25566"):
			asked = append(asked, time.Now())
			_, _ = w.Write([]byte(`{"online":false,"retrieved_at":1797890076000,"expires_at":1797890076300}`))
		case r.URL.Path == "/check-tcp" && r.URL.Query().Get("host") == "81.2.3.4:9600":
			_, _ = w.Write([]byte(`{"ok":1,"request_id":"abc","nodes":{}}`))
		case r.URL.Path == "/check-result/abc":
			if polls++; polls%2 == 1 {
				_, _ = w.Write([]byte(`{"a":null,"b":null}`))
				return
			}
			_, _ = w.Write([]byte(result))
		default:
			w.WriteHeader(http.StatusTooManyRequests)
		}
	}))
	defer srv.Close()
	w := &websites{hc: srv.Client(), mcstatus: srv.URL + "/v2", checkHost: srv.URL, poll: time.Millisecond, remembered: map[string]time.Time{}}
	ip := netip.MustParseAddr("81.2.3.4")
	ask := func(port int, proto, probe string) string {
		ok, err := w.Reachable(t.Context(), ip, port, proto, probe)
		if errors.Is(err, errNoTest) {
			return "no test"
		}
		if err != nil {
			return "error"
		}
		return fmt.Sprint(ok)
	}
	if got := ask(25565, "tcp", templates.ProbeMinecraftJava); got != "true" {
		t.Error("java", got)
	}
	if got := ask(25566, "tcp", templates.ProbeMinecraftJava); got != "false" {
		t.Error("java, closed", got)
	}
	ask(25566, "tcp", templates.ProbeMinecraftJava)
	if len(asked) != 2 || asked[1].Sub(asked[0]) < 290*time.Millisecond {
		t.Error("the remembered answer was used again:", asked)
	}
	if got := ask(7777, "udp", ""); got != "no test" {
		t.Error("udp", got)
	}
	if got := ask(1, "tcp", ""); got != "error" {
		t.Error("too many requests", got)
	}
	for r, want := range map[string]string{
		`{"a":[{"time":0.03,"address":"81.2.3.4"}],"b":[{"error":"Connection timed out"}]}`: "true",
		`{"a":[{"error":"Connection refused"}],"b":[{"error":"Connection timed out"}]}`:     "false",
	} {
		result = r
		if got := ask(9600, "tcp", ""); got != want {
			t.Errorf("%s: %s", r, got)
		}
	}
}

func TestIPsForServers(t *testing.T) {
	f := newFixture(t)
	f.info.LAN, f.info.Tailscale = netip.MustParseAddr("192.168.1.20"), netip.MustParseAddr("100.101.1.2")
	if got := f.IPs(t.Context()); !slices.Equal(got, []string{"192.168.1.20", "81.2.3.4", "100.101.1.2"}) {
		t.Errorf("got %v", got)
	}
	// One address nobody can use would make Geyser refuse everyone.
	f.info.LAN, f.info.Tailscale = netip.MustParseAddr("192.0.2.2"), netip.Addr{}
	if got := f.IPs(t.Context()); !slices.Equal(got, []string{"81.2.3.4"}) {
		t.Errorf("got %v", got)
	}
	if err := f.SetLookup(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	if got := f.IPs(t.Context()); len(got) != 0 {
		t.Errorf("the public address was looked up although that is off: %v", got)
	}
}
