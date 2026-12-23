// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"

	"github.com/azzzooiho/hearthkeep/internal/controller/lag"
	"github.com/azzzooiho/hearthkeep/internal/controller/mods"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
)

func init() {
	lagSeconds, lagPoll = 1, 20*time.Millisecond
	pregenInterval, pregenSample, pregenSettle = 30*time.Millisecond, 150*time.Millisecond, 10*time.Millisecond
}

// HTTPGet stands for a page inside the game server.
func (f *fakeAgent) HTTPGet(_ context.Context, req *connect.Request[agentv1.HTTPGetRequest]) (*connect.Response[agentv1.HTTPGetResponse], error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.gets++
	b, ok := f.pages[req.Msg.GetPath()]
	if !ok {
		return connect.NewResponse(&agentv1.HTTPGetResponse{Status: 404}), nil
	}
	return connect.NewResponse(&agentv1.HTTPGetResponse{Status: 200, Body: []byte(b)}), nil
}

func (f *fakeAgent) set(fn func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn()
}

func (h *harness) commands(id string) []string {
	h.agent.mu.Lock()
	defer h.agent.mu.Unlock()
	return slices.Clone(h.agent.inputs[id])
}

// onPaper makes a server that has the helper plugins on offer.
func onPaper(t *testing.T) (*harness, string) {
	t.Helper()
	src := &fakeSource{name: mods.Modrinth, versions: map[string][]mods.Version{}}
	for _, tool := range []Tool{toolChunky, toolMap} {
		src.versions[tool.Project] = []mods.Version{ver(tool.Project, tool.ID+"-1", tool.ID+".jar", 1)}
	}
	h := newHarness(t, func(d *Deps) { d.Mods = map[string]mods.Source{mods.Modrinth: src} })
	h.agent.set(func() { h.agent.diskFree = 100 << 30 })
	id := h.installed(t, "Fast")
	if _, err := h.store.DB.Exec(`UPDATE instances SET install = json_set(install, '$.flavor', 'paper') WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	return h, id
}

func TestLagCheck(t *testing.T) {
	h, id := onPaper(t)
	ctx := context.Background()
	if err := h.m.CheckLag(ctx, id); !errors.Is(err, ErrState) {
		t.Fatalf("a stopped server: %v", err)
	}
	profile, err := os.ReadFile(filepath.Join("..", "..", "spark", "testdata", "cows.sparkprofile"))
	if err != nil {
		t.Fatal(err)
	}
	h.writeFile(t, id, "plugins/spark/profile-old.sparkprofile", "made by the owner")
	ticks := uint64(1000)
	n := 0
	h.agent.set(func() {
		h.agent.ticks = func() (uint64, uint64) { ticks += 1000; return ticks, ticks / 5 }
		h.agent.onInput = func(id, line string) {
			if strings.HasPrefix(line, "spark profiler start") {
				n++
				p := h.agent.path(id, fmt.Sprintf("plugins/spark/profile-%d.sparkprofile", n))
				_ = os.WriteFile(p, profile, 0o600)
			}
		}
	})
	if err := h.m.Start(ctx, id); err != nil {
		t.Fatal(err)
	}
	h.waitState(t, id, StateRunning)

	check := func() LagStatus {
		t.Helper()
		if err := h.m.CheckLag(ctx, id); err != nil {
			t.Fatal(err)
		}
		if err := h.m.CheckLag(ctx, id); !errors.Is(err, ErrState) {
			t.Fatalf("two checks at once: %v", err)
		}
		if st, err := h.m.Lag(ctx, id); err != nil || st.Until == nil {
			t.Fatalf("%+v, %v", st, err)
		}
		var st LagStatus
		eventually(t, "the answer", func() bool { st, err = h.m.Lag(ctx, id); return err == nil && st.Until == nil })
		return st
	}
	st := check()
	if st.Error != nil || st.Report == nil || st.File != "plugins/spark/profile-1.sparkprofile" {
		t.Fatalf("%+v", st)
	}
	if !slices.ContainsFunc(st.Report.Causes, func(c lag.Cause) bool { return c.Kind == lag.KindCrowd && strings.Contains(c.What, "cow") }) {
		t.Fatalf("no cows in %+v", st.Report.Causes)
	}
	if st.Report.Steal < .15 || st.Report.Steal > .25 {
		t.Fatalf("steal %v", st.Report.Steal)
	}
	// It must never be sent to spark's website.
	for _, c := range h.commands(id) {
		if strings.HasPrefix(c, "spark") && !strings.Contains(c, "--save-to-file") {
			t.Fatalf("%q uploads", c)
		}
	}
	if st = check(); st.File != "plugins/spark/profile-2.sparkprofile" {
		t.Fatalf("second: %+v", st)
	}
	if h.agent.file(id, "plugins/spark/profile-1.sparkprofile") != "" {
		t.Fatal("the panel's older profile is still there")
	}
	if h.agent.file(id, "plugins/spark/profile-old.sparkprofile") == "" {
		t.Fatal("the owner's own profile is gone")
	}

	// A file that is no profile keeps the last answer and says why.
	h.agent.set(func() { profile = []byte("not a profile") })
	if st = check(); st.Error == nil || st.Report == nil || st.File != "plugins/spark/profile-2.sparkprofile" {
		t.Fatalf("broken: %+v", st)
	}
}

func TestToolsNeedTheRightServer(t *testing.T) {
	h, id := onPaper(t)
	ctx := context.Background()
	set := func(k, v string) {
		t.Helper()
		if _, err := h.store.DB.Exec(`UPDATE instances SET install = json_set(install, ?, ?) WHERE id = ?`, "$."+k, v, id); err != nil {
			t.Fatal(err)
		}
	}
	set("version", "1.20.6")
	if st, err := h.m.Lag(ctx, id); err != nil || st.Tool.Supported || !st.Tool.TooOld {
		t.Fatalf("old Paper: %+v, %v", st, err)
	}
	set("flavor", "vanilla")
	if st, err := h.m.Pregen(ctx, id); err != nil || st.Tool.Supported {
		t.Fatalf("vanilla: %+v, %v", st, err)
	}
	if _, err := h.m.AddTool(ctx, id, "chunky", "admin"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("vanilla: %v", err)
	}
	if err := h.m.SetMap(ctx, id, MapSettings{Enabled: true, Accept: true}, "admin"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("vanilla map: %v", err)
	}
	if _, err := h.m.AddTool(ctx, id, "bluemap", "admin"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("the map has its own switch: %v", err)
	}
}

// chunky plays the plugin in the console. It makes 200 chunks each time it
// is told to work.
type chunky struct {
	h      *harness
	left   bool // an unfinished task
	chunks int
	asks   func(id string)
}

func (c *chunky) say(id, format string, a ...any) {
	c.h.agent.addLines(id, line(agentv1.ConsoleStream_CONSOLE_STREAM_STDOUT, "[12:00:01 INFO]: [Chunky] "+fmt.Sprintf(format, a...)))
}

func (c *chunky) work(id string) {
	c.left = true
	c.chunks += 200
	p := c.h.agent.path(id, "world/region")
	_ = os.MkdirAll(p, 0o750)
	_ = os.WriteFile(filepath.Join(p, fmt.Sprintf("r.%d.0.mca", c.chunks)), make([]byte, 200*10000), 0o600)
	c.say(id, "Task running for minecraft:overworld. Processed: %d chunks (1.00%%), ETA: 0:04:02, Rate: 50.0 cps, Current: 11, 4", c.chunks)
}

func (c *chunky) input(id, cmd string) {
	switch {
	case cmd == "chunky start":
		if c.left {
			c.say(id, "A task was already started for this world. To continue running it, type '/chunky continue'. To start a new task, type '/chunky confirm'.")
			c.asks = func(id string) { c.chunks = 0; c.work(id) }
			return
		}
		c.chunks = 0
		c.work(id)
	case strings.HasPrefix(cmd, "chunky continue"):
		c.work(id)
	case strings.HasPrefix(cmd, "chunky cancel"):
		if c.left {
			c.say(id, "Cancelled tasks cannot be continued. If you are sure you want to cancel, type '/chunky confirm'.")
			c.asks = func(string) { c.left = false }
		}
	case cmd == "chunky confirm":
		if c.asks != nil {
			c.asks(id)
			c.asks = nil
		}
	}
}

func TestPregen(t *testing.T) {
	h, id := onPaper(t)
	ctx := context.Background()
	c := &chunky{h: h}
	h.agent.set(func() { h.agent.onInput = c.input; h.agent.list = "There are 0 of a max of 20 players online:" })
	area := PregenArea{Dimension: "overworld", Radius: 1000, Shape: "square"}

	if err := h.m.MeasurePregen(ctx, id, area); !errors.Is(err, ErrState) {
		t.Fatalf("without Chunky: %v", err)
	}
	if st, err := h.m.AddTool(ctx, id, "chunky", "admin"); err != nil || !st.Installed || st.Restart {
		t.Fatalf("%+v, %v", st, err)
	}
	if err := h.m.Start(ctx, id); err != nil {
		t.Fatal(err)
	}
	h.waitState(t, id, StateRunning)
	for _, bad := range []PregenArea{
		{Dimension: "aether", Radius: 1000, Shape: "square"}, {Dimension: "overworld", Radius: 5, Shape: "square"},
		{Dimension: "overworld", Radius: 1000, Shape: "star"}, {Dimension: "overworld", Radius: 1000, Shape: "square", X: 30_000_000},
	} {
		if err := h.m.MeasurePregen(ctx, id, bad); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%+v: %v", bad, err)
		}
	}
	// Too large for the disk: refused before anything is made.
	if err := h.m.MeasurePregen(ctx, id, PregenArea{Dimension: "overworld", Radius: MaxPregenRadius, Shape: "square"}); !errors.Is(err, ErrInvalid) || len(h.commands(id)) != 0 {
		t.Fatalf("full disk: %v, %v", err, h.commands(id))
	}

	state := func(want string) PregenStatus {
		t.Helper()
		var st PregenStatus
		eventually(t, "job "+want, func() bool {
			var err error
			st, err = h.m.Pregen(ctx, id)
			return err == nil && st.Job != nil && st.Job.State == want
		})
		return st
	}
	c.left = true // of a job cancelled while the server was off
	if err := h.m.MeasurePregen(ctx, id, area); err != nil {
		t.Fatal(err)
	}
	st := state(PregenMeasured)
	if j := st.Job; !j.Measured || j.BytesPerChunk != 10000 || j.Chunks != 200 || j.Total != 127*127 {
		t.Fatalf("%+v", j)
	}
	if !slices.Contains(h.commands(id), "chunky confirm") {
		t.Fatalf("the old job was not replaced: %v", h.commands(id))
	}
	if h.m.pregenOn(id) {
		t.Fatal("it must wait for a yes")
	}
	if err := h.m.StartPregen(ctx, id); err != nil {
		t.Fatal(err)
	}
	eventually(t, "working", func() bool { return h.m.pregenOn(id) })

	// It waits while somebody plays, and goes on when they left.
	players := func(list string) {
		h.agent.set(func() { h.agent.list = list })
		h.m.refreshPlayers(ctx, id)
	}
	players("There are 1 of a max of 20 players online: Alex")
	eventually(t, "waiting", func() bool { st, _ := h.m.Pregen(ctx, id); return st.Waiting && st.Job.State == PregenRunning })
	players("There are 0 of a max of 20 players online:")
	eventually(t, "working again", func() bool { return h.m.pregenOn(id) })

	// While it works the server neither stops nor sleeps.
	if _, err := h.store.DB.Exec(`UPDATE instances SET stop_when_empty = 1 WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	h.m.checkEmpty(ctx, id, true, time.Now())
	h.m.checkEmpty(ctx, id, true, time.Now().Add(time.Hour))
	if s := h.state(t, id).State; s != StateRunning {
		t.Fatalf("the empty server is %s", s)
	}

	// It goes on after a restart.
	if err := h.m.Restart(ctx, id); err != nil {
		t.Fatal(err)
	}
	eventually(t, "working after a restart", func() bool { return h.m.pregenOn(id) && h.state(t, id).State == StateRunning })

	if err := h.m.PausePregen(ctx, id); err != nil {
		t.Fatal(err)
	}
	if h.m.pregenOn(id) {
		t.Fatal("paused, but still working")
	}
	if err := h.m.MeasurePregen(ctx, id, area); !errors.Is(err, ErrState) {
		t.Fatalf("a second job: %v", err)
	}
	// A disk that fills up pauses it.
	if err := h.m.StartPregen(ctx, id); err != nil {
		t.Fatal(err)
	}
	h.agent.set(func() { h.agent.diskFree = 1 << 30 })
	if st := state(PregenPaused); st.Job.Problem != PregenDiskFull {
		t.Fatalf("%+v", st.Job)
	}
	if err := h.m.StartPregen(ctx, id); !errors.Is(err, ErrInvalid) {
		t.Fatalf("still full: %v", err)
	}
	h.agent.set(func() { h.agent.diskFree = 100 << 30 })
	if err := h.m.CancelPregen(ctx, id); err != nil {
		t.Fatal(err)
	}
	eventually(t, "Chunky forgot it", func() bool { h.agent.mu.Lock(); defer h.agent.mu.Unlock(); return !c.left })

	// To the end.
	if err := h.m.MeasurePregen(ctx, id, area); err != nil {
		t.Fatal(err)
	}
	state(PregenMeasured)
	if err := h.m.StartPregen(ctx, id); err != nil {
		t.Fatal(err)
	}
	h.agent.set(func() {
		h.agent.addLines(id, line(agentv1.ConsoleStream_CONSOLE_STREAM_STDOUT, "[12:00:05 INFO]: <Alex> [Chunky] Task finished for minecraft:overworld. Processed: 9 chunks (100.00%), Total time: 0:00:01"))
	})
	time.Sleep(50 * time.Millisecond)
	if st, _ := h.m.Pregen(ctx, id); st.Job.State != PregenRunning {
		t.Fatalf("a chat message ended the job: %+v", st.Job)
	}
	h.agent.set(func() {
		c.say(id, "Task finished for minecraft:overworld. Processed: 16129 chunks (100.00%%), Total time: 0:06:08")
	})
	if st := state(PregenDone); st.Job.Chunks != st.Job.Total {
		t.Fatalf("%+v", st.Job)
	}
}

func TestPregenOnlyAnswersItsOwnQuestions(t *testing.T) {
	h, id := onPaper(t)
	ctx := context.Background()
	if err := h.m.Start(ctx, id); err != nil {
		t.Fatal(err)
	}
	h.waitState(t, id, StateRunning)
	h.m.notePregen(ctx, id, "[12:00:01 INFO]: [Chunky] Cancelled tasks cannot be continued. If you are sure you want to cancel, type '/chunky confirm'.")
	if c := h.commands(id); len(c) != 0 {
		t.Fatalf("the owner's own command was confirmed: %v", c)
	}
}

func TestPregenLines(t *testing.T) {
	for l, want := range map[string][]string{
		"[07:42:50 INFO]: [Chunky] Task running for minecraft:overworld. Processed: 11594 chunks (71.88%), ETA: 0:02:01, Rate: 37.3 cps, Current: 16, 59":                             {"running", "overworld", "11594", "71.88"},
		"[07:47:52] [Server thread/INFO]: System chat: [Chunky] Task running for minecraft:the_nether. Processed: 16 chunks (2.19%), ETA: 0:00:04, Rate: 146.8 cps, Current: -8, -11": {"running", "the_nether", "16", "2.19"},
		"[07:48:13] [Server thread/INFO]: System chat: [Chunky] Task finished for minecraft:overworld. Processed: 729 chunks (100.00%), Total time: 0:00:22":                          {"finished", "overworld", "729", "100.00"},
	} {
		if g := pregenLine.FindStringSubmatch(l); g == nil || !slices.Equal(g[1:], want) {
			t.Errorf("%s: %v", l, g)
		}
	}
}

func TestWorldMap(t *testing.T) {
	h, id := onPaper(t)
	ctx := context.Background()
	on := MapSettings{Enabled: true, IdleOnly: true, ShowPlayers: true}
	if err := h.m.SetMap(ctx, id, on, "admin"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("without agreeing: %v", err)
	}
	on.Accept, on.Public = true, true
	h.writeFile(t, id, "plugins/BlueMap/core.conf", "# mine\naccept-download: false\n#render-thread-priority: 1\nscan-for-mod-resources: true\n")
	if err := h.m.SetMap(ctx, id, on, "admin"); err != nil {
		t.Fatal(err)
	}
	if got, want := h.agent.file(id, "plugins/BlueMap/core.conf"), "# mine\naccept-download: true\n#render-thread-priority: 1\nscan-for-mod-resources: true\nmetrics: false\nrender-thread-count: 1\nrender-thread-priority: 1\n"; got != want {
		t.Fatalf("core.conf:\n%s", got)
	}
	if got := h.agent.file(id, "plugins/BlueMap/plugin.conf"); !strings.Contains(got, "player-render-limit: -1\n") {
		t.Fatalf("plugin.conf:\n%s", got)
	}
	if h.agent.file(id, "plugins/bluemap.jar") == "" {
		t.Fatal("not installed")
	}
	st, err := h.m.Map(ctx, id)
	if err != nil || !st.Enabled || st.Ready || len(st.Token) < 20 {
		t.Fatalf("%+v, %v", st, err)
	}
	token := st.Token
	if got, err := h.m.MapByToken(ctx, token); err != nil || got != id {
		t.Fatalf("%q, %v", got, err)
	}

	// Files.
	h.writeFile(t, id, "bluemap/web/settings.json", "{}")
	h.writeFile(t, id, "bluemap/web/sql.php", "secret")
	h.writeFile(t, id, "bluemap/web/maps/world/textures.json.gz", "zip")
	h.writeFile(t, id, "bluemap/web/maps/.rstate/a", "x")
	h.writeFile(t, id, "bluemap/minecraft-client-1.21.4.jar", "x")
	if f, err := h.m.FindMapFile(ctx, id, "maps/world/textures.json"); err != nil || !f.Gzip {
		t.Fatalf("%+v, %v", f, err)
	}
	for _, bad := range []string{"sql.php", "../minecraft-client-1.21.4.jar", "maps/../../minecraft-client-1.21.4.jar", "maps/.rstate/a", "maps", "maps/world", "maps//world/textures.json", ""} {
		if f, err := h.m.FindMapFile(ctx, id, bad); !errors.Is(err, ErrFileMissing) {
			t.Errorf("%q: %+v, %v", bad, f, err)
		}
	}

	// Players: hidden ones are left out, and so is everyone when asked.
	const alex, steve = "ec561538-f3fd-461d-aff5-086b22154bce", "8667ba71-b85a-4004-af54-457a9734eed7"
	h.agent.set(func() {
		h.agent.pages = map[string]string{"/maps/world/live/players.json": `{"players":[{"uuid":"` + alex + `","name":"Alex","position":{"x":1.5}},{"uuid":"` + strings.ToUpper(steve) + `","name":"Steve"},{"name":"nobody"}]}`}
	})
	names := func() string {
		t.Helper()
		b, err := h.m.MapPlayers(ctx, id, "world")
		if err != nil {
			t.Fatal(err)
		}
		var v struct{ Players []struct{ Name string } }
		if err := json.Unmarshal(b, &v); err != nil || v.Players == nil {
			t.Fatalf("%s: %v", b, err)
		}
		var out []string
		for _, p := range v.Players {
			out = append(out, p.Name)
		}
		return strings.Join(out, ",")
	}
	if n := names(); n != "" {
		t.Fatalf("the server is off: %s", n)
	}
	if err := h.m.Start(ctx, id); err != nil {
		t.Fatal(err)
	}
	h.waitState(t, id, StateRunning)
	if n := names(); n != "Alex,Steve" {
		t.Fatal(n)
	}
	names()
	h.agent.set(func() {
		if h.agent.gets != 1 {
			t.Errorf("asked %d times", h.agent.gets)
		}
	})
	on.Hidden = []string{steve}
	if err := h.m.SetMap(ctx, id, on, "admin"); err != nil {
		t.Fatal(err)
	}
	if n := names(); n != "Alex" {
		t.Fatal(n)
	}
	on.ShowPlayers = false
	if err := h.m.SetMap(ctx, id, on, "admin"); err != nil {
		t.Fatal(err)
	}
	if n := names(); n != "" {
		t.Fatal(n)
	}
	if st, _ := h.m.Map(ctx, id); st.Token != token {
		t.Fatal("the public link changed by itself")
	}
	on.Renew = true
	if err := h.m.SetMap(ctx, id, on, "admin"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.m.MapByToken(ctx, token); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("the old link: %v", err)
	}
	on.Hidden = []string{"x"}
	if err := h.m.SetMap(ctx, id, on, "admin"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("no account: %v", err)
	}

	// Off: the plugin goes, the drawn map stays until it is deleted.
	if err := h.m.DeleteMap(ctx, id); !errors.Is(err, ErrState) {
		t.Fatalf("delete while on: %v", err)
	}
	if err := h.m.Stop(ctx, id); err != nil {
		t.Fatal(err)
	}
	h.waitState(t, id, StateStopped)
	if err := h.m.SetMap(ctx, id, MapSettings{}, "admin"); err != nil {
		t.Fatal(err)
	}
	st, err = h.m.Map(ctx, id)
	if err != nil || st.Enabled || st.Tool.Installed || st.Token != "" || st.DiskBytes == 0 {
		t.Fatalf("%+v, %v", st, err)
	}
	if err := h.m.DeleteMap(ctx, id); err != nil {
		t.Fatal(err)
	}
	if st, err = h.m.Map(ctx, id); err != nil || st.DiskBytes != 0 {
		t.Fatalf("%+v, %v", st, err)
	}
}

// The panel pauses the drawing by freezing the maps, one by one, and leaves
// alone what somebody froze on purpose.
func TestMapPause(t *testing.T) {
	h, id := onPaper(t)
	ctx := context.Background()
	if err := h.m.SetMap(ctx, id, MapSettings{Enabled: true, IdleOnly: true, Accept: true}, "admin"); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	drawing := map[string]bool{"world": true, "world_the_nether": true, "world_the_end": false}
	deaf := true // BlueMap still loads
	write := func() {
		maps := map[string]any{}
		for k, v := range drawing {
			maps[k] = map[string]any{"update-enabled": v}
		}
		b, _ := json.Marshal(map[string]any{"render-threads-enabled": true, "maps": maps})
		p := h.agent.path(id, "bluemap/pluginState.json")
		_ = os.MkdirAll(filepath.Dir(p), 0o750)
		_ = os.WriteFile(p, b, 0o600)
	}
	h.agent.set(func() {
		h.agent.list = "There are 1 of a max of 20 players online: Alex"
		h.agent.onInput = func(_, cmd string) {
			mu.Lock()
			defer mu.Unlock()
			f := strings.Fields(cmd)
			if deaf || len(f) != 3 || f[0] != "bluemap" {
				return
			}
			drawing[f[2]] = f[1] == "unfreeze"
			write()
		}
	})
	is := func(world, nether, end bool) func() bool {
		return func() bool {
			mu.Lock()
			defer mu.Unlock()
			return drawing["world"] == world && drawing["world_the_nether"] == nether && drawing["world_the_end"] == end
		}
	}
	mu.Lock()
	write()
	mu.Unlock()
	if err := h.m.Start(ctx, id); err != nil {
		t.Fatal(err)
	}
	h.waitState(t, id, StateRunning)
	eventually(t, "asked to pause", func() bool { return slices.Contains(h.commands(id), "bluemap freeze world") })
	mu.Lock()
	deaf = false
	mu.Unlock()
	eventually(t, "paused while somebody plays", is(false, false, false))

	players := func(list string) {
		h.agent.set(func() { h.agent.list = list })
		h.m.refreshPlayers(ctx, id)
	}
	players("There are 0 of a max of 20 players online:")
	eventually(t, "drawing again, except the one frozen by hand", is(true, true, false))
	eventually(t, "nothing left to do", func() bool {
		w, err := h.store.WorldMap(ctx, id)
		return err == nil && len(w.Frozen) == 0
	})

	h.m.mu.Lock()
	h.m.pregens[id] = &pregenRun{on: true}
	h.m.mu.Unlock()
	eventually(t, "paused while the world is made", is(false, false, false))
	if n := len(h.commands(id)); n > 0 {
		time.Sleep(5 * pregenInterval)
		if again := len(h.commands(id)); again != n {
			t.Errorf("%d more commands without a reason", again-n)
		}
	}
	h.m.mu.Lock()
	delete(h.m.pregens, id)
	h.m.mu.Unlock()
	eventually(t, "drawing again", is(true, true, false))

	// Without the switch, players do not matter.
	if err := h.m.SetMap(ctx, id, MapSettings{Enabled: true}, "admin"); err != nil {
		t.Fatal(err)
	}
	players("There are 1 of a max of 20 players online: Alex")
	time.Sleep(5 * pregenInterval)
	if !is(true, true, false)() {
		t.Error("paused all the same")
	}
	eventually(t, "drawing again after that", is(true, true, false))

	// A stop would cut a piece in half, so the drawing pauses first.
	if err := h.m.Stop(ctx, id); err != nil {
		t.Fatal(err)
	}
	h.waitState(t, id, StateStopped)
	c := h.commands(id)
	if i := slices.Index(c, "stop"); i < 2 || !slices.Contains(c[i-2:i], "bluemap freeze world") || !is(false, false, false)() {
		t.Errorf("before the stop: %q", c)
	}
	if err := h.m.Start(ctx, id); err != nil {
		t.Fatal(err)
	}
	eventually(t, "drawing again after the start", is(true, true, false))

	// Before BlueMap wrote which maps are paused, it draws all of them.
	mu.Lock()
	drawing = map[string]bool{"world": true}
	mu.Unlock()
	h.writeFile(t, id, "bluemap/web/settings.json", `{"maps":["world"]}`)
	if err := os.Remove(h.agent.path(id, "bluemap/pluginState.json")); err != nil {
		t.Fatal(err)
	}
	h.m.mu.Lock()
	h.m.pregens[id] = &pregenRun{on: true}
	h.m.mu.Unlock()
	eventually(t, "paused from the start", is(false, false, false))
}
