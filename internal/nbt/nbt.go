// SPDX-License-Identifier: AGPL-3.0-or-later

// Package nbt reads Minecraft's level.dat files, enough to tell a world's
// name and version. Format: https://minecraft.wiki/w/NBT_format and
// https://minecraft.wiki/w/Bedrock_Edition_level_format.
package nbt

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
)

// ErrFormat is returned for a file that is not a level.dat.
var ErrFormat = errors.New("not a Minecraft level.dat file")

const (
	maxSize  = 64 << 20
	maxDepth = 64
	// maxList bounds the list items kept in memory; the rest are skipped.
	maxList = 1024
	// maxInts is the longest int array that is kept: positions and IDs.
	maxInts = 16
)

// World is what a level.dat says about its world.
type World struct {
	Name string
	// Version is the game version that last saved it ("1.21.4"), or "".
	Version string
}

// IsJava reports whether data is a Java Edition level.dat (compressed).
func IsJava(data []byte) bool { return len(data) > 2 && data[0] == 0x1f && data[1] == 0x8b }

// Level reads a level.dat of either edition.
func Level(data []byte) (World, error) {
	if IsJava(data) {
		zr, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			return World{}, fmt.Errorf("%w: %w", ErrFormat, err)
		}
		root, err := read(io.LimitReader(zr, maxSize), binary.BigEndian)
		if err != nil {
			return World{}, err
		}
		d, _ := root["Data"].(map[string]any)
		if d == nil {
			return World{}, ErrFormat
		}
		w := World{}
		w.Name, _ = d["LevelName"].(string)
		if v, _ := d["Version"].(map[string]any); v != nil {
			w.Version, _ = v["Name"].(string)
		}
		return w, nil
	}
	// Bedrock: an 8-byte header (format version, length), little endian.
	if len(data) < 8 || int64(binary.LittleEndian.Uint32(data[4:])) != int64(len(data)-8) {
		return World{}, ErrFormat
	}
	root, err := read(bytes.NewReader(data[8:]), binary.LittleEndian)
	if err != nil {
		return World{}, err
	}
	w := World{}
	w.Name, _ = root["LevelName"].(string)
	if l, _ := root["lastOpenedWithVersion"].([]any); len(l) >= 3 {
		var parts []string
		for _, p := range l[:min(4, len(l))] {
			n, ok := p.(int64)
			if !ok {
				return w, nil
			}
			parts = append(parts, strconv.FormatInt(n, 10))
		}
		w.Version = strings.Join(parts, ".")
	}
	return w, nil
}

type reader struct {
	r     *bufio.Reader
	order binary.ByteOrder
	err   error
}

func read(r io.Reader, order binary.ByteOrder) (map[string]any, error) {
	rd := &reader{r: bufio.NewReader(r), order: order}
	if t := rd.bytes(1); rd.err != nil || t[0] != 10 {
		return nil, ErrFormat
	}
	rd.str()
	v, _ := rd.value(10, 0).(map[string]any)
	if rd.err != nil {
		return nil, fmt.Errorf("%w: %w", ErrFormat, rd.err)
	}
	return v, nil
}

func (r *reader) bytes(n int) []byte {
	b := make([]byte, n)
	if r.err == nil {
		_, r.err = io.ReadFull(r.r, b)
	}
	return b
}

func (r *reader) skip(n int64) {
	if r.err == nil {
		_, r.err = io.CopyN(io.Discard, r.r, n)
	}
}

func (r *reader) str() string { return string(r.bytes(int(r.order.Uint16(r.bytes(2))))) }

func (r *reader) length() int64 {
	n := int32(r.order.Uint32(r.bytes(4))) //nolint:gosec // signed on disk
	if n < 0 {
		n = 0
	}
	return int64(n)
}

func (r *reader) value(kind byte, depth int) any {
	if r.err == nil && depth > maxDepth {
		r.err = errors.New("nested too deeply")
	}
	if r.err != nil {
		return nil
	}
	switch kind {
	case 1:
		return int8(r.bytes(1)[0]) //nolint:gosec // signed on disk; also how games store yes and no
	case 2:
		return int64(int16(r.order.Uint16(r.bytes(2)))) //nolint:gosec // signed on disk
	case 3:
		return int64(int32(r.order.Uint32(r.bytes(4)))) //nolint:gosec // signed on disk
	case 4:
		return int64(r.order.Uint64(r.bytes(8))) //nolint:gosec // signed on disk
	case 5:
		return float64(math.Float32frombits(r.order.Uint32(r.bytes(4))))
	case 6:
		return math.Float64frombits(r.order.Uint64(r.bytes(8)))
	case 7:
		r.skip(r.length())
	case 8:
		return r.str()
	case 9:
		item := r.bytes(1)[0]
		n := r.length()
		if item == 0 {
			return []any{}
		}
		var out []any
		for i := int64(0); i < n && r.err == nil; i++ {
			if v := r.value(item, depth+1); i < maxList {
				out = append(out, v)
			}
		}
		return out
	case 10:
		out := map[string]any{}
		for r.err == nil {
			t := r.bytes(1)[0]
			if t == 0 || r.err != nil {
				break
			}
			name := r.str()
			out[name] = r.value(t, depth+1)
		}
		return out
	case 11:
		n := r.length()
		if n > maxInts {
			r.skip(4 * n)
			return nil
		}
		out := []any{}
		for range n {
			out = append(out, int64(int32(r.order.Uint32(r.bytes(4))))) //nolint:gosec // signed on disk
		}
		return out
	case 12:
		r.skip(8 * r.length())
	default:
		r.err = fmt.Errorf("unknown tag %d", kind)
	}
	return nil
}
