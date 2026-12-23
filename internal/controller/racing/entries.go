// SPDX-License-Identifier: AGPL-3.0-or-later

package racing

import (
	"slices"
	"strconv"
	"strings"

	"github.com/azzzooiho/hearthkeep/internal/configfmt/ini"
)

// Entry is one car on a grid: a [CAR_n] of entry_list.ini, or an entry of
// ACC's entrylist.json.
type Entry struct {
	Model         string
	Skin          string
	DriverName    string
	Team          string
	GUID          string
	Ballast       int
	Restrictor    int
	SpectatorMode bool
	// Number is the race number (ACC only).
	Number int
	// Extra keeps other keys (e.g. AssettoServer's AI) as they are.
	Extra map[string]string
}

var knownEntryKey = map[string]bool{"MODEL": true, "SKIN": true, "DRIVERNAME": true, "TEAM": true, "GUID": true, "BALLAST": true, "RESTRICTOR": true, "SPECTATOR_MODE": true}

// KnownEntryKey says whether a key of a [CAR_n] section has a field of its own.
func KnownEntryKey(k string) bool { return knownEntryKey[strings.ToUpper(k)] }

// ParseEntries reads the [CAR_n] sections in number order.
func ParseEntries(data []byte) []Entry {
	f := ini.Parse(data)
	type numbered struct {
		n int
		e Entry
	}
	var cars []numbered
	for _, sec := range f.Sections() {
		up := strings.ToUpper(sec)
		if !strings.HasPrefix(up, "CAR_") {
			continue
		}
		n, err := strconv.Atoi(up[4:])
		if err != nil {
			continue
		}
		e := Entry{Extra: map[string]string{}}
		for _, kv := range f.Entries(sec) {
			v := strings.TrimSpace(kv.Value)
			switch strings.ToUpper(kv.Key) {
			case "MODEL":
				e.Model = v
			case "SKIN":
				e.Skin = v
			case "DRIVERNAME":
				e.DriverName = v
			case "TEAM":
				e.Team = v
			case "GUID":
				e.GUID = v
			case "BALLAST":
				e.Ballast, _ = strconv.Atoi(v)
			case "RESTRICTOR":
				e.Restrictor, _ = strconv.Atoi(v)
			case "SPECTATOR_MODE":
				e.SpectatorMode = v == "1"
			default:
				e.Extra[strings.ToUpper(kv.Key)] = v
			}
		}
		cars = append(cars, numbered{n, e})
	}
	slices.SortStableFunc(cars, func(a, b numbered) int { return a.n - b.n })
	out := make([]Entry, len(cars))
	for i, c := range cars {
		out[i] = c.e
	}
	return out
}

// RenderEntries writes entries as [CAR_0]…[CAR_n], keeping whatever else
// the file holds.
func RenderEntries(current []byte, entries []Entry) []byte {
	f := ini.Parse(current)
	for _, sec := range f.Sections() {
		if strings.HasPrefix(strings.ToUpper(sec), "CAR_") {
			f.DeleteSection(sec)
		}
	}
	for i, e := range entries {
		kv := []ini.Entry{{Key: "MODEL", Value: e.Model}, {Key: "SKIN", Value: e.Skin}, {Key: "SPECTATOR_MODE", Value: boolDigit(e.SpectatorMode)},
			{Key: "DRIVERNAME", Value: e.DriverName}, {Key: "TEAM", Value: e.Team}, {Key: "GUID", Value: e.GUID},
			{Key: "BALLAST", Value: strconv.Itoa(e.Ballast)}, {Key: "RESTRICTOR", Value: strconv.Itoa(e.Restrictor)}}
		keys := make([]string, 0, len(e.Extra))
		for k := range e.Extra {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			kv = append(kv, ini.Entry{Key: k, Value: e.Extra[k]})
		}
		f.AppendSection("CAR_"+strconv.Itoa(i), kv)
	}
	return f.Bytes()
}

func boolDigit(b bool) string {
	if b {
		return "1"
	}
	return "0"
}
