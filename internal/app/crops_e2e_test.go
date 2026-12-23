// SPDX-License-Identifier: AGPL-3.0-or-later

//go:build integration

package app

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// cropPlot is a field from docs/crop-growth.md on a real server.
type cropPlot struct {
	name    string
	minutes int
	// ground and plants build it, with X and Z for its first corner.
	ground, plants []string
	// block is what is counted, by its age or, for tall plants, by height.
	block  string
	ages   int
	tall   bool
	plantN int
	// average and full are the document's numbers.
	average, full float64
}

const cropY = 200 // in the open sky

func rows(block string, step int) (out []string) {
	for z := 0; z < 32; z += step {
		out = append(out, fmt.Sprintf("fill 0 1 %d 31 1 %d %s", z, z, block))
	}
	return out
}

func cropPlots() []cropPlot {
	wet := []string{"fill -1 0 -1 32 0 32 farmland[moisture=7]"}
	every := func(step int, block string) (out []string) {
		for z := 0; z < 32; z += step {
			for x := 0; x < 32; x += step {
				out = append(out, fmt.Sprintf("setblock %d 1 %d %s", x, z, block))
			}
		}
		return out
	}
	var logs, cocoa, water []string
	for x := 0; x < 32; x += 2 {
		logs = append(logs, fmt.Sprintf("fill %d 1 0 %d 1 31 jungle_log", x, x))
		cocoa = append(cocoa, fmt.Sprintf("fill %d 1 0 %d 1 31 cocoa[facing=west]", x+1, x+1))
	}
	var cane []string
	for z := 0; z < 32; z++ {
		if z%3 == 1 {
			water = append(water, fmt.Sprintf("fill 0 0 %d 31 0 %d water", z, z))
		} else {
			cane = append(cane, fmt.Sprintf("fill 0 1 %d 31 1 %d sugar_cane", z, z))
		}
	}
	return []cropPlot{
		{name: "wheat", minutes: 20, ground: wet, plants: rows("wheat", 2), block: "wheat", ages: 7, plantN: 512, average: 5.34, full: 0.371},
		{name: "carrots", minutes: 20, ground: wet, plants: rows("carrots", 1), block: "carrots", ages: 7, plantN: 1024, average: 2.91, full: 0.030},
		{name: "potatoes", minutes: 20, ground: []string{"fill -1 0 -1 32 0 32 farmland"}, plants: rows("potatoes", 2), block: "potatoes", ages: 7, plantN: 512, average: 2.51, full: 0.014},
		{name: "beetroot", minutes: 15, ground: wet, plants: rows("beetroots", 2), block: "beetroots", ages: 3, plantN: 512, average: 2.30, full: 0.561},
		{name: "nether wart", minutes: 30, ground: []string{"fill -1 0 -1 32 0 32 soul_sand"}, plants: rows("nether_wart", 1), block: "nether_wart", ages: 3, plantN: 1024, average: 2.16, full: 0.491},
		{name: "cocoa", minutes: 10, ground: append([]string{"fill -1 0 -1 32 0 32 stone"}, logs...), plants: cocoa, block: "cocoa", ages: 2, plantN: 512, average: 1.35, full: 0.524},
		{name: "sweet berries", minutes: 15, ground: []string{"fill -1 0 -1 32 0 32 grass_block"}, plants: rows("sweet_berry_bush", 1), block: "sweet_berry_bush", ages: 3, plantN: 1024, average: 2.16, full: 0.491},
		{name: "sugar cane", minutes: 30, ground: append([]string{"fill -1 -1 -1 32 -1 32 stone", "fill -1 0 -1 32 0 32 stone", "fill 0 0 0 31 0 31 sand"}, water...), plants: cane, block: "sugar_cane", tall: true, plantN: 21 * 32, average: 1.15, full: 0.158},
		{name: "cactus", minutes: 20, ground: []string{"fill -1 -1 -1 32 -1 32 stone", "fill -1 0 -1 32 0 32 sand"}, plants: every(2, "cactus"), block: "cactus", tall: true, plantN: 256, average: 0.611, full: 0.001},
		// 7 stages, then the fruit: a stem with fruit is another block.
		{name: "melon stems", minutes: 40, ground: wet, plants: every(3, "melon_stem"), block: "melon_stem", ages: 7, plantN: 121, average: 6.91, full: 0.897},
	}
}

// TestCropGrowth lets the fields of docs/crop-growth.md sleep on real Paper
// servers and compares what grew with the numbers there.
func TestCropGrowth(t *testing.T) {
	p := newE2EPanel(t, "HEARTHKEEP_E2E_CROPS")
	newest, _ := e2eVersions(t, p, "paper", 1)
	for _, version := range []string{"1.21.5", "1.21.11", newest} {
		t.Run(version, func(t *testing.T) {
			p.t = t
			base := e2eServer(t, p, "paper", version)
			sendE2E(t, p, base+"/files/upload?path=cache/mojang_"+version+".jar", mojangJar(t, version))
			crops := map[string]any{"enabled": true, "maxHours": 24, "percent": 100, "off": []string{}}
			if got := p.mustDo(200, "PUT", base+"/crops", crops); got["enabled"] != true {
				t.Fatalf("turned on: %v", got)
			}
			power := func(action, state string) {
				t.Helper()
				p.mustDo(202, "POST", base+"/actions/"+action, nil)
				waitFor(t, p, base, action, 6*time.Minute, func(b map[string]any) bool { return b["state"] == state })
			}
			mark := 0
			// ask sends commands and returns what the server says to them.
			ask := func(commands ...string) string {
				t.Helper()
				mark++
				// Not "say": chat has its own queue and overtakes commands.
				from, to := fmt.Sprintf("mark:from%d ", mark), fmt.Sprintf("mark:to%d ", mark)
				for _, c := range append(append([]string{"data get storage " + from}, commands...), "data get storage "+to) {
					p.mustDo(204, "POST", base+"/command", map[string]any{"line": strings.TrimSpace(c)})
				}
				for end := time.Now().Add(4 * time.Minute); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
					log := p.mustDo(200, "GET", base+"/files/text?path=logs/latest.log", nil)["content"].(string)
					if _, after, ok := strings.Cut(log, from); ok {
						if answer, _, ok := strings.Cut(after, to); ok {
							return answer
						}
					}
				}
				t.Fatalf("no answer to %v", commands)
				return ""
			}
			filled := regexp.MustCompile(`filled (\d+) block`)
			count := func(commands ...string) (n []int) {
				t.Helper()
				for _, line := range strings.Split(ask(commands...), "\n") {
					if m := filled.FindStringSubmatch(line); m != nil {
						v, _ := strconv.Atoi(m[1])
						n = append(n, v)
					} else if strings.Contains(line, "No blocks were filled") {
						n = append(n, 0)
					}
				}
				if len(n) != len(commands) {
					t.Fatalf("%d answers to %v", len(n), commands)
				}
				return n
			}
			speed := func(n int) string {
				if version == "1.21.5" {
					return fmt.Sprintf("gamerule randomTickSpeed %d", n)
				}
				return fmt.Sprintf("gamerule random_tick_speed %d", n)
			}
			status := regexp.MustCompile(`(\d+) fields loaded, (\d+) catching up`)
			waitFields := func(what string, ok func(loaded, busy int) bool) {
				t.Helper()
				last := ""
				for end := time.Now().Add(2 * time.Minute); time.Now().Before(end); time.Sleep(500 * time.Millisecond) {
					last = ask("hearthkeepcrops status")
					m := status.FindStringSubmatch(last)
					if m == nil {
						t.Fatalf("status: %s", last)
					}
					a, _ := strconv.Atoi(m[1])
					b, _ := strconv.Atoi(m[2])
					if ok(a, b) {
						return
					}
				}
				t.Fatalf("%s: %s", what, last)
			}

			power("start", "running")
			plots := cropPlots()
			// at moves a command written for a corner at 0 0 0 to a plot.
			at := func(i int, c string) string {
				f := strings.Fields(c)
				for j := 1; j+2 < len(f) && j <= 4; j += 3 {
					var v [3]int
					ok := true
					for k := range v {
						n, err := strconv.Atoi(f[j+k])
						ok = ok && err == nil
						v[k] = n
					}
					if !ok {
						break
					}
					f[j], f[j+1], f[j+2] = strconv.Itoa(v[0]+16+48*i), strconv.Itoa(v[1]+cropY), strconv.Itoa(v[2]+16)
				}
				return strings.Join(f, " ")
			}
			build := func() {
				t.Helper()
				for i, pl := range plots {
					cmds := []string{at(i, "fill -1 1 -1 32 6 32 air")}
					for _, c := range append(append([]string{}, pl.ground...), pl.plants...) {
						cmds = append(cmds, at(i, c))
					}
					ask(cmds...)
				}
				ask("kill @e[type=item]")
			}
			ask(speed(0), "forceload add 0 0 511 63")
			build()
			// The plugin notices a field when something grows in it.
			ask(speed(3000))
			waitFields("noticing the fields", func(loaded, _ int) bool { return loaded >= 4*len(plots) })
			ask(speed(0))
			build()
			ask(speed(3))
			power("stop", "stopped")

			// Nobody is there for a while: the time is moved back in the
			// saved world, where the plugin keeps it.
			region := filepath.Join(p.app.Cfg.InstancesDir(), strings.TrimPrefix(base, "/api/v1/instances/"), "world", "region", "r.0.0.mca")
			if !strings.HasPrefix(version, "1.") {
				region = filepath.Join(filepath.Dir(filepath.Dir(region)), "dimensions", "minecraft", "overworld", "region", "r.0.0.mca")
			}
			for i, pl := range plots {
				for c := range 4 {
					sleepLonger(t, region, 1+3*i+c%2, 1+c/2, time.Duration(pl.minutes)*time.Minute)
				}
			}
			power("start", "running")
			waitFields("catching up", func(loaded, busy int) bool { return loaded >= 4*len(plots) && busy == 0 })
			ask(speed(0))

			// swap counts the plants of one age without changing them.
			swap := func(i int, block string) []string {
				return []string{
					at(i, "fill 0 1 0 31 1 31 structure_void replace "+block),
					at(i, "fill 0 1 0 31 1 31 "+block+" replace structure_void"),
				}
			}
			average := func(i int) (avg, full float64) {
				t.Helper()
				pl := plots[i]
				if pl.tall {
					n := count(at(i, "fill 0 2 0 31 2 31 structure_void replace "+pl.block), at(i, "fill 0 3 0 31 3 31 structure_void replace "+pl.block))
					return float64(n[0]+n[1]) / float64(pl.plantN), float64(n[1]) / float64(pl.plantN)
				}
				var cmds []string
				for a := 0; a <= pl.ages; a++ {
					cmds = append(cmds, swap(i, fmt.Sprintf("%s[age=%d%s]", pl.block, a, map[bool]string{true: ",facing=west"}[pl.block == "cocoa"]))...)
				}
				all, sum, last := 0, 0, 0
				for a, n := range count(cmds...) {
					if a%2 == 0 {
						all, sum, last = all+n, sum+n*(a/2), n
					}
				}
				if pl.name == "melon stems" {
					// The others have their fruit.
					last = pl.plantN - all
					sum += last * pl.ages
				} else if all != pl.plantN {
					t.Errorf("%s: %d plants of %d", pl.name, all, pl.plantN)
				}
				return float64(sum) / float64(pl.plantN), float64(last) / float64(pl.plantN)
			}
			for i, pl := range plots {
				avg, full := average(i)
				t.Logf("%-14s grew %.2f (%.2f), done %.1f %% (%.1f %%)", pl.name, avg, pl.average, 100*full, 100*pl.full)
				// Four standard deviations, and a little for the seconds the
				// server ran.
				spread := 4*2/math.Sqrt(float64(pl.plantN)) + 0.05
				if pl.tall {
					spread = 4*0.6/math.Sqrt(float64(pl.plantN)) + 0.03
				}
				if math.Abs(avg-pl.average) > spread || math.Abs(full-pl.full) > 4*0.5/math.Sqrt(float64(pl.plantN))+0.02 {
					t.Errorf("%s does not match the document", pl.name)
				}
			}

			// A crash gives nothing twice.
			before, _ := average(1)
			ask(speed(3), "save-all flush")
			time.Sleep(2 * time.Second)
			power("kill", "stopped")
			power("start", "running")
			waitFields("starting after a crash", func(loaded, busy int) bool { return loaded >= 4 && busy == 0 })
			ask(speed(0))
			if after, _ := average(1); after < before-0.02 || after > before+0.25 {
				t.Errorf("the carrots went from %.2f to %.2f with a crash", before, after)
			}
			power("stop", "stopped")
		})
	}
}

// sleepLonger moves a field's time back in a region file.
func sleepLonger(t *testing.T, file string, cx, cz int, d time.Duration) {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	head := b[4*(cx+32*cz):][:4]
	at := (int(head[0])<<16 | int(head[1])<<8 | int(head[2])) * 4096
	if at == 0 || b[at+4] != 2 {
		t.Fatalf("chunk %d %d is not saved as expected", cx, cz)
	}
	size := int(binary.BigEndian.Uint32(b[at:]))
	zr, err := zlib.NewReader(bytes.NewReader(b[at+5 : at+4+size]))
	if err != nil {
		t.Fatal(err)
	}
	nbt, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	const name = "hearthkeepcrops:account"
	i := bytes.Index(nbt, []byte(name))
	if i < 0 {
		t.Fatalf("chunk %d %d has no saved time", cx, cz)
	}
	v := nbt[i+len(name)+4:][:8]
	until := time.UnixMilli(int64(binary.BigEndian.Uint64(v)))
	if ago := time.Since(until); ago < 0 || ago > 5*time.Minute {
		t.Fatalf("chunk %d %d was settled %v ago", cx, cz, ago)
	}
	binary.BigEndian.PutUint64(v, uint64(until.Add(-d).UnixMilli()))
	var out bytes.Buffer
	zw := zlib.NewWriter(&out)
	_, _ = zw.Write(nbt)
	_ = zw.Close()
	// At the end of the file there is always room.
	for len(b)%4096 != 0 {
		b = append(b, 0)
	}
	head = b[4*(cx+32*cz):][:4]
	sector, sectors := len(b)/4096, (out.Len()+5+4095)/4096
	head[0], head[1], head[2], head[3] = byte(sector>>16), byte(sector>>8), byte(sector), byte(sectors)
	b = binary.BigEndian.AppendUint32(b, uint32(out.Len()+1))
	b = append(append(b, 2), out.Bytes()...)
	b = append(b, make([]byte, (4096-len(b)%4096)%4096)...)
	if err := os.WriteFile(file, b, 0o600); err != nil {
		t.Fatal(err)
	}
}
