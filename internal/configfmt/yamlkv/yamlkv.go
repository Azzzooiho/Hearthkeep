// SPDX-License-Identifier: AGPL-3.0-or-later

// Package yamlkv edits the top-level scalar keys of a YAML file line by
// line, such as AssettoServer's extra_cfg.yml, so comments, order, nested
// blocks and formatting stay exactly as they are. Nested keys are not
// addressable; the panel only manages top-level settings.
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
