// SPDX-License-Identifier: AGPL-3.0-or-later

package nbt

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// GameRules reads the game rules from a file of a Java Edition world.
// Servers keep them in different places (checked on real servers):
//   - up to 1.21.10: level.dat, Data.GameRules, all values as text
//   - 1.21.11: level.dat, Data.game_rules, names with "minecraft:"
//   - since 26.1: data/minecraft/game_rules.dat, data
//
// Values are bool or int64. The map is nil when the file has no rules.
func GameRules(data []byte) (map[string]any, error) {
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrFormat, err)
	}
	root, err := read(io.LimitReader(zr, maxSize), binary.BigEndian)
	if err != nil {
		return nil, err
	}
	d, _ := root["Data"].(map[string]any)
	raw, _ := root["data"].(map[string]any)
	if raw == nil {
		raw, _ = d["game_rules"].(map[string]any)
	}
	if raw == nil {
		raw, _ = d["GameRules"].(map[string]any)
	}
	if raw == nil {
		return nil, nil //nolint:nilnil // no rules is an answer
	}
	out := make(map[string]any, len(raw))
	for k, v := range raw {
		k = strings.TrimPrefix(k, "minecraft:")
		switch v := v.(type) {
		case int8:
			out[k] = v != 0
		case int64:
			out[k] = v
		case string:
			if b, err := strconv.ParseBool(v); err == nil && (v == "true" || v == "false") {
				out[k] = b
			} else if n, err := strconv.ParseInt(v, 10, 64); err == nil {
				out[k] = n
			}
		}
	}
	return out, nil
}
