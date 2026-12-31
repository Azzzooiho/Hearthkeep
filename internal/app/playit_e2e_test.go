// SPDX-License-Identifier: AGPL-3.0-or-later

//go:build integration

package app

import (
	"context"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/controller/gate"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	"github.com/azzzooiho/hearthkeep/internal/controller/tunnels"
	"github.com/azzzooiho/hearthkeep/internal/controller/tunnels/playit"
	"github.com/azzzooiho/hearthkeep/internal/netinfo"
)

// TestPlayitForReal uses the real playit.gg: it makes a tunnel to a real
// Paper server, joins over the internet, and removes the tunnel. It needs
// the key of a playit.gg "agent" that is used for nothing else in
// PLAYIT_TEST_KEY, and Docker containers that reach the internet.
func TestPlayitForReal(t *testing.T) {
	key := strings.TrimSpace(os.Getenv("PLAYIT_TEST_KEY"))
	if key == "" {
		t.Skip("set PLAYIT_TEST_KEY to run")
	}
	t.Setenv("HEARTHKEEP_E2E_PLAYIT", "1")
	p := newE2EPanelWith(t, "HEARTHKEEP_E2E_PLAYIT", nil, func(o *Options) {
		// The firewall is tested elsewhere (test/gate); it takes root.
		o.Gate = func(d *gate.Deps) {
			d.Helper = &fakeGate{}
			d.Read = func() netinfo.Neighbourhood {
				return netinfo.Neighbourhood{Prefixes: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/8")}}
			}
		}
	})
	ctx := t.Context()
	site := playit.New()
	acc, err := site.Account(ctx, key)
	if err != nil {
		// Says what the secret looks like, never what it is.
		_, hexErr := hex.DecodeString(key)
		t.Fatalf("the account: %v (the secret has %d characters; playit.gg's keys have 64, all of 0-9 and a-f: %v)", err, len(key), hexErr == nil)
	}
	t.Logf("account: paid %v, verified %v, guest %v, %d tunnels, notices %v", acc.Paid, acc.Verified, acc.Guest, len(acc.Tunnels), acc.Notices)
	// Only what a test made, also by one that was cut off.
	sweep := func() {
		ctx := context.WithoutCancel(ctx)
		a, err := site.Account(ctx, key)
		if err != nil {
			t.Errorf("sweep: %v", err)
			return
		}
		for _, r := range a.Tunnels {
			if strings.Contains(r.Name, "(hk-") || strings.HasPrefix(r.Name, "hktest ") {
				t.Logf("removing %q: %v", r.Name, site.Delete(ctx, key, r.ID))
			}
		}
	}
	sweep()
	t.Cleanup(sweep)
	probe, err := site.Create(ctx, key, tunnels.Want{
		Name: "hktest key", Kind: tunnels.Kind{Game: "minecraft-java", Protocol: "tcp", Count: 1}, To: tunnels.Target{Host: "127.0.0.1", Port: 9},
	})
	var no *tunnels.Refusal
	if errors.As(err, &no) && no.Problem == tunnels.ProblemReadOnly {
		t.Fatal("this key may not make tunnels: it is of the kind that playit.gg's page for Docker gives. Make one with test/playit/key.sh")
	}
	t.Logf("creating before the program runs: made %v, %v", probe != "", err)
	if probe != "" {
		t.Logf("removed: %v", site.Delete(ctx, key, probe))
	}

	if err := p.app.Tunnels.SetKey(ctx, key); err != nil {
		t.Fatal(err)
	}
	version, _ := e2eVersions(t, p, "paper", 1)
	base := e2eServer(t, p, "paper", version)
	id := path.Base(base)
	p.mustDo(200, "PUT", base+"/settings", map[string]any{"values": map[string]any{"online_mode": false}})
	is := func(state string) func(map[string]any) bool {
		return func(b map[string]any) bool { return b["state"] == state && b["busy"] == nil }
	}
	start := func() {
		p.mustDo(202, "POST", base+"/actions/start", nil)
		waitFor(t, p, base, "ready", 6*time.Minute, is("running"))
	}
	tunnel := func(on, real bool) {
		t.Helper()
		p.mustDo(200, "PUT", base+"/tunnel", map[string]any{"on": on, "real": real, "geyser": false})
	}
	port := func() map[string]any {
		v := p.mustDo(200, "GET", "/api/v1/instances/"+id+"/tunnel", nil)
		if v["problem"] != nil {
			t.Logf("so far: %v %v", v["problem"], v["detail"])
		}
		return v["ports"].([]any)[0].(map[string]any)
	}
	join := func() string {
		x := port()
		if x["host"] == nil {
			return ""
		}
		return joinMinecraftAt(net.JoinHostPort(x["host"].(string), strconv.Itoa(int(x["joinPort"].(float64)))), "Notch")
	}
	eventually := func(what string, long time.Duration, f func() bool) bool {
		t.Helper()
		begin := time.Now()
		for time.Since(begin) < long {
			if f() {
				t.Logf("%s: after %s", what, time.Since(begin).Round(time.Second))
				return true
			}
			time.Sleep(5 * time.Second) // Minecraft takes one join in four seconds per address
		}
		t.Errorf("%s: not within %s", what, long)
		return false
	}

	// ---- a player joins over the internet ----
	tunnel(true, false)
	start()
	speakLike(t, int(p.mustDo(200, "GET", base, nil)["ports"].([]any)[0].(map[string]any)["port"].(float64)))
	if !eventually("a join through playit.gg", 5*time.Minute, func() bool { return join() != "" }) {
		t.Fatalf("the tunnel: %v", port())
	}
	x := port()
	t.Logf("address %v (host %v, port %v)", x["address"], x["host"], x["joinPort"])
	for _, s := range p.mustDo(200, "POST", base+"/network/check", map[string]any{"outside": false})["steps"].([]any) {
		m := s.(map[string]any)
		t.Logf("doctor: %v %v %v", m["id"], m["status"], m["detail"])
		if m["id"] == "internet" && m["status"] != "ok" {
			t.Error("the doctor does not see that it works")
		}
	}

	// ---- other kinds, while the program runs ----
	udp(t, site, key)
	kinds := map[string]tunnels.Kind{
		"Bedrock": {Game: templates.TunnelBedrock, Protocol: "both", Count: 1},
		"Geyser":  {Game: templates.TunnelGeyser, Protocol: "both", Count: 1},
	}
	for name, k := range kinds {
		tid, err := site.Create(ctx, key, tunnels.Want{Name: "hktest " + name, Kind: k, To: tunnels.Target{Host: hostAddress(t), Port: 19132}})
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		var got tunnels.Remote
		eventually(name+" tunnel has an address", 2*time.Minute, func() bool {
			got = find(t, site, key, tid)
			return got.Address != "" && !got.Pending
		})
		t.Logf("%s: address %q host %q port %d, problem %q %q, has a token: %v", name, got.Address, got.Host, got.Port, got.Problem, got.Detail, got.Token != "")
		if err := site.Delete(ctx, key, tid); err != nil {
			t.Errorf("%s: remove: %v", name, err)
		}
	}

	// ---- real addresses ----
	p.mustDo(202, "POST", base+"/actions/stop", nil)
	waitFor(t, p, base, "stop", 3*time.Minute, is("stopped"))
	tunnel(true, true)
	start()
	me := myAddress(t)
	if eventually("a join with real addresses", 3*time.Minute, func() bool { return join() != "" }) {
		p.mustDo(204, "POST", base+"/command", map[string]any{"line": "ban-ip " + me})
		eventually("the game knows the player's own address", time.Minute, func() bool { return strings.Contains(join(), "banned") })
	}

	// ---- off ----
	last := port()
	tunnel(false, false)
	eventually("the tunnel is gone at playit.gg", time.Minute, func() bool {
		a, err := site.Account(ctx, key)
		if err != nil {
			return false
		}
		for _, r := range a.Tunnels {
			if strings.Contains(r.Name, "(hk-"+id) {
				return false
			}
		}
		return true
	})
	old := net.JoinHostPort(last["host"].(string), strconv.Itoa(int(last["joinPort"].(float64))))
	eventually("the old address is dead", 3*time.Minute, func() bool { return joinMinecraftAt(old, "Notch") == "" })
}

// udp carries an ordinary UDP port, as ARK needs, and tries it.
func udp(t *testing.T, site *playit.Client, key string) {
	t.Helper()
	ctx := t.Context()
	c, err := (&net.ListenConfig{}).ListenPacket(ctx, "udp4", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	from := make(chan string, 100)
	go func() {
		b := make([]byte, 1500)
		for {
			n, a, err := c.ReadFrom(b)
			if err != nil {
				return
			}
			select {
			case from <- a.String():
			default:
			}
			_, _ = c.WriteTo(b[:n], a)
		}
	}()
	k := tunnels.Kind{Protocol: "udp", Count: 1}
	tid, err := site.Create(ctx, key, tunnels.Want{Name: "hktest UDP", Software: "ARK: Survival Evolved", Kind: k,
		To: tunnels.Target{Host: hostAddress(t), Port: c.LocalAddr().(*net.UDPAddr).Port}})
	if err != nil {
		var r *tunnels.Refusal
		t.Errorf("UDP: %v (a refusal: %v)", err, errors.As(err, &r))
		return
	}
	defer func() {
		if err := site.Delete(context.WithoutCancel(ctx), key, tid); err != nil {
			t.Errorf("UDP: remove: %v", err)
		}
	}()
	begin := time.Now()
	for time.Since(begin) < 3*time.Minute {
		time.Sleep(3 * time.Second)
		r := find(t, site, key, tid)
		if r.Host == "" || r.Port == 0 {
			continue
		}
		d, err := net.DialTimeout("udp", net.JoinHostPort(r.Host, strconv.Itoa(r.Port)), 5*time.Second)
		if err != nil {
			continue
		}
		_, _ = d.Write([]byte("hello"))
		_ = d.SetReadDeadline(time.Now().Add(3 * time.Second))
		b := make([]byte, 100)
		n, _ := d.Read(b)
		_ = d.Close()
		if string(b[:n]) == "hello" {
			t.Logf("UDP works after %s at %s; it came in from %s", time.Since(begin).Round(time.Second), r.Address, <-from)
			return
		}
	}
	r := find(t, site, key, tid)
	t.Errorf("UDP: no answer at %q (host %q, port %d, pending %v): %s %q; %d arrived here", r.Address, r.Host, r.Port, r.Pending, r.Problem, r.Detail, len(from))
}

func find(t *testing.T, site *playit.Client, key, id string) tunnels.Remote {
	t.Helper()
	a, err := site.Account(t.Context(), key)
	if err != nil {
		t.Logf("account: %v", err)
	}
	for _, r := range a.Tunnels {
		if r.ID == id {
			return r
		}
	}
	return tunnels.Remote{}
}

// hostAddress is this machine as the tunnel's program sees it.
func hostAddress(t *testing.T) string {
	t.Helper()
	i, err := net.InterfaceByName(netinfo.TunnelBridge + "playit")
	if err != nil {
		t.Fatal(err)
	}
	l, err := i.Addrs()
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range l {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil {
			return n.IP.String()
		}
	}
	t.Fatal("the tunnel's network has no address")
	return ""
}

func myAddress(t *testing.T) string {
	t.Helper()
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://api4.ipify.org", nil)
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Body.Close() }()
	b, _ := io.ReadAll(io.LimitReader(r.Body, 100))
	return strings.TrimSpace(string(b))
}
