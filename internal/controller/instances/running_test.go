// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
	builtin "github.com/azzzooiho/hearthkeep/templates"
)

func logLines(t *testing.T, name string) []string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "logs", name+".log"))
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

func builtinTemplate(t *testing.T, id string) *templates.Template {
	t.Helper()
	reg, err := templates.Load(builtin.FS(), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	tpl, ok := reg.Get(id)
	if !ok {
		t.Fatalf("no template %s", id)
	}
	return tpl
}

// The logs are from real servers (see the template's sources), except for
// ARK's, which is put together from the lines its sources quote.
func TestStages(t *testing.T) {
	for _, tc := range []struct{ tpl, log, want string }{
		{"minecraft-java", "minecraft-van", "1/4 Starting the server program; 3/4 Reading the settings; 4/4 Loading the world"},
		{"minecraft-java", "minecraft-paper", "1/4 Starting the server program; 2/4 Loading mods and plugins; 3/4 Reading the settings; 4/4 Loading the world"},
		{"ark-survival-ascended", "ark", "1/4 Starting the game; 2/4 Loading mods; 3/4 Loading the world; 4/4 Almost ready"},
	} {
		s := newStageTracker(builtinTemplate(t, tc.tpl).Lifecycle.Stages)
		var got []string
		last := 0
		var mods, percent int
		for _, l := range logLines(t, tc.log) {
			if s.line(l) && s.p.Step != last {
				last = s.p.Step
				got = append(got, fmt.Sprintf("%d/%d %s", s.p.Step, s.p.Steps, s.p.Label))
			}
			if s.p.Step == 2 && s.p.Total == 5 {
				mods = s.p.Done
			}
			percent = s.p.Percent
		}
		if g := strings.Join(got, "; "); g != tc.want {
			t.Errorf("%s:\n got %s\nwant %s", tc.log, g, tc.want)
		}
		if tc.log == "ark" && mods != 3 {
			t.Errorf("mods loaded: %d", mods)
		}
		if tc.log == "minecraft-van" && percent != 100 {
			t.Errorf("world percent %d", percent)
		}
	}
}

func TestExplain(t *testing.T) {
	tpl := builtinTemplate(t, "minecraft-java")
	for log, want := range map[string]string{
		"minecraft-eula": "The Minecraft licence (EULA) is not accepted",
		"minecraft-port": "Another program already uses this server's port",
		"minecraft-oom":  "The server ran out of memory",
		"minecraft-j21":  "A mod, a plugin or the server needs a newer Java version",
		"minecraft-dmg":  "The world is damaged and cannot be loaded",
		"minecraft-fab":  "The mod Needs API needs another mod: fabric-api",
		// These two ran fine.
		"minecraft-van":   "",
		"minecraft-paper": "",
	} {
		title, fix, ok := tpl.Explain(logLines(t, log))
		if title != want || ok != (want != "") || (ok && fix == "") {
			t.Errorf("%s: %q (%q)", log, title, fix)
		}
	}
	for line, want := range map[string]string{
		"write /data/world/x: no space left on device":     "The disk is full",
		`exec: "wine": executable file not found in $PATH`: "Wine, the program that runs Windows games on Linux, is missing or broken",
	} {
		if title, _, _ := builtinTemplate(t, "assetto-corsa-competizione").Explain([]string{line}); title != want {
			t.Errorf("%q: %q", line, title)
		}
	}
}

func TestSteamProgress(t *testing.T) {
	p := steamProgress(" Update state (0x61) downloading, progress: 42.87 (123 / 456)")
	if p == nil || p.Label != "Downloading the game" || p.Percent != 42 {
		t.Errorf("%+v", p)
	}
	if p := steamProgress("Success! App '1007' fully installed."); p != nil {
		t.Errorf("%+v", p)
	}
}

// installed creates a Minecraft server that is ready to start.
func (h *harness) installed(t *testing.T, name string) string {
	t.Helper()
	in, err := h.m.Create(context.Background(), CreateInput{Name: name, TemplateID: "minecraft-java", AcceptEULA: true, By: "admin",
		Settings: map[string]any{"flavor": "vanilla", "memory": 2048}})
	if err != nil {
		t.Fatal(err)
	}
	h.wait(t, in.ID, StateStopped)
	return in.ID
}

func (h *harness) wait(t *testing.T, id string, want State) Status {
	t.Helper()
	var st Status
	eventually(t, "state "+string(want), func() bool {
		in, err := h.m.Get(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		st = h.m.Status(in)
		return st.State == want && st.Busy == ""
	})
	return st
}

func TestCrashIsExplained(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	id := h.installed(t, "A")
	if err := h.m.SetRestartOnCrash(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	h.agent.mu.Lock()
	h.agent.readyLine = `[PluginInitializerManager] Initializing plugins...`
	h.agent.mu.Unlock()
	if err := h.m.Start(ctx, id); err != nil {
		t.Fatal(err)
	}
	st := h.wait(t, id, StateStarting)
	eventually(t, "progress", func() bool {
		in, _ := h.m.Get(ctx, id)
		st = h.m.Status(in)
		return st.Progress != nil && st.Progress.Step == 2
	})
	h.agent.mu.Lock()
	h.agent.addLines(id, line(agentv1.ConsoleStream_CONSOLE_STREAM_STDOUT, "[ModernPluginLoadingStrategy] Could not load plugin 'p2.jar' in folder 'plugins'"))
	h.agent.mu.Unlock()
	eventually(t, "notice", func() bool {
		in, _ := h.m.Get(ctx, id)
		n := h.m.Status(in).Notices
		return len(n) == 1 && n[0].Title == "The plugin file p2.jar could not be loaded"
	})
	h.agent.mu.Lock()
	// What people type or the panel writes is no evidence.
	h.agent.addLines(id, line(agentv1.ConsoleStream_CONSOLE_STREAM_STDIN, "say No space left on device"),
		line(agentv1.ConsoleStream_CONSOLE_STREAM_STDOUT, "[ServerMain/ERROR]: Failed to load world data. World files may be corrupted. Shutting down."))
	h.agent.mu.Unlock()
	h.agent.exit(id, 0)
	eventually(t, "explanation", func() bool {
		in, _ := h.m.Get(ctx, id)
		st = h.m.Status(in)
		return st.State == StateCrashed && st.Problem != nil
	})
	if st.Problem.Title != "The world is damaged and cannot be loaded" || len(st.Notices) != 0 {
		t.Errorf("problem %+v, notices %v", st.Problem, st.Notices)
	}
	// It is still known after a panel restart.
	r, err := h.store.LastRun(ctx, id)
	if err != nil || r.Problem == nil || *r.Problem != *st.Problem || r.EndedAt == nil {
		t.Errorf("stored run %+v, %v", r, err)
	}
	h.agent.mu.Lock()
	h.agent.readyLine = `Done (3.210s)! For help, type "help"`
	h.agent.mu.Unlock()
	if err := h.m.Start(ctx, id); err != nil {
		t.Fatal(err)
	}
	if st := h.wait(t, id, StateRunning); st.Problem != nil || st.Progress != nil {
		t.Errorf("after a good start: %+v %+v", st.Problem, st.Progress)
	}
}

func TestFailedStartIsExplained(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	id := h.installed(t, "A")
	h.agent.mu.Lock()
	h.agent.startErr = errors.New("driver failed: Bind for 0.0.0.0:25565 failed: port is already allocated")
	h.agent.mu.Unlock()
	if err := h.m.Start(ctx, id); err != nil {
		t.Fatal(err)
	}
	eventually(t, "explanation", func() bool {
		in, _ := h.m.Get(ctx, id)
		st := h.m.Status(in)
		return st.State == StateStopped && st.Problem != nil && strings.Contains(st.Problem.Title, "port")
	})
}

func TestResources(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	id := h.installed(t, "A")
	r, err := h.m.Resources(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if want := int64(2048+512+512) << 20; r.MemoryLimit != want || r.Run != nil || r.DiskBytes <= 0 {
		t.Errorf("%+v", r)
	}
	start := time.Unix(1000, 0)
	for _, step := range []func() error{
		func() error { return h.store.RunStarted(ctx, id, start) },
		func() error { return h.store.RunImage(ctx, id, "java:21", "sha256:abc") },
		func() error { return h.store.RunPeak(ctx, id, 500, 50) },
		func() error { return h.store.RunPeak(ctx, id, 300, 90) },
		func() error { return h.store.RunStarted(ctx, id, start) }, // the panel restarted
	} {
		if err := step(); err != nil {
			t.Fatal(err)
		}
	}
	if r, err = h.m.Resources(ctx, id); err != nil || r.Run.PeakMemory != 500 || r.Run.PeakCPU != 90 || r.Run.Image != "java:21" || r.Run.ImageDigest != "sha256:abc" {
		t.Errorf("%+v %v", r.Run, err)
	}
	if err := h.store.RunStarted(ctx, id, start.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if r, err = h.m.Resources(ctx, id); err != nil || r.Run.PeakMemory != 0 {
		t.Errorf("new run %+v %v", r.Run, err)
	}
}

func TestMemoryCheck(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	a, b := h.installed(t, "A"), h.installed(t, "B")
	h.agent.mu.Lock()
	h.agent.memTotal, h.agent.memFree = 5000, 4500
	h.agent.mu.Unlock()
	if err := h.m.Start(ctx, a); err != nil {
		t.Fatal(err)
	}
	h.wait(t, a, StateRunning)
	// A has only begun to use its memory: 4500 are free, but it will grow
	// to 2048, so B's 2048 do not fit next to the reserve of 512.
	var me *MemoryError
	if err := h.m.Start(ctx, b); !errors.As(err, &me) {
		t.Fatalf("start: %v", err)
	}
	if me.Need != 2048<<20 || me.Free != (4500-512-2048)<<20 || len(me.Stoppable) != 1 || me.Stoppable[0].ID != a || !me.Stoppable[0].Enough {
		t.Errorf("%+v", me)
	}
	if strings.Contains(me.Error(), "A") || !strings.Contains(me.Error(), "needs about 2.0 GB, but only 1.9 GB is free") {
		t.Errorf("message %q", me)
	}
	h.wait(t, b, StateStopped)
	// A restart of A counts its own memory as free.
	if err := h.m.Restart(ctx, a); err != nil {
		t.Errorf("restart: %v", err)
	}
	h.wait(t, a, StateRunning)
	if err := h.m.StartAnyway(ctx, b); err != nil {
		t.Errorf("forced start: %v", err)
	}
	h.wait(t, b, StateRunning)

	h.agent.mu.Lock()
	h.agent.memTotal = 2200
	h.agent.mu.Unlock()
	if err := h.m.Stop(ctx, b); err != nil {
		t.Fatal(err)
	}
	h.wait(t, b, StateStopped)
	if err := h.m.Start(ctx, b); err == nil || !strings.Contains(err.Error(), "The whole machine has") {
		t.Errorf("too small a machine: %v", err)
	}
}

func TestMemoryNeed(t *testing.T) {
	ark := builtinTemplate(t, "ark-survival-ascended")
	in := store.Instance{Settings: map[string]any{"memory": int64(16384)}}
	for peak, want := range map[int64]int64{0: 11264, 13000 << 20: 13000, 20000 << 20: 16384} {
		if got := memoryNeed(ark, in, peak); got != want<<20 {
			t.Errorf("peak %d: %d MiB", peak>>20, got>>20)
		}
	}
}

func TestStopWhenEmpty(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	id := h.installed(t, "A")
	if err := h.m.SetSleep(ctx, id, 0, true); !errors.Is(err, ErrInvalid) {
		t.Errorf("wake without a wait: %v", err)
	}
	if err := h.m.SetSleep(ctx, id, 10, false); err != nil {
		t.Fatal(err)
	}
	if err := h.m.Start(ctx, id); err != nil {
		t.Fatal(err)
	}
	h.wait(t, id, StateRunning)
	list := func(s string) {
		h.agent.mu.Lock()
		h.agent.list = s
		h.agent.mu.Unlock()
	}
	now := time.Now()
	check := func(after time.Duration) {
		h.m.checkEmpty(ctx, id, h.m.refreshPlayers(ctx, id), now.Add(after))
	}
	check(0) // two players
	check(time.Hour)
	list("There are 0 of a max of 20 players online: ")
	check(time.Hour)
	check(time.Hour + 9*time.Minute)
	list("") // the server does not answer: start counting again
	check(time.Hour + 11*time.Minute)
	list("There are 0 of a max of 20 players online: ")
	check(time.Hour + 12*time.Minute)
	in, _ := h.m.Get(ctx, id)
	if st := h.m.Status(in); st.State != StateRunning || st.EmptyStopAt == nil {
		t.Fatalf("state %s, stops at %v", st.State, st.EmptyStopAt)
	}
	check(time.Hour + 22*time.Minute)
	h.wait(t, id, StateStopped)
	if in, _ = h.m.Get(ctx, id); in.WantRunning || in.Asleep {
		t.Errorf("after the stop: %+v", in)
	}
}

func TestLogPlayersAreSureOnlyFromTheStart(t *testing.T) {
	acc := builtinTemplate(t, "assetto-corsa-competizione")
	pl := newPlayerLog(acc, nil)
	if pl.players().Sure {
		t.Error("sure without having seen anything")
	}
	pl.line("3 client(s) online")
	if p := pl.players(); !p.Sure || p.Online != 3 {
		t.Errorf("%+v", p)
	}
}

// mcJoin joins as Minecraft does and returns the message, or "" when the
// server is not there.
func mcJoin(t *testing.T, port int, name string) string {
	t.Helper()
	c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), time.Second)
	if err != nil {
		return ""
	}
	defer func() { _ = c.Close() }()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	str := func(b []byte, s string) []byte { return append(binary.AppendUvarint(b, uint64(len(s))), s...) }
	send := func(b []byte) { _, _ = c.Write(append(binary.AppendUvarint(nil, uint64(len(b))), b...)) }
	send(append(str([]byte{0, 0x89, 0x06}, "localhost"), 0x63, 0xdd, 2))
	send(append(str([]byte{0}, name), make([]byte, 16)...))
	r := bufio.NewReader(c)
	if _, err := binary.ReadUvarint(r); err != nil {
		return ""
	}
	b, _ := io.ReadAll(r)
	if len(b) == 0 {
		return ""
	}
	_, n := binary.Uvarint(b[1:])
	var msg struct{ Text string }
	if err := json.Unmarshal(b[1+n:], &msg); err != nil {
		t.Fatalf("%q: %v", b, err)
	}
	return msg.Text
}

func TestSleepAndWake(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	id := h.installed(t, "A")
	in, _ := h.m.Get(ctx, id)
	port := 0
	for _, p := range in.Ports {
		if p.Name == "game" {
			port = p.Port
		}
	}
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(h.agent.dir, id, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("ops.json", `[{"uuid":"1","name":"Boss"}]`)
	write("banned-players.json", `[{"uuid":"2","name":"Griefer"}]`)
	for _, n := range []string{"Steve", "Griefer"} {
		if err := h.store.PlayerJoined(ctx, id, n, "", time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.m.SetSleep(ctx, id, 10, true); err != nil {
		t.Fatal(err)
	}
	sleep := func() {
		t.Helper()
		if err := h.m.Start(ctx, id); err != nil && !errors.Is(err, ErrState) {
			t.Fatal(err)
		}
		h.wait(t, id, StateRunning)
		if err := h.m.stop(ctx, id, true); err != nil {
			t.Fatal(err)
		}
		h.wait(t, id, StateSleeping)
		eventually(t, "port held", func() bool { return h.m.holdsPort(id, port) })
	}
	sleep()
	for _, n := range []string{"Stranger", "Griefer"} {
		if got := mcJoin(t, port, n); got != sayStranger {
			t.Errorf("%s: %q", n, got)
		}
	}
	h.wait(t, id, StateSleeping)
	if got := mcJoin(t, port, "steve"); got != sayWaking {
		t.Errorf("known player: %q", got)
	}
	h.wait(t, id, StateRunning)
	if h.m.holdsPort(id, port) {
		t.Error("the panel still holds the port")
	}
	l, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
	if err != nil {
		t.Fatalf("port not free for the game: %v", err)
	}
	_ = l.Close()

	// Too little memory: it stays asleep and says so.
	sleep()
	h.agent.mu.Lock()
	h.agent.memFree = 600
	h.agent.mu.Unlock()
	if got := mcJoin(t, port, "Boss"); got != sayMemory {
		t.Errorf("no memory: %q", got)
	}
	h.agent.mu.Lock()
	h.agent.memFree = 60000
	h.agent.mu.Unlock()
	h.wait(t, id, StateSleeping)

	// Another port: the panel moves along.
	free, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	next := free.Addr().(*net.TCPAddr).Port
	_ = free.Close()
	if _, err := h.m.SetPorts(ctx, id, map[string]int{"game": next}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "new port held", func() bool { return h.m.holdsPort(id, next) })

	// Stop ends the sleep.
	if err := h.m.Stop(ctx, id); err != nil {
		t.Fatal(err)
	}
	h.wait(t, id, StateStopped)
	if got := mcJoin(t, next, "Boss"); got != "" {
		t.Errorf("answered after Stop: %q", got)
	}
}

func TestWhitelistDecidesWhoWakes(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	id := h.installed(t, "A")
	if err := os.WriteFile(filepath.Join(h.agent.dir, id, "whitelist.json"), []byte(`[{"uuid":"1","name":"Friend"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := h.store.PlayerJoined(ctx, id, "Visitor", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, on := range []bool{false, true} {
		if _, err := h.m.SaveSettings(ctx, id, map[string]any{"white_list": on}); err != nil {
			t.Fatal(err)
		}
		for name, want := range map[string]bool{"Friend": true, "Visitor": !on, "Nobody": false} {
			if ok, err := h.m.mayWake(ctx, id, name); err != nil || ok != want {
				t.Errorf("whitelist %v, %s: %v %v", on, name, ok, err)
			}
		}
	}
}

func TestWakesAreLimited(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	id := h.installed(t, "A")
	if err := h.store.PlayerJoined(ctx, id, "Steve", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	l := h.m.get(id)
	h.m.mu.Lock()
	for range maxWakes {
		l.wakes = append(l.wakes, time.Now())
	}
	h.m.mu.Unlock()
	if got := h.m.wake(ctx, id, "Steve", "203.0.113.5", nil); got != sayTooOften {
		t.Errorf("%q", got)
	}
}

func TestHoldPortRefusesLowPorts(t *testing.T) {
	h := newHarness(t)
	s := h.m.d.Agent.HoldPort(context.Background())
	_ = s.Send(&agentv1.HoldPortRequest{Request: &agentv1.HoldPortRequest_Config{Config: &agentv1.HoldPortConfig{Port: 80}}})
	if _, err := s.Receive(); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Errorf("%v", err)
	}
}

func TestCompressedMemoryMakesRoom(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	id := h.installed(t, "A")
	if err := h.m.SetCompressedMemory(ctx, id, true); !errors.Is(err, ErrInvalid) {
		t.Errorf("Minecraft: %v", err)
	}
	ark := builtinTemplate(t, "ark-survival-ascended")
	in := store.Instance{ID: "ark", TemplateID: ark.ID, Settings: map[string]any{"memory": int64(12288)}}
	set := func(free, size, stored uint64) {
		h.agent.mu.Lock()
		h.agent.memTotal, h.agent.memFree = 13500, free
		h.agent.compressed = &agentv1.CompressedMemory{SizeBytes: size << 20, StoredBytes: stored << 20}
		h.agent.mu.Unlock()
	}
	for _, c := range []struct {
		on                 bool
		free, size, stored uint64
		fits               bool
	}{
		{false, 11000, 6000, 0, false},
		{true, 11000, 6000, 0, true},
		{true, 11000, 0, 0, false},       // the machine is not set up
		{true, 11000, 6000, 5500, false}, // it is full
		{true, 8000, 60000, 0, false},    // never more than a quarter
	} {
		in.CompressedMemory = c.on
		set(c.free, c.size, c.stored)
		if err := h.m.checkMemory(ctx, in); (err == nil) != c.fits {
			t.Errorf("%+v: %v", c, err)
		}
	}
}
