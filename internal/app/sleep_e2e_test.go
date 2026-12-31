// SPDX-License-Identifier: AGPL-3.0-or-later

//go:build integration

package app

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestMinecraftSleepEndToEnd lets a real vanilla server fall asleep because
// nobody plays, and wakes it as Minecraft does when a player joins. It has
// the same needs as TestMinecraftEndToEnd.
func TestMinecraftSleepEndToEnd(t *testing.T) {
	p := newE2EPanel(t, "HEARTHKEEP_E2E_MINECRAFT")
	port := freeTCPPort(t)
	id := p.mustDo(201, "POST", "/api/v1/instances", map[string]any{
		"name": "Sleepy", "templateId": "minecraft-java", "acceptEula": true,
		"settings": map[string]any{"flavor": "vanilla", "version": "latest", "memory": 1536, "view_distance": 4},
		"ports":    map[string]any{"game": port},
	})["id"].(string)
	base := "/api/v1/instances/" + id
	t.Cleanup(func() {
		_, _, _ = p.do("POST", base+"/actions/kill", nil, nil)
		time.Sleep(time.Second)
		_, _, _ = p.do("DELETE", base, nil, nil)
	})
	is := func(state string) func(map[string]any) bool {
		return func(b map[string]any) bool { return b["state"] == state && b["busy"] == nil }
	}
	waitFor(t, p, base, "install", 10*time.Minute, is("stopped"))
	p.mustDo(200, "PATCH", base, map[string]any{"stopWhenEmpty": 1, "wakeOnJoin": true})
	p.mustDo(202, "POST", base+"/actions/start", nil)
	stages := map[string]bool{}
	waitFor(t, p, base, "ready", 10*time.Minute, func(b map[string]any) bool {
		if pr, ok := b["progress"].(map[string]any); ok {
			stages[fmt.Sprint(pr["step"], " ", pr["label"])] = true
		}
		return b["state"] == "running"
	})
	t.Logf("stages seen: %v", stages)
	if len(stages) == 0 {
		t.Error("no start stages")
	}
	begin := time.Now()
	waitFor(t, p, base, "sleep", 5*time.Minute, is("sleeping"))
	if d := time.Since(begin); d < 50*time.Second {
		t.Errorf("asleep after only %s", d)
	}
	r := p.mustDo(200, "GET", base+"/resources", nil)
	t.Logf("resources: %v", r)
	if r["run"].(map[string]any)["peakMemoryBytes"].(float64) < 100<<20 || r["diskBytes"].(float64) < 10<<20 {
		t.Errorf("last run: %v", r)
	}

	if code, out := p.raw("PUT", base+"/files/text", "application/json",
		[]byte(`{"path":"ops.json","content":"[{\"uuid\":\"069a79f4-44e9-4726-a5be-fca90e38aaf5\",\"name\":\"Notch\",\"level\":4}]"}`)); code >= 300 {
		t.Fatalf("write ops.json: %d %s", code, out)
	}
	deadline := time.Now().Add(20 * time.Second)
	said := ""
	for said == "" && time.Now().Before(deadline) {
		said = joinMinecraft(port, "Stranger")
		time.Sleep(200 * time.Millisecond)
	}
	if !strings.Contains(said, "only starts for players it knows") {
		t.Fatalf("a stranger was told %q", said)
	}
	time.Sleep(2 * time.Second)
	waitFor(t, p, base, "still asleep", time.Second, is("sleeping"))

	// Maintenance mode keeps it asleep, also for players it knows.
	p.mustDo(200, "PUT", base+"/maintenance", map[string]any{"on": true})
	if said = joinMinecraft(port, "Notch"); !strings.Contains(said, "closed for maintenance") {
		t.Fatalf("in maintenance, a known player was told %q", said)
	}
	p.mustDo(200, "PUT", base+"/maintenance", map[string]any{"on": false})

	if said = joinMinecraft(port, "Notch"); !strings.Contains(said, "Starting up, join again in a moment") {
		t.Fatalf("a known player was told %q", said)
	}
	waitFor(t, p, base, "woken", 5*time.Minute, is("running"))
	// Now the game itself answers: it wants to encrypt, or knows us not.
	if said = joinMinecraft(port, "Notch"); strings.Contains(said, "Starting up") || said == "" {
		t.Errorf("after waking: %q", said)
	}
	p.mustDo(202, "POST", base+"/actions/stop", nil)
	waitFor(t, p, base, "stop", 3*time.Minute, is("stopped"))
	if said = joinMinecraft(port, "Notch"); said != "" {
		t.Errorf("a stopped server answered %q", said)
	}
}

// joinMinecraft joins like a Minecraft client and returns the first answer.
func joinMinecraft(port int, name string) string {
	return joinMinecraftAt(fmt.Sprintf("127.0.0.1:%d", port), name)
}

func joinMinecraftAt(address, name string) string {
	c, err := net.DialTimeout("tcp", address, 5*time.Second)
	if err != nil {
		return ""
	}
	defer func() { _ = c.Close() }()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	str := func(b []byte, s string) []byte { return append(binary.AppendUvarint(b, uint64(len(s))), s...) }
	send := func(b []byte) { _, _ = c.Write(append(binary.AppendUvarint(nil, uint64(len(b))), b...)) }
	host, p, _ := net.SplitHostPort(address)
	port, _ := strconv.Atoi(p)
	hs := str(binary.AppendUvarint([]byte{0}, playerVersion), host)
	send(append(binary.BigEndian.AppendUint16(hs, uint16(port)), 2)) //nolint:gosec // a port
	send(append(str([]byte{0}, name), make([]byte, 16)...))
	r := bufio.NewReader(c)
	n, err := binary.ReadUvarint(r)
	if err != nil || n > 1<<16 {
		return ""
	}
	b := make([]byte, n)
	_, _ = io.ReadFull(r, b)
	return string(b)
}

// playerVersion is the game version (as a protocol number) the test's
// players have: Minecraft 1.21.5, unless speakLike changed it.
var playerVersion uint64 = 770

// speakLike gives the players the server's own version. Without it, the
// server only says that their game is too old.
func speakLike(t *testing.T, port int) {
	t.Helper()
	c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	_, _ = c.Write([]byte{7, 0, 0, 1, 'x', 0, 1, 1, 1, 0}) // hello, then "how are you"
	r := bufio.NewReader(c)
	var n uint64
	for range 3 { // length, kind, length of the text
		if n, err = binary.ReadUvarint(r); err != nil {
			t.Fatal(err)
		}
	}
	var v struct{ Version struct{ Protocol uint64 } }
	if err := json.NewDecoder(io.LimitReader(r, int64(n))).Decode(&v); err != nil || v.Version.Protocol == 0 { //nolint:gosec // short
		t.Fatalf("the server's version: %v %v", v, err)
	}
	old := playerVersion
	playerVersion = v.Version.Protocol
	t.Cleanup(func() { playerVersion = old })
}
