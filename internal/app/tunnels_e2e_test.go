// SPDX-License-Identifier: AGPL-3.0-or-later

//go:build integration

package app

import (
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os/exec"
	"path"
	"strings"
	"testing"
	"time"
)

// TestMinecraftTunnelEndToEnd runs a real Paper server the way it has to run
// behind a tunnel: the settings are written before its first start, friends
// who share an address do not block each other, and real addresses arrive.
func TestMinecraftTunnelEndToEnd(t *testing.T) {
	p := tunnelPanelOn(t, func(o func(*Options)) *testPanel {
		return newE2EPanelWith(t, "HEARTHKEEP_E2E_MINECRAFT", nil, o)
	})
	p.connect()
	version, _ := e2eVersions(t, p.testPanel, "paper", 1)
	base := e2eServer(t, p.testPanel, "paper", version)
	id := path.Base(base)
	port := int(p.mustDo(200, "GET", base, nil)["ports"].([]any)[0].(map[string]any)["port"].(float64))
	is := func(state string) func(map[string]any) bool {
		return func(b map[string]any) bool { return b["state"] == state && b["busy"] == nil }
	}
	start := func() {
		p.mustDo(202, "POST", base+"/actions/start", nil)
		waitFor(t, p.testPanel, base, "ready", 6*time.Minute, is("running"))
	}
	stop := func() {
		p.mustDo(202, "POST", base+"/actions/stop", nil)
		waitFor(t, p.testPanel, base, "stop", 3*time.Minute, is("stopped"))
	}
	read := func(file string) string {
		return p.mustDo(200, "GET", base+"/files/text?path="+file, nil)["content"].(string)
	}
	logs := func() string {
		out, err := exec.Command("docker", "logs", "hearthkeep-"+id).CombinedOutput() //nolint:gosec // a test's own container
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	tunnel := func(on, real, geyser bool) {
		t.Helper()
		p.mustDo(200, "PUT", base+"/tunnel", map[string]any{"on": on, "real": real, "geyser": geyser})
	}
	throttled := func() bool {
		joinMinecraft(port, "Notch")
		return strings.Contains(joinMinecraft(port, "jeb_"), "throttled")
	}

	// Without accounts, so that a ban is all that can stop a join.
	p.mustDo(200, "PUT", base+"/settings", map[string]any{"values": map[string]any{"online_mode": false}})

	// A server that has never run: bukkit.yml is not there yet.
	tunnel(true, false, false)
	start()
	if y := read("bukkit.yml"); !strings.Contains(y, "connection-throttle: -1") || !strings.Contains(y, "spawn-limits:") {
		t.Errorf("bukkit.yml is not complete:\n%s", y)
	}
	speakLike(t, port)
	if throttled() {
		t.Error("friends who join at the same time block each other")
	}

	p.mustDo(422, "POST", base+"/command", map[string]any{"line": "ban-ip 172.20.0.2"})

	// The game sees real addresses, and refuses who comes past the tunnel.
	stop()
	tunnel(true, true, false)
	start()
	if y := read("config/paper-global.yml"); !strings.Contains(y, "proxy-protocol: true") {
		t.Errorf("paper-global.yml:\n%s", y)
	}
	real := netip.MustParseAddrPort("203.0.113.77:4711")
	if said := joinMinecraftAs(port, "Notch", real); said == "" {
		t.Error("nobody can join through the tunnel")
	}
	if said := joinMinecraft(port, "Notch"); said != "" {
		t.Errorf("a direct join was answered: %q", said)
	}
	p.mustDo(204, "POST", base+"/command", map[string]any{"line": "ban-ip " + real.Addr().String()})
	banned := func(from string) string {
		return joinMinecraftAs(port, "Notch", netip.MustParseAddrPort(from))
	}
	time.Sleep(5 * time.Second) // the usual limit: one join in four seconds per address
	if said := banned(real.String()); !strings.Contains(said, "banned") {
		t.Errorf("the game does not know the player's real address: %q", said)
	}
	if said := banned("203.0.113.78:4711"); strings.Contains(said, "banned") || said == "" {
		t.Errorf("somebody else is banned too: %q", said)
	}
	// Strangers can be shut out at once, and the panel says what is left to do.
	tunnel(false, false, false)
	if v := p.tunnel(id); v["restart"] != true || v["on"] != false {
		t.Errorf("switched off while it runs: %v", v)
	}

	// Bedrock players, through a plugin that has never run either.
	stop()
	p.mustDo(200, "PUT", base+"/bridge", map[string]any{"enabled": true})
	tunnel(true, false, true)
	p.until("the tunnel for Bedrock players", func() bool {
		for _, x := range p.tunnel(id)["ports"].([]any) {
			if m := x.(map[string]any); m["name"] != "game" && m["address"] != nil {
				return true
			}
		}
		return false
	})
	start()
	y := read("plugins/Geyser-Spigot/config.yml")
	if !strings.Contains(y, "token: ") || !strings.Contains(y, "java:") || !strings.Contains(y, "motd") {
		t.Errorf("Geyser's settings are not complete:\n%s", y)
	}
	l := logs()
	for _, line := range strings.Split(l, "\n") {
		if strings.Contains(strings.ToLower(line), "geyser") {
			t.Log(line)
		}
	}
	if !strings.Contains(l, "Done (") || strings.Contains(l, "Error occurred while enabling Geyser") || strings.Contains(l, "Could not load plugin 'Geyser") {
		t.Error("Geyser does not run")
	}
	if strings.Contains(read("config/paper-global.yml"), "proxy-protocol: true") {
		t.Error("real addresses were switched off, but the game still wants them")
	}

	// Off: everything as before.
	stop()
	tunnel(false, false, false)
	start()
	if !strings.Contains(read("bukkit.yml"), "connection-throttle: 4000") || !throttled() {
		t.Error("the usual limit did not come back")
	}
	stop()
}

// joinMinecraftAs joins through something that passes on the player's
// address in front of the game's own words (PROXY protocol, version 2).
func joinMinecraftAs(port int, name string, from netip.AddrPort) string {
	h := append([]byte("\r\n\r\n\x00\r\nQUIT\n"), 0x21, 0x11, 0, 12)
	a := from.Addr().As4()
	h = append(append(h, a[:]...), 127, 0, 0, 1)
	h = binary.BigEndian.AppendUint16(h, from.Port())
	h = binary.BigEndian.AppendUint16(h, uint16(port)) //nolint:gosec // a port
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fmt.Sprint(err)
	}
	defer func() { _ = l.Close() }()
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		up, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", port))
		if err != nil {
			_ = c.Close()
			return
		}
		_, _ = up.Write(h)
		relay(c, up)
	}()
	return joinMinecraft(l.Addr().(*net.TCPAddr).Port, name)
}

func relay(a, b net.Conn) {
	done := make(chan struct{}, 2)
	for _, x := range [][2]net.Conn{{a, b}, {b, a}} {
		go func() { _, _ = io.Copy(x[0], x[1]); done <- struct{}{} }()
	}
	<-done
	_ = a.Close()
	_ = b.Close()
}
