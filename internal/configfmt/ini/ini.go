// SPDX-License-Identifier: AGPL-3.0-or-later

// Package ini reads and edits INI files (such as Assetto Corsa's
// server_cfg.ini and entry_list.ini) without losing what the panel does not
// manage: comments, blank lines, section and key order, unknown keys, a
// UTF-8 byte order mark and Windows line endings are kept, and only the
// lines of keys that change are rewritten.
//
// Keys are addressed as "SECTION.KEY"; keys before the first section use
// the empty section, ".KEY" or just "KEY". Section and key names match
// without regard to case, as the games that read these files do. When a key
// appears more than once in a section, Get returns the last value and Set
// rewrites the first entry and removes the others.
package ini

import (
	"bytes"
	"strings"
)

var bom = []byte{0xEF, 0xBB, 0xBF}

// File is a parsed INI file.
type File struct {
	lines []line
	bom   bool
	crlf  bool
	// trailingNewline records whether the input ended with a line break.
	trailingNewline bool
}

type line struct {
	raw string
	// section is the section the line belongs to (its own name for a
	// header line).
	section  string
	isHeader bool
	isEntry  bool
	key      string
	value    string
}

// Parse reads an INI file. It never fails: lines it does not understand are
// kept as they are.
func Parse(data []byte) *File {
	f := &File{}
	if bytes.HasPrefix(data, bom) {
		f.bom = true
		data = data[len(bom):]
	}
	s := string(data)
	f.crlf = strings.Contains(s, "\r\n")
	f.trailingNewline = len(s) == 0 || strings.HasSuffix(s, "\n")
	if s == "" {
		return f
	}
	raws := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	if f.trailingNewline {
		raws = raws[:len(raws)-1]
	}
	section := ""
	for _, raw := range raws {
		l := line{raw: raw, section: section}
		t := strings.TrimSpace(raw)
		switch {
		case t == "" || t[0] == ';' || t[0] == '#':
		case t[0] == '[' && strings.HasSuffix(t, "]"):
			section = strings.TrimSpace(t[1 : len(t)-1])
			l.section, l.isHeader = section, true
		default:
			if k, v, ok := strings.Cut(t, "="); ok {
				l.isEntry, l.key, l.value = true, strings.TrimSpace(k), strings.TrimSpace(v)
			}
		}
		f.lines = append(f.lines, l)
	}
	return f
}

// Bytes renders the file.
func (f *File) Bytes() []byte {
	var b bytes.Buffer
	if f.bom {
		b.Write(bom)
	}
	nl := "\n"
	if f.crlf {
		nl = "\r\n"
	}
	for i, l := range f.lines {
		b.WriteString(l.raw)
		if i < len(f.lines)-1 || f.trailingNewline {
			b.WriteString(nl)
		}
	}
	return b.Bytes()
}

// SplitKey splits "SECTION.KEY" into its parts. A key without a dot is in
// the empty section.
func SplitKey(path string) (section, key string) {
	if i := strings.LastIndex(path, "."); i >= 0 {
		return path[:i], path[i+1:]
	}
	return "", path
}

func same(a, b string) bool { return strings.EqualFold(a, b) }

// Get returns the value of the last entry with the key, or one field of it
// for a path like "SECTION.KEY(Field)" (see splitField).
func (f *File) Get(path string) (string, bool) {
	if entry, field, _, ok := splitField(path); ok {
		v, _ := f.Get(entry)
		return getField(v, field)
	}
	section, key := SplitKey(path)
	return f.GetIn(section, key)
}

// GetIn is Get with the section and key apart.
func (f *File) GetIn(section, key string) (string, bool) {
	for i := len(f.lines) - 1; i >= 0; i-- {
		if l := f.lines[i]; l.isEntry && same(l.section, section) && same(l.key, key) {
			return l.value, true
		}
	}
	return "", false
}

// Set sets a key, adding the section at the end of the file if needed, or
// one field of it for a path like "SECTION.KEY(Field)" (see splitField).
func (f *File) Set(path, value string) {
	if entry, field, quoted, ok := splitField(path); ok {
		v, _ := f.Get(entry)
		f.Set(entry, setField(v, field, value, quoted))
		return
	}
	section, key := SplitKey(path)
	f.SetIn(section, key, value)
}

// SetIn is Set with the section and key apart.
func (f *File) SetIn(section, key, value string) {
	found := false
	out := f.lines[:0]
	for _, l := range f.lines {
		if l.isEntry && same(l.section, section) && same(l.key, key) {
			if found {
				continue
			}
			found = true
			if l.value != value {
				l.value = value
				l.raw = l.key + "=" + value
			}
		}
		out = append(out, l)
	}
	f.lines = out
	if found {
		return
	}
	entry := line{raw: key + "=" + value, section: section, isEntry: true, key: key, value: value}
	// Insert after the last line of the section that is not blank.
	last := -1
	for i, l := range f.lines {
		if same(l.section, section) && (l.isHeader || strings.TrimSpace(l.raw) != "") {
			last = i
		}
	}
	if last < 0 && section == "" {
		f.lines = append([]line{entry}, f.lines...)
		return
	}
	if last < 0 {
		if n := len(f.lines); n > 0 && strings.TrimSpace(f.lines[n-1].raw) != "" {
			f.lines = append(f.lines, line{raw: "", section: f.lines[n-1].section})
		}
		f.lines = append(f.lines, line{raw: "[" + section + "]", section: section, isHeader: true}, entry)
		return
	}
	f.lines = append(f.lines[:last+1], append([]line{entry}, f.lines[last+1:]...)...)
}

// Delete removes every entry with the key.
func (f *File) Delete(path string) {
	section, key := SplitKey(path)
	out := f.lines[:0]
	for _, l := range f.lines {
		if !l.isEntry || !same(l.section, section) || !same(l.key, key) {
			out = append(out, l)
		}
	}
	f.lines = out
}

// Sections returns the section names in file order, without duplicates.
func (f *File) Sections() []string {
	var out []string
	seen := map[string]bool{}
	for _, l := range f.lines {
		if l.isHeader && !seen[strings.ToUpper(l.section)] {
			seen[strings.ToUpper(l.section)] = true
			out = append(out, l.section)
		}
	}
	return out
}

// Entry is one key and value.
type Entry struct {
	Key   string
	Value string
}

// Entries returns a section's entries in file order (duplicates included).
func (f *File) Entries(section string) []Entry {
	var out []Entry
	for _, l := range f.lines {
		if l.isEntry && same(l.section, section) {
			out = append(out, Entry{Key: l.key, Value: l.value})
		}
	}
	return out
}

// DeleteSection removes a section with its header, entries and comments,
// up to the next section.
func (f *File) DeleteSection(section string) {
	out := f.lines[:0]
	for _, l := range f.lines {
		if section != "" && same(l.section, section) {
			continue
		}
		out = append(out, l)
	}
	f.lines = out
}

// AppendSection adds a section with entries at the end of the file.
func (f *File) AppendSection(section string, entries []Entry) {
	if n := len(f.lines); n > 0 && strings.TrimSpace(f.lines[n-1].raw) != "" {
		f.lines = append(f.lines, line{raw: "", section: f.lines[n-1].section})
	}
	f.lines = append(f.lines, line{raw: "[" + section + "]", section: section, isHeader: true})
	for _, e := range entries {
		f.lines = append(f.lines, line{raw: e.Key + "=" + e.Value, section: section, isEntry: true, key: e.Key, value: e.Value})
	}
}
