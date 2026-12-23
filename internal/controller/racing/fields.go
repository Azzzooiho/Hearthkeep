// SPDX-License-Identifier: AGPL-3.0-or-later

package racing

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Steps of the weekend builder.
const (
	StepTrack    = "track"
	StepCars     = "cars"
	StepSessions = "sessions"
	StepWeather  = "weather"
	StepRules    = "rules"
	StepGrid     = "grid"
)

// Kinds of fields.
const (
	KindInt    = "int"
	KindFloat  = "float"
	KindBool   = "bool"
	KindChoice = "choice"
	KindTime   = "time" // a time of day, "14:30"
)

// Field is one option of a race weekend. Values are texts: numbers as
// written, "true" or "false", "14:30".
type Field struct {
	Key      string
	Step     string
	Kind     string
	Min, Max float64
	Options  []string
	// Open: a choice whose file may hold other values, which stay possible.
	Open bool
	// Default is what the game does when its file does not say.
	Default string
	// More hides the field behind "More options".
	More bool

	file string // one of the game's files
	path string
	// off is written for 0, when the game has another value for "off".
	off string
	// scale turns the value into the file's unit (minutes to seconds).
	scale float64
	// invert: the file says "disable", the field says "allowed".
	invert bool
	// digits: the file has 0 and 1 instead of false and true.
	digits bool
}

// The files of a weekend, as paths in the server's folder.
const (
	acServer = "cfg/server_cfg.ini"
	acGrid   = "cfg/entry_list.ini"

	accEvent    = "server/cfg/event.json"
	accRules    = "server/cfg/eventRules.json"
	accAssists  = "server/cfg/assistRules.json"
	accSettings = "server/cfg/settings.json"
	accGrid     = "server/cfg/entrylist.json"
)

// Files are the files a weekend is written to.
func Files(game string) []string {
	if game == ACC {
		return []string{accEvent, accSettings, accRules, accAssists, accGrid}
	}
	return []string{acServer, acGrid}
}

// ResultDir is where the game puts its result files; empty when it writes
// none. AssettoServer has no such feature (checked in its source, v0.0.54).
func ResultDir(game string) string {
	switch game {
	case AC:
		return "results"
	case ACC:
		return "server/results"
	}
	return ""
}

// The options of Assetto Corsa. The keys and their meaning come from the
// structures of assetto-server-manager v1.7.9 (config_ini.go, MIT) and of
// AssettoServer (Configuration/Kunos/), which agree with each other.
var acFields = []Field{
	{Key: "practice_minutes", Step: StepSessions, Kind: KindInt, Max: 1440, path: "PRACTICE.TIME"},
	{Key: "qualify_minutes", Step: StepSessions, Kind: KindInt, Max: 1440, path: "QUALIFY.TIME"},
	{Key: "race_laps", Step: StepSessions, Kind: KindInt, Max: 1000, path: "RACE.LAPS"},
	{Key: "race_minutes", Step: StepSessions, Kind: KindInt, Max: 1440, path: "RACE.TIME"},
	{Key: "race_extra_lap", Step: StepSessions, Kind: KindBool, More: true, path: "SERVER.RACE_EXTRA_LAP"},
	{Key: "race_wait", Step: StepSessions, Kind: KindInt, Max: 600, Default: "60", More: true, path: "RACE.WAIT_TIME"},
	{Key: "race_over", Step: StepSessions, Kind: KindInt, Max: 3600, Default: "180", More: true, path: "SERVER.RACE_OVER_TIME"},
	{Key: "results_screen", Step: StepSessions, Kind: KindInt, Max: 600, Default: "60", More: true, path: "SERVER.RESULT_SCREEN_TIME"},
	{Key: "reversed_grid", Step: StepSessions, Kind: KindInt, Min: -1, Max: 200, More: true, path: "SERVER.REVERSED_GRID_RACE_POSITIONS"},
	{Key: "loop", Step: StepSessions, Kind: KindBool, Default: "true", More: true, path: "SERVER.LOOP_MODE"},

	// The game's own weather folders. Others come with Custom Shaders Patch.
	{Key: "weather", Step: StepWeather, Kind: KindChoice, Open: true, Default: "3_clear", path: "WEATHER_0.GRAPHICS",
		Options: []string{"3_clear", "4_mid_clear", "5_light_clouds", "6_mid_clouds", "7_heavy_clouds", "2_light_fog", "1_heavy_fog"}},
	{Key: "time", Step: StepWeather, Kind: KindTime, Min: 8 * 60, Max: 18 * 60, Default: "13:00", path: "SERVER.SUN_ANGLE"},
	{Key: "time_speed", Step: StepWeather, Kind: KindInt, Max: 60, Default: "1", More: true, path: "SERVER.TIME_OF_DAY_MULT"},
	{Key: "air_temp", Step: StepWeather, Kind: KindInt, Max: 45, Default: "20", path: "WEATHER_0.BASE_TEMPERATURE_AMBIENT"},
	{Key: "road_temp", Step: StepWeather, Kind: KindInt, Min: -20, Max: 40, Default: "7", More: true, path: "WEATHER_0.BASE_TEMPERATURE_ROAD"},
	{Key: "wind_min", Step: StepWeather, Kind: KindInt, Max: 40, More: true, path: "WEATHER_0.WIND_BASE_SPEED_MIN"},
	{Key: "wind_max", Step: StepWeather, Kind: KindInt, Max: 40, More: true, path: "WEATHER_0.WIND_BASE_SPEED_MAX"},
	{Key: "grip", Step: StepWeather, Kind: KindInt, Min: 80, Max: 100, Default: "95", More: true, path: "DYNAMIC_TRACK.SESSION_START"},

	{Key: "damage", Step: StepRules, Kind: KindInt, Max: 100, path: "SERVER.DAMAGE_MULTIPLIER"},
	{Key: "fuel_rate", Step: StepRules, Kind: KindInt, Max: 500, path: "SERVER.FUEL_RATE"},
	{Key: "tyre_wear", Step: StepRules, Kind: KindInt, Max: 500, path: "SERVER.TYRE_WEAR_RATE"},
	{Key: "tyres_out", Step: StepRules, Kind: KindInt, Min: -1, Max: 4, path: "SERVER.ALLOWED_TYRES_OUT"},
	{Key: "abs", Step: StepRules, Kind: KindChoice, Options: []string{"0", "1", "2"}, Default: "0", path: "SERVER.ABS_ALLOWED"},
	{Key: "traction_control", Step: StepRules, Kind: KindChoice, Options: []string{"0", "1", "2"}, Default: "0", path: "SERVER.TC_ALLOWED"},
	{Key: "stability", Step: StepRules, Kind: KindBool, path: "SERVER.STABILITY_ALLOWED"},
	{Key: "auto_clutch", Step: StepRules, Kind: KindBool, path: "SERVER.AUTOCLUTCH_ALLOWED"},
	{Key: "tyre_blankets", Step: StepRules, Kind: KindBool, path: "SERVER.TYRE_BLANKETS_ALLOWED"},
	{Key: "virtual_mirror", Step: StepRules, Kind: KindBool, More: true, path: "SERVER.FORCE_VIRTUAL_MIRROR"},
	{Key: "start_rule", Step: StepRules, Kind: KindChoice, Options: []string{"0", "1", "2"}, Default: "0", More: true, path: "SERVER.START_RULE"},
	{Key: "pit_start", Step: StepRules, Kind: KindInt, Max: 1440, More: true, path: "SERVER.RACE_PIT_WINDOW_START"},
	{Key: "pit_end", Step: StepRules, Kind: KindInt, Max: 1440, More: true, path: "SERVER.RACE_PIT_WINDOW_END"},
	{Key: "join_race", Step: StepRules, Kind: KindChoice, Options: []string{"0", "1", "2"}, Default: "0", More: true, path: "RACE.IS_OPEN"},

	{Key: "only_listed", Step: StepGrid, Kind: KindBool, path: "SERVER.LOCKED_ENTRY_LIST"},
}

// notAssettoServer are options its configuration does not have.
var notAssettoServer = []string{"only_listed"}

// The options of ACC. Keys, defaults and meaning: the server handbook, as
// kept by accweb v1.27.0 (config.go) and accd (config.c, README).
var accFields = []Field{
	{Key: "car_group", Step: StepCars, Kind: KindChoice, Options: []string{"FreeForAll", "GT3", "GT4", "GT2", "GTC", "TCX"}, Default: "FreeForAll", file: accSettings, path: "carGroup"},

	{Key: "practice_minutes", Step: StepSessions, Kind: KindInt, Max: 1440, file: accEvent, path: "sessions.sessionType=P.sessionDurationMinutes"},
	{Key: "qualify_minutes", Step: StepSessions, Kind: KindInt, Max: 1440, file: accEvent, path: "sessions.sessionType=Q.sessionDurationMinutes"},
	{Key: "race_minutes", Step: StepSessions, Kind: KindInt, Max: 1440, file: accEvent, path: "sessions.sessionType=R.sessionDurationMinutes"},
	{Key: "race_wait", Step: StepSessions, Kind: KindInt, Min: 30, Max: 600, Default: "80", More: true, file: accEvent, path: "preRaceWaitingTimeSeconds"},
	{Key: "race_over", Step: StepSessions, Kind: KindInt, Min: 1, Max: 3600, Default: "120", More: true, file: accEvent, path: "sessionOverTimeSeconds"},

	{Key: "air_temp", Step: StepWeather, Kind: KindInt, Min: 10, Max: 40, Default: "22", file: accEvent, path: "ambientTemp"},
	{Key: "clouds", Step: StepWeather, Kind: KindFloat, Max: 1, Default: "0.1", file: accEvent, path: "cloudLevel"},
	{Key: "rain", Step: StepWeather, Kind: KindFloat, Max: 1, file: accEvent, path: "rain"},
	{Key: "weather_changes", Step: StepWeather, Kind: KindInt, Max: 7, Default: "1", file: accEvent, path: "weatherRandomness"},
	{Key: "practice_hour", Step: StepWeather, Kind: KindInt, Max: 23, Default: "10", More: true, file: accEvent, path: "sessions.sessionType=P.hourOfDay"},
	{Key: "practice_speed", Step: StepWeather, Kind: KindInt, Max: 24, Default: "1", More: true, file: accEvent, path: "sessions.sessionType=P.timeMultiplier"},
	{Key: "qualify_hour", Step: StepWeather, Kind: KindInt, Max: 23, Default: "17", More: true, file: accEvent, path: "sessions.sessionType=Q.hourOfDay"},
	{Key: "qualify_speed", Step: StepWeather, Kind: KindInt, Max: 24, Default: "1", More: true, file: accEvent, path: "sessions.sessionType=Q.timeMultiplier"},
	{Key: "race_hour", Step: StepWeather, Kind: KindInt, Max: 23, Default: "16", file: accEvent, path: "sessions.sessionType=R.hourOfDay"},
	{Key: "race_speed", Step: StepWeather, Kind: KindInt, Max: 24, Default: "1", file: accEvent, path: "sessions.sessionType=R.timeMultiplier"},

	{Key: "pit_stops", Step: StepRules, Kind: KindInt, Max: 10, file: accRules, path: "mandatoryPitstopCount"},
	{Key: "pit_window", Step: StepRules, Kind: KindInt, Max: 1440, off: "-1", scale: 60, file: accRules, path: "pitWindowLengthSec"},
	{Key: "pit_refuel", Step: StepRules, Kind: KindBool, More: true, file: accRules, path: "isMandatoryPitstopRefuellingRequired"},
	{Key: "pit_tyres", Step: StepRules, Kind: KindBool, More: true, file: accRules, path: "isMandatoryPitstopTyreChangeRequired"},
	{Key: "pit_swap", Step: StepRules, Kind: KindBool, More: true, file: accRules, path: "isMandatoryPitstopSwapDriverRequired"},
	{Key: "refuelling", Step: StepRules, Kind: KindBool, Default: "true", file: accRules, path: "isRefuellingAllowedInRace"},
	{Key: "refuel_fixed", Step: StepRules, Kind: KindBool, More: true, file: accRules, path: "isRefuellingTimeFixed"},
	{Key: "max_drivers", Step: StepRules, Kind: KindInt, Min: 1, Max: 20, Default: "1", More: true, file: accRules, path: "maxDriversCount"},
	{Key: "stint_minutes", Step: StepRules, Kind: KindInt, Max: 1440, off: "-1", scale: 60, More: true, file: accRules, path: "driverStintTimeSec"},
	{Key: "driving_minutes", Step: StepRules, Kind: KindInt, Max: 1440, off: "-1", scale: 60, More: true, file: accRules, path: "maxTotalDrivingTime"},
	{Key: "tyre_sets", Step: StepRules, Kind: KindInt, Min: 1, Max: 50, Default: "50", More: true, file: accRules, path: "tyreSetCount"},
	{Key: "stability_max", Step: StepRules, Kind: KindInt, Max: 100, Default: "100", file: accAssists, path: "stabilityControlLevelMax"},
	{Key: "ideal_line", Step: StepRules, Kind: KindBool, Default: "true", invert: true, digits: true, file: accAssists, path: "disableIdealLine"},
	{Key: "auto_steer", Step: StepRules, Kind: KindBool, Default: "true", invert: true, digits: true, More: true, file: accAssists, path: "disableAutosteer"},
	{Key: "auto_gear", Step: StepRules, Kind: KindBool, Default: "true", invert: true, digits: true, More: true, file: accAssists, path: "disableAutoGear"},
	{Key: "auto_clutch", Step: StepRules, Kind: KindBool, Default: "true", invert: true, digits: true, More: true, file: accAssists, path: "disableAutoClutch"},
	{Key: "auto_pit_limiter", Step: StepRules, Kind: KindBool, Default: "true", invert: true, digits: true, More: true, file: accAssists, path: "disableAutoPitLimiter"},
	{Key: "auto_engine_start", Step: StepRules, Kind: KindBool, Default: "true", invert: true, digits: true, More: true, file: accAssists, path: "disableAutoEngineStart"},
	{Key: "auto_wiper", Step: StepRules, Kind: KindBool, Default: "true", invert: true, digits: true, More: true, file: accAssists, path: "disableAutoWiper"},
	{Key: "auto_lights", Step: StepRules, Kind: KindBool, Default: "true", invert: true, digits: true, More: true, file: accAssists, path: "disableAutoLights"},
	{Key: "race_locked", Step: StepRules, Kind: KindBool, Default: "true", digits: true, More: true, file: accSettings, path: "isRaceLocked"},
	{Key: "auto_dq", Step: StepRules, Kind: KindBool, digits: true, More: true, file: accSettings, path: "allowAutoDQ"},

	{Key: "car_slots", Step: StepGrid, Kind: KindInt, Min: 1, Max: 110, Default: "30", file: accSettings, path: "maxCarSlots"},
	{Key: "only_listed", Step: StepGrid, Kind: KindBool, digits: true, file: accGrid, path: "forceEntryList"},
}

func init() {
	fill := func(list []Field, file string, digits bool) {
		for i := range list {
			f := &list[i]
			f.digits = f.digits || digits
			if f.file == "" {
				f.file = file
			}
			if f.scale == 0 {
				f.scale = 1
			}
			if f.Default == "" {
				f.Default = "0"
				if f.Kind == KindBool {
					f.Default = "false"
				}
			}
		}
	}
	fill(acFields, acServer, true)
	fill(accFields, accEvent, false)
}

// Fields are the options a game has.
func Fields(game string) []Field {
	switch game {
	case ACC:
		return accFields
	case AssettoServer:
		return slices.DeleteFunc(slices.Clone(acFields), func(f Field) bool { return slices.Contains(notAssettoServer, f.Key) })
	}
	return acFields
}

var (
	openRe = regexp.MustCompile(`^[A-Za-z0-9_\-=. ]{1,200}$`)
	timeRe = regexp.MustCompile(`^([01][0-9]|2[0-3]):([0-5][0-9])$`)
)

// check says whether a value fits.
func (f *Field) check(v string) bool {
	switch f.Kind {
	case KindBool:
		return v == "true" || v == "false"
	case KindChoice:
		return slices.Contains(f.Options, v) || f.Open && openRe.MatchString(v)
	case KindTime:
		m, ok := minutes(v)
		return ok && float64(m) >= f.Min && float64(m) <= f.Max
	case KindInt:
		n, err := strconv.Atoi(v)
		return err == nil && float64(n) >= f.Min && float64(n) <= f.Max
	}
	n, err := strconv.ParseFloat(v, 64)
	return err == nil && !math.IsNaN(n) && n >= f.Min && n <= f.Max
}

func minutes(v string) (int, bool) {
	g := timeRe.FindStringSubmatch(v)
	if g == nil {
		return 0, false
	}
	h, _ := strconv.Atoi(g[1])
	m, _ := strconv.Atoi(g[2])
	return h*60 + m, true
}

// Assetto Corsa has the height of the sun instead of a time: 0 is 13:00,
// and an hour is 16 (AssettoServer's WeatherUtils).
const (
	sunNoon    = 13 * 60
	sunPerHour = 16.0
)

// toFile is a checked value as the game writes it.
func (f *Field) toFile(v string) string {
	switch f.Kind {
	case KindBool:
		on := (v == "true") != f.invert
		if f.digits {
			return digit(on)
		}
		return strconv.FormatBool(on)
	case KindTime:
		m, _ := minutes(v)
		return trim(float64(m-sunNoon) / 60 * sunPerHour)
	case KindInt:
		n, _ := strconv.Atoi(v)
		if n == 0 && f.off != "" {
			return f.off
		}
		return strconv.Itoa(n * int(f.scale))
	case KindFloat:
		n, _ := strconv.ParseFloat(v, 64)
		return trim(n)
	}
	return v
}

// fromFile is the other way around. A value that makes no sense is ok=false.
func (f *Field) fromFile(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if f.Kind == KindChoice {
		return raw, raw != ""
	}
	if f.Kind == KindBool {
		switch strings.ToLower(raw) {
		case "1", "true":
			return strconv.FormatBool(!f.invert), true
		case "0", "false":
			return strconv.FormatBool(f.invert), true
		}
		return "", false
	}
	if f.off != "" && raw == f.off {
		return "0", true
	}
	n, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
		return "", false
	}
	switch f.Kind {
	case KindTime:
		m := int(math.Round(n/sunPerHour*60)) + sunNoon
		m = min(max(m, 0), 24*60-1)
		return fmt.Sprintf("%02d:%02d", m/60, m%60), true
	case KindInt:
		n = math.Round(n / f.scale)
	}
	return trim(n), true
}

func trim(n float64) string { return strconv.FormatFloat(math.Round(n*1000)/1000, 'f', -1, 64) }

func digit(on bool) string {
	if on {
		return "1"
	}
	return "0"
}

// Presets are ready-made weekends: the length, the weather and the rules.
// Track, cars and drivers stay as they are.
func Presets(game string) map[string]map[string]string {
	if game == ACC {
		return map[string]map[string]string{
			"quick": {"practice_minutes": "5", "qualify_minutes": "5", "race_minutes": "15", "rain": "0", "clouds": "0.1", "weather_changes": "0",
				"pit_stops": "0", "pit_window": "0", "refuelling": "true", "race_speed": "1"},
			"sprint": {"practice_minutes": "10", "qualify_minutes": "10", "race_minutes": "30", "weather_changes": "1",
				"pit_stops": "0", "pit_window": "0", "refuelling": "true", "race_speed": "1"},
			"endurance": {"practice_minutes": "20", "qualify_minutes": "15", "race_minutes": "120", "weather_changes": "3",
				"pit_stops": "1", "pit_window": "0", "refuelling": "true", "race_speed": "4"},
		}
	}
	return map[string]map[string]string{
		"quick": {"practice_minutes": "5", "qualify_minutes": "5", "race_laps": "0", "race_minutes": "15", "damage": "30", "fuel_rate": "100", "tyre_wear": "100",
			"abs": "2", "traction_control": "2", "auto_clutch": "true", "tyre_blankets": "true", "pit_start": "0", "pit_end": "0", "time_speed": "1"},
		"sprint": {"practice_minutes": "10", "qualify_minutes": "10", "race_laps": "0", "race_minutes": "30", "damage": "70", "fuel_rate": "100", "tyre_wear": "100",
			"abs": "1", "traction_control": "1", "auto_clutch": "true", "tyre_blankets": "true", "pit_start": "0", "pit_end": "0", "time_speed": "1"},
		"endurance": {"practice_minutes": "20", "qualify_minutes": "15", "race_laps": "0", "race_minutes": "120", "damage": "100", "fuel_rate": "100", "tyre_wear": "100",
			"abs": "1", "traction_control": "1", "auto_clutch": "true", "tyre_blankets": "true", "pit_start": "30", "pit_end": "90", "time_speed": "4"},
	}
}
