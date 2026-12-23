// SPDX-License-Identifier: AGPL-3.0-or-later

package nbt

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"
)

// maxPlayer bounds an unpacked player file; real ones are far smaller.
const maxPlayer = 32 << 20

// places are the parts of a Java player file that only make sense in the
// world it comes from. https://minecraft.wiki/w/Player.dat_format, read
// 2026-12-23. WorldUUID… is how Paper remembers the world.
var places = map[string]bool{
	"Pos": true, "Motion": true, "Dimension": true, "FallDistance": true, "fall_distance": true, "OnGround": true, "PortalCooldown": true,
	"SpawnX": true, "SpawnY": true, "SpawnZ": true, "SpawnDimension": true, "SpawnForced": true, "SpawnAngle": true, "respawn": true,
	"LastDeathLocation": true, "RootVehicle": true, "enteredNetherPosition": true, "entered_nether_pos": true, "ender_pearls": true,
	"SleepingX": true, "SleepingY": true, "SleepingZ": true, "sleeping_pos": true, "raid_omen_position": true,
	"current_explosion_impact_pos": true, "current_impulse_context_reset_grace_time": true, "warden_spawn_tracker": true,
	"WorldUUIDLeast": true, "WorldUUIDMost": true,
}

// MovePlayer returns a Java player file with everything the player has, but
// without where they were. With at they start there; otherwise the game
// picks a place.
func MovePlayer(data []byte, at *[3]float64) ([]byte, error) {
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrFormat, err)
	}
	raw, err := io.ReadAll(io.LimitReader(zr, maxPlayer+1))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrFormat, err)
	}
	if len(raw) > maxPlayer {
		return nil, fmt.Errorf("%w: too large", ErrFormat)
	}
	c := &cursor{b: raw}
	if c.next(1) == nil || raw[0] != 10 {
		return nil, ErrFormat
	}
	c.name()
	var out bytes.Buffer
	out.Write(raw[:c.at])
	for c.err == nil {
		start := c.at
		kind := c.next(1)
		if kind == nil || kind[0] == 0 {
			break
		}
		name := c.name()
		c.value(kind[0], 0)
		if c.err == nil && !places[name] && !strings.HasPrefix(name, "ShoulderEntity") {
			out.Write(raw[start:c.at])
		}
	}
	if c.err != nil {
		return nil, fmt.Errorf("%w: %w", ErrFormat, c.err)
	}
	if at != nil {
		out.Write([]byte{9, 0, 3, 'P', 'o', 's', 6, 0, 0, 0, 3})
		for _, v := range at {
			out.Write(binary.BigEndian.AppendUint64(nil, math.Float64bits(v)))
		}
	}
	out.WriteByte(0)
	var packed bytes.Buffer
	zw := gzip.NewWriter(&packed)
	if _, err := zw.Write(out.Bytes()); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return packed.Bytes(), nil
}

// Spawn returns where new players start in a Java world, from its
// level.dat.
func Spawn(data []byte) (at [3]float64, ok bool) {
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return at, false
	}
	root, err := read(io.LimitReader(zr, maxSize), binary.BigEndian)
	if err != nil {
		return at, false
	}
	d, _ := root["Data"].(map[string]any)
	pos := []any{d["SpawnX"], d["SpawnY"], d["SpawnZ"]}
	if s, _ := d["spawn"].(map[string]any); s != nil { // since 1.21.9
		pos, _ = s["pos"].([]any)
	}
	if len(pos) != 3 {
		return at, false
	}
	for i, p := range pos {
		n, isInt := p.(int64)
		if !isInt {
			return at, false
		}
		at[i] = float64(n)
	}
	at[0] += 0.5
	at[2] += 0.5
	return at, true
}

// cursor walks over raw big-endian NBT.
type cursor struct {
	b   []byte
	at  int
	err error
}

func (c *cursor) next(n int) []byte {
	if c.err == nil && (n < 0 || n > len(c.b)-c.at) {
		c.err = io.ErrUnexpectedEOF
	}
	if c.err != nil {
		return nil
	}
	c.at += n
	return c.b[c.at-n : c.at]
}

func (c *cursor) name() string {
	n := c.next(2)
	if n == nil {
		return ""
	}
	return string(c.next(int(binary.BigEndian.Uint16(n))))
}

func (c *cursor) length() int {
	n := c.next(4)
	if n == nil {
		return 0
	}
	return max(0, int(int32(binary.BigEndian.Uint32(n)))) //nolint:gosec // signed on disk
}

// sizes of the kinds that have a fixed one.
var sizes = map[byte]int{1: 1, 2: 2, 3: 4, 4: 8, 5: 4, 6: 8}

func (c *cursor) value(kind byte, depth int) {
	if c.err == nil && depth > maxDepth {
		c.err = errors.New("nested too deeply")
	}
	if c.err != nil {
		return
	}
	switch kind {
	case 1, 2, 3, 4, 5, 6:
		c.next(sizes[kind])
	case 7:
		c.next(c.length())
	case 8:
		c.name()
	case 9:
		k := c.next(1)
		n := c.length()
		if c.err != nil || k[0] == 0 {
			return
		}
		for i := 0; i < n && c.err == nil; i++ {
			c.value(k[0], depth+1)
		}
	case 10:
		for c.err == nil {
			k := c.next(1)
			if k == nil || k[0] == 0 {
				return
			}
			c.name()
			c.value(k[0], depth+1)
		}
	case 11:
		c.next(4 * c.length())
	case 12:
		c.next(8 * c.length())
	default:
		c.err = fmt.Errorf("unknown tag %d", kind)
	}
}
