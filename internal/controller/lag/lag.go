// SPDX-License-Identifier: AGPL-3.0-or-later

// Package lag turns a profile of a Minecraft server into causes, most
// important first. It only says what it can back up: when nothing stands
// out, the report is not clear.
package lag

import (
	"cmp"
	_ "embed"
	"fmt"
	"math"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/azzzooiho/hearthkeep/internal/spark"
)

//go:embed rules.yaml
var rulesFile []byte

type rules struct {
	Idle  []string            `yaml:"idle"`
	Parts map[string][]string `yaml:"parts"`
}

// partOf maps "Class.method" and "Class.*" to a part of the game.
var partOf = func() map[string]string {
	var r rules
	if err := yaml.Unmarshal(rulesFile, &r); err != nil {
		panic(fmt.Sprintf("lag rules: %v", err))
	}
	out := map[string]string{}
	for _, f := range r.Idle {
		out[f] = idle
	}
	for part, fs := range r.Parts {
		for _, f := range fs {
			out[f] = part
		}
	}
	return out
}()

// Parts that are not in the rules.
const (
	idle  = "idle"
	other = "other"
)

// Kinds of causes besides the parts in rules.yaml.
const (
	KindCrowd  = "crowd"  // many animals or monsters in one place
	KindPlugin = "plugin" // a plugin or mod
	KindMemory = "memory" // the server is short on memory
	KindHost   = "host"   // other programs use the processor
	KindSteal  = "steal"  // other virtual machines use the processor
	KindPing   = "ping"   // the players' own connections
	KindPregen = "pregen" // the world is being generated in advance
)

// Verdicts.
const (
	OK   = "ok"
	Slow = "slow"
	Bad  = "bad"
)

// tick is how long a tick may take, in milliseconds.
const tick = 50

// Report is the answer to "why is it lagging?".
type Report struct {
	Verdict string `json:"verdict"`
	// Clear is false when the server is slow and nothing explains it.
	Clear bool `json:"clear"`
	// Parts is false when the server's program hides what it does.
	Parts bool `json:"parts"`

	TPS        float64       `json:"tps"`
	MSPT       spark.Average `json:"mspt"`
	Ping       spark.Average `json:"ping"`
	Players    int64         `json:"players"`
	Entities   int64         `json:"entities"`
	Chunks     int64         `json:"chunks"`
	HeapUsed   int64         `json:"heapUsed"`
	HeapMax    int64         `json:"heapMax"`
	GCShare    float64       `json:"gcShare"`
	CPUServer  float64       `json:"cpuServer"`
	CPUMachine float64       `json:"cpuMachine"`
	Steal      float64       `json:"steal"`

	Causes []Cause `json:"causes"`
}

// Cause is one thing that costs time.
type Cause struct {
	Kind string `json:"kind"`
	// Share is the part of the server's working time (0 to 1) and MS the
	// milliseconds per tick; both are 0 for causes outside the game.
	Share float64 `json:"share"`
	MS    float64 `json:"ms"`
	// Major causes are worth acting on.
	Major bool `json:"major"`
	// What is the kind of creature or the plugin's name.
	What  string `json:"what,omitempty"`
	Count int64  `json:"count,omitempty"`
	World string `json:"world,omitempty"`
	X     int    `json:"x,omitempty"`
	Z     int    `json:"z,omitempty"`
}

// Around is what the panel knows besides the profile.
type Around struct {
	// Steal is the part of the time other virtual machines took from this
	// one while measuring.
	Steal float64
	// Pregen says that the world was being generated in advance.
	Pregen bool
}

// Analyse explains a profile.
func Analyse(p *spark.Profile, a Around) *Report {
	r := &Report{
		TPS: math.Min(p.TPS, 20), MSPT: p.MSPT, Ping: p.Ping, Players: p.Players, Entities: p.Entities, Chunks: int64(len(p.Chunks)),
		HeapUsed: p.HeapUsed, HeapMax: p.HeapMax, GCShare: p.GCShare, CPUServer: p.CPUProcess, CPUMachine: p.CPUSystem,
		Steal: a.Steal, Causes: []Cause{},
	}
	switch {
	case r.TPS < 15 || p.MSPT.Median > tick:
		r.Verdict = Bad
	case r.TPS < 19 || p.MSPT.P95 > tick:
		r.Verdict = Slow
	default:
		r.Verdict = OK
	}
	busy, parts := split(p)
	r.Parts = busy == 0 || parts[other] < .7*busy
	perTick := 0.0
	if p.Ticks > 0 {
		perTick = busy / float64(p.Ticks)
	}
	inGame := func(kind, what string, t float64) Cause {
		c := Cause{Kind: kind, What: what}
		if busy > 0 {
			c.Share = t / busy
			c.MS = c.Share * perTick
		}
		// Half a tick alone is a problem on any server; on a slow one, so
		// is a fifth of the work.
		c.Major = c.MS >= tick/2 || r.Verdict != OK && c.Share >= .2
		return c
	}
	living := parts["entities"] + parts["villagers"]
	crowd := biggestCrowd(p)
	if crowd != nil && p.Entities > 0 && living > 0 {
		t := living * float64(crowd.Count) / float64(p.Entities)
		c := inGame(KindCrowd, crowd.What, t)
		c.Count, c.World, c.X, c.Z = crowd.Count, crowd.World, crowd.X, crowd.Z
		if c.Share >= .05 {
			r.Causes = append(r.Causes, c)
			parts["entities"] -= t
		}
	}
	for part, t := range parts {
		kind, what := part, ""
		if name, ok := strings.CutPrefix(part, "plugin:"); ok {
			kind, what = KindPlugin, name
		}
		if part == idle || part == other || busy == 0 || t/busy < .05 {
			continue
		}
		r.Causes = append(r.Causes, inGame(kind, what, t))
	}
	slices.SortFunc(r.Causes, func(a, b Cause) int {
		return cmp.Or(cmp.Compare(b.Share, a.Share), strings.Compare(a.Kind, b.Kind), strings.Compare(a.What, b.What))
	})
	if len(r.Causes) > 6 {
		r.Causes = r.Causes[:6]
	}
	r.Causes = append(outside(p, a, r), r.Causes...)
	r.Clear = r.Verdict == OK || slices.ContainsFunc(r.Causes, func(c Cause) bool { return c.Major })
	return r
}

// outside finds causes that are not in the game's own work, the ones that
// make everything slow first.
func outside(p *spark.Profile, a Around, r *Report) []Cause {
	var out []Cause
	slow := r.Verdict != OK
	if a.Steal >= .05 {
		out = append(out, Cause{Kind: KindSteal, Major: slow || a.Steal >= .2, Count: percent(a.Steal)})
	}
	if p.CPUSystem >= .85 && p.CPUProcess < p.CPUSystem*.6 {
		out = append(out, Cause{Kind: KindHost, Major: slow, Count: percent(p.CPUSystem - p.CPUProcess)})
	}
	// Java fills its memory before it tidies up, so a full heap alone says
	// little. Tidying all the time does.
	if p.GCShare >= .05 || p.HeapMax > 0 && float64(p.HeapUsed) > .97*float64(p.HeapMax) {
		out = append(out, Cause{Kind: KindMemory, Major: slow || p.GCShare >= .1, Count: percent(p.GCShare)})
	}
	if a.Pregen {
		out = append(out, Cause{Kind: KindPregen, Major: slow})
	}
	// The mean of nobody is 0.
	if p.Players > 0 && (p.Ping.Median >= 150 || p.Ping.P95 >= 250) {
		out = append(out, Cause{Kind: KindPing, Major: true, Count: int64(math.Round(math.Max(p.Ping.Median, p.Ping.P95)))})
	}
	return out
}

func percent(f float64) int64 { return int64(math.Round(f * 100)) }

// split divides the server thread's time over the parts of the game.
func split(p *spark.Profile) (busy float64, parts map[string]float64) {
	parts = map[string]float64{}
	for i := range p.Threads {
		t := &p.Threads[i]
		if t.Name != "Server thread" {
			continue
		}
		var walk func(node int, part string)
		walk = func(node int, part string) {
			n := &t.Nodes[node]
			if own := classify(p, n); own != "" {
				part = own
			}
			self := n.Time
			for _, c := range n.Children {
				self -= t.Nodes[c].Time
				walk(c, part)
			}
			if self > 0 {
				parts[part] += self
			}
		}
		for _, r := range t.Roots {
			walk(r, other)
		}
	}
	for part, t := range parts {
		if part != idle {
			busy += t
		}
	}
	return busy, parts
}

func classify(p *spark.Profile, n *spark.Node) string {
	if src := p.Sources[n.Class]; src != "" && src != "minecraft" && src != "java" {
		return "plugin:" + src
	}
	class := n.Class[strings.LastIndexByte(n.Class, '.')+1:]
	// Code inside a class, such as Villager$1, belongs to the class.
	class, _, _ = strings.Cut(class, "$")
	if part := partOf[class+"."+n.Method]; part != "" {
		return part
	}
	return partOf[class+".*"]
}

// A crowd is at least this many of one kind within three by three chunks.
const crowdSize = 40

type crowd struct {
	What  string
	Count int64
	World string
	X, Z  int
}

func biggestCrowd(p *spark.Profile) *crowd {
	type place struct {
		world string
		x, z  int32
	}
	at := map[place]map[string]int64{}
	for _, c := range p.Chunks {
		at[place{c.World, c.X, c.Z}] = c.Entities
	}
	var best *crowd
	for _, c := range p.Chunks {
		for kind := range c.Entities {
			var n, sx, sz int64
			for dx := int32(-1); dx <= 1; dx++ {
				for dz := int32(-1); dz <= 1; dz++ {
					k := at[place{c.World, c.X + dx, c.Z + dz}][kind]
					n += k
					sx += k * (int64(c.X+dx)*16 + 8)
					sz += k * (int64(c.Z+dz)*16 + 8)
				}
			}
			if n < crowdSize || kind == "player" || best != nil && (n < best.Count || n == best.Count && kind >= best.What) {
				continue
			}
			best = &crowd{What: kind, Count: n, World: c.World, X: int(sx / n), Z: int(sz / n)}
		}
	}
	return best
}
