// SPDX-License-Identifier: AGPL-3.0-or-later

// Package yamlkv edits the top-level scalar keys of a YAML file line by
// line, such as AssettoServer's extra_cfg.yml, so comments, order, nested
// blocks and formatting stay exactly as they are. SetPath and GetPath reach
// keys inside blocks, such as "settings.connection-throttle" in bukkit.yml.
package yamlkv

import (
	"bytes"
	"regexp"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// File is a YAML document seen as lines.
type File struct {
	lines           []string
	trailingNewline bool
}

// topKey matches "Key: value" at column 0, with an optional comment.
var topKey = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_.-]*):(?:\s+(.*))?$`)

// Parse reads a YAML file. It never fails.
func Parse(data []byte) *File {
	s := strings.ReplaceAll(string(data), "\r\n", "\n")
	f := &File{trailingNewline: s == "" || strings.HasSuffix(s, "\n")}
	if s == "" {
		return f
	}
	f.lines = strings.Split(s, "\n")
	if f.trailingNewline {
		f.lines = f.lines[:len(f.lines)-1]
	}
	return f
}

// Bytes renders the file.
func (f *File) Bytes() []byte {
	var b bytes.Buffer
	for i, l := range f.lines {
		b.WriteString(l)
		if i < len(f.lines)-1 || f.trailingNewline {
			b.WriteByte('\n')
		}
	}
	return b.Bytes()
}

func (f *File) find(key string) (int, string) {
	for i, l := range f.lines {
		if m := topKey.FindStringSubmatch(l); m != nil && m[1] == key {
			return i, m[2]
		}
	}
	return -1, ""
}

// Get returns a top-level scalar as text. Keys holding a block (a list or a
// map on the following lines) are reported missing.
func (f *File) Get(key string) (string, bool) {
	i, raw := f.find(key)
	if i < 0 || strings.TrimSpace(raw) == "" {
		return "", false
	}
	var v any
	if err := yaml.Unmarshal([]byte(raw), &v); err != nil {
		return strings.TrimSpace(raw), true
	}
	switch x := v.(type) {
	case nil:
		return "", true
	case string:
		return x, true
	case bool:
		return strconv.FormatBool(x), true
	case int:
		return strconv.Itoa(x), true
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64), true
	default:
		return "", false
	}
}

// Scalar renders a value as a YAML scalar: booleans and numbers plain,
// other text quoted when YAML needs it.
func Scalar(v string) string {
	if v == "true" || v == "false" {
		return v
	}
	if _, err := strconv.ParseInt(v, 10, 64); err == nil {
		return v
	}
	if _, err := strconv.ParseFloat(v, 64); err == nil && !strings.ContainsAny(v, "eEinfINFxX_") {
		return v
	}
	out, err := yaml.Marshal(v)
	if err != nil {
		return strconv.Quote(v)
	}
	return strings.TrimSuffix(string(out), "\n")
}

// Set sets a top-level key, rewriting its line or appending it.
func (f *File) Set(key, value string) {
	line := key + ": " + Scalar(value)
	if i, _ := f.find(key); i >= 0 {
		// A block that follows (indented lines) would now belong to a
		// scalar key: remove it.
		j := i + 1
		for j < len(f.lines) && (strings.HasPrefix(f.lines[j], " ") || strings.HasPrefix(f.lines[j], "- ")) {
			j++
		}
		f.lines = append(f.lines[:i], append([]string{line}, f.lines[j:]...)...)
		return
	}
	f.lines = append(f.lines, line)
}

// anyKey matches "  key: value" at any depth.
var anyKey = regexp.MustCompile(`^( *)("?[A-Za-z_][A-Za-z0-9_.-]*"?):(?:\s+(.*))?$`)

// findPath looks a nested key up. at is its line, or -1; otherwise parent is
// the line of the deepest block on the way that exists (-1 for none), found
// the number of its parts, and indent how deep its own keys are.
func (f *File) findPath(path []string) (at, parent, found, indent int, raw string) {
	from, to := 0, len(f.lines)
	parent = -1
	for ; found < len(path); found++ {
		line, depth, val := -1, -1, ""
		for i := from; i < to; i++ {
			m := anyKey.FindStringSubmatch(f.lines[i])
			if m == nil {
				continue
			}
			if depth < 0 {
				depth = len(m[1]) // the first key of a block sets its depth
			}
			if len(m[1]) == depth && strings.Trim(m[2], `"`) == path[found] {
				line, val = i, m[3]
				break
			}
		}
		if depth >= 0 {
			indent = depth
		}
		if line < 0 {
			return -1, parent, found, indent, ""
		}
		if found == len(path)-1 {
			return line, parent, found, indent, val
		}
		// Its block: everything deeper that follows.
		end := line + 1
		for end < to {
			l := f.lines[end]
			if t := strings.TrimSpace(l); t != "" && !strings.HasPrefix(t, "#") && len(l)-len(strings.TrimLeft(l, " ")) <= depth {
				break
			}
			end++
		}
		parent, from, to, indent = line, line+1, end, depth+2
	}
	return -1, parent, found, indent, ""
}

// GetPath returns a scalar inside blocks.
func (f *File) GetPath(path ...string) (string, bool) {
	at, _, _, _, raw := f.findPath(path)
	if at < 0 || strings.TrimSpace(raw) == "" {
		return "", false
	}
	return Parse([]byte("x: " + raw)).Get("x")
}

// SetPath sets a scalar inside blocks, making the blocks that are missing.
// A key that holds a block itself is left alone.
func (f *File) SetPath(value string, path ...string) {
	at, parent, found, indent, raw := f.findPath(path)
	if at >= 0 {
		if strings.TrimSpace(raw) == "" && at+1 < len(f.lines) && len(f.lines[at+1])-len(strings.TrimLeft(f.lines[at+1], " ")) > indent && strings.TrimSpace(f.lines[at+1]) != "" {
			return
		}
		f.lines[at] = strings.Repeat(" ", indent) + path[len(path)-1] + ": " + Scalar(value)
		return
	}
	if parent >= 0 {
		// "block: {}" is an empty block.
		if m := anyKey.FindStringSubmatch(f.lines[parent]); m != nil && m[3] != "" {
			f.lines[parent] = m[1] + m[2] + ":"
		}
	}
	var add []string
	for i := found; i < len(path); i++ {
		l := strings.Repeat(" ", indent+2*(i-found)) + path[i] + ":"
		if i == len(path)-1 {
			l += " " + Scalar(value)
		}
		add = append(add, l)
	}
	// Right after the parent's own line, or at the end of the file.
	pos := parent + 1
	if parent < 0 {
		pos = len(f.lines)
	}
	f.lines = append(f.lines[:pos], append(add, f.lines[pos:]...)...)
}
