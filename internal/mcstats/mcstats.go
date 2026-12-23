// SPDX-License-Identifier: AGPL-3.0-or-later

// Package mcstats reads what Minecraft Java counts about its players: the
// files in a world's stats and advancements folders, and the deaths in the
// console.
package mcstats

import (
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"
)

// What is counted. Times are in ticks (20 per second), distances in
// centimetres and damage in tenths of a health point, as in the game.
const (
	PlayTime     = "play"
	Deaths       = "deaths"
	MobKills     = "mobs"
	PlayerKills  = "players"
	Mined        = "mined"
	Distance     = "distance"
	Swum         = "swum"
	Flown        = "flown"
	Jumps        = "jumps"
	Fish         = "fish"
	DamageTaken  = "damage"
	Sleeps       = "sleeps"
	Cake         = "cake"
	Trades       = "trades"
	Bred         = "bred"
	Advancements = "advancements"

	// BlockPrefix and MobPrefix start the counts of the blocks a player
	// mined and the mobs they killed most.
	BlockPrefix = "block:"
	MobPrefix   = "mob:"
	// top is how many of each are kept.
	top = 5
)

// custom maps the game's own names to ours. Names from before 1.13 are
// looked up in old.
var custom = map[string]string{
	"play_time":            PlayTime,
	"play_one_minute":      PlayTime, // before 1.17; it always counted ticks
	"deaths":               Deaths,
	"mob_kills":            MobKills,
	"player_kills":         PlayerKills,
	"swim_one_cm":          Swum,
	"aviate_one_cm":        Flown,
	"jump":                 Jumps,
	"fish_caught":          Fish,
	"damage_taken":         DamageTaken,
	"sleep_in_bed":         Sleeps,
	"eat_cake_slice":       Cake,
	"traded_with_villager": Trades,
	"animals_bred":         Bred,
}

var old = map[string]string{
	"playOneMinute": PlayTime, "deaths": Deaths, "mobKills": MobKills, "playerKills": PlayerKills,
	"swimOneCm": Swum, "aviateOneCm": Flown, "jump": Jumps, "fishCaught": Fish, "damageTaken": DamageTaken,
	"sleepInBed": Sleeps, "cakeSlicesEaten": Cake, "tradedWithVillager": Trades, "animalsBred": Bred,
}

// Counts reads a file from the stats folder.
func Counts(data []byte) (map[string]int64, error) {
	var top1 map[string]json.RawMessage
	if err := json.Unmarshal(data, &top1); err != nil {
		return nil, err
	}
	raw, ok := top1["stats"]
	if !ok {
		return oldCounts(top1)
	}
	var stats map[string]map[string]int64
	if err := json.Unmarshal(raw, &stats); err != nil {
		return nil, err
	}
	out := map[string]int64{}
	for k, n := range stats["minecraft:custom"] {
		k = strings.TrimPrefix(k, "minecraft:")
		if ours := custom[k]; ours != "" {
			out[ours] += n
		}
		// Falling is not travelling.
		if strings.HasSuffix(k, "_one_cm") && k != "fall_one_cm" {
			out[Distance] += n
		}
	}
	for _, n := range stats["minecraft:mined"] {
		out[Mined] += n
	}
	most(out, BlockPrefix, stats["minecraft:mined"])
	most(out, MobPrefix, stats["minecraft:killed"])
	return out, nil
}

// oldCounts reads the flat files of Minecraft 1.12 and older.
func oldCounts(in map[string]json.RawMessage) (map[string]int64, error) {
	out := map[string]int64{}
	known := len(in) == 0
	blocks, mobs := map[string]int64{}, map[string]int64{}
	for k, raw := range in {
		k, ok := strings.CutPrefix(k, "stat.")
		if !ok {
			continue // achievements of 1.11 and older
		}
		known = true
		var n int64
		if json.Unmarshal(raw, &n) != nil {
			continue
		}
		if ours := old[k]; ours != "" {
			out[ours] += n
		}
		if strings.HasSuffix(k, "OneCm") && k != "fallOneCm" {
			out[Distance] += n
		}
		if b, ok := strings.CutPrefix(k, "mineBlock."); ok {
			out[Mined] += n
			blocks[strings.Replace(b, ".", ":", 1)] = n
		}
		if e, ok := strings.CutPrefix(k, "killEntity."); ok {
			mobs["minecraft:"+strings.ToLower(e)] = n
		}
	}
	if !known {
		return nil, errors.New("not a statistics file")
	}
	most(out, BlockPrefix, blocks)
	most(out, MobPrefix, mobs)
	return out, nil
}

func most(out map[string]int64, prefix string, in map[string]int64) {
	keys := make([]string, 0, len(in))
	for k, n := range in {
		if n > 0 && len(k) <= 100 {
			keys = append(keys, k)
		}
	}
	slices.SortFunc(keys, func(a, b string) int {
		if in[a] != in[b] {
			if in[a] > in[b] {
				return -1
			}
			return 1
		}
		return strings.Compare(a, b)
	})
	for _, k := range keys[:min(len(keys), top)] {
		out[prefix+k] = in[k]
	}
}

// Things worth remembering when they happen for the first time.
const (
	FirstDiamond = "diamond"
	FirstNether  = "nether"
	FirstEnd     = "end"
	FirstDragon  = "dragon"
	FirstWither  = "wither"
	FirstElytra  = "elytra"
)

// notable maps advancements to those things.
var notable = map[string]string{
	"minecraft:story/mine_diamond":     FirstDiamond,
	"minecraft:story/enter_the_nether": FirstNether,
	"minecraft:story/enter_the_end":    FirstEnd,
	"minecraft:end/kill_dragon":        FirstDragon,
	"minecraft:end/elytra":             FirstElytra,
}

// Firsts reads a file from the advancements folder: how many are done, and
// when (Unix seconds) the notable ones were.
func Firsts(data []byte) (done int64, firsts map[string]int64, err error) {
	var file map[string]json.RawMessage
	if err := json.Unmarshal(data, &file); err != nil {
		return 0, nil, err
	}
	firsts = map[string]int64{}
	note := func(what, when string) {
		t, err := time.Parse("2006-01-02 15:04:05 -0700", when)
		if err == nil && (firsts[what] == 0 || t.Unix() < firsts[what]) {
			firsts[what] = t.Unix()
		}
	}
	for id, raw := range file {
		var a struct {
			Criteria map[string]string `json:"criteria"`
			Done     bool              `json:"done"`
		}
		if json.Unmarshal(raw, &a) != nil { // "DataVersion" is a number
			continue
		}
		// Every mob killed is dated in "Monsters Hunted", done or not.
		if id == "minecraft:adventure/kill_all_mobs" {
			if when := a.Criteria["minecraft:wither"]; when != "" {
				note(FirstWither, when)
			}
		}
		if !a.Done || strings.Contains(id, ":recipes/") {
			continue
		}
		done++
		if what := notable[id]; what != "" {
			for _, when := range a.Criteria {
				note(what, when)
			}
		}
	}
	return done, firsts, nil
}

// Causes of death that have a board of their own.
const (
	DiedFalling  = "fall"
	DiedLava     = "lava"
	DiedDrowning = "drown"
	DiedCreeper  = "creeper"
	DiedVoid     = "void"
)

// deaths are the beginnings of the game's messages, from its language file.
// The console is always in English.
var deaths = []struct{ text, cause string }{
	{"fell out of the world", DiedVoid},
	{"didn't want to live in the same world as", DiedVoid},
	{"hit the ground too hard", DiedFalling},
	{"fell from a high place", DiedFalling},
	{"fell off ", DiedFalling},
	{"fell while climbing", DiedFalling},
	{"was doomed to fall", DiedFalling},
	{"fell too far and was finished", DiedFalling},
	{"tried to swim in lava", DiedLava},
	{"drowned", DiedDrowning},
	{"was blown up by Creeper", DiedCreeper},
}

// logLine is a message of the server itself: chat starts with "<name>",
// "[name]" or "* name", so nobody can fake a death by typing one.
var logLine = regexp.MustCompile(`^\[[^\]]*\](?: \[[^\]]*\])*: (\.?[A-Za-z0-9_]{1,16}) (.+)$`)

// Death reads who died of what from a console line. Most lines are not
// about that and give an empty name.
func Death(line string) (name, cause string) {
	g := logLine.FindStringSubmatch(line)
	if g == nil {
		return "", ""
	}
	for _, d := range deaths {
		if strings.HasPrefix(g[2], d.text) {
			return g[1], d.cause
		}
	}
	return "", ""
}
