// SPDX-License-Identifier: AGPL-3.0-or-later

// Package properties reads and edits Java .properties files (such as
// Minecraft's server.properties) without losing anything the panel does not
// manage: comments, blank lines, key order and unknown keys are kept, and only
// the lines of keys that change are rewritten.
//
// The escaping rules follow java.util.Properties: backslash escapes (\t, \n,
// \r, \f, \uXXXX, and a backslash before any other character), and ':' or
// '=' or whitespace as the key separator. Lines ending in an odd number of
// backslashes continue on the next line. Values are written in UTF-8, which
// Minecraft reads, with the same characters escaped as Properties.store does.
package properties

import (
	"bufio"
	"bytes"
	"strconv"
	"strings"
	"unicode/utf8"
)

// File is a parsed properties file.
type File struct {
	lines []line
	// newline is "\n" or "\r\n", taken from the input.
	newline string
}

type line struct {
	// raw is the original text, including continuation lines, without the
	// trailing newline. It is written back unchanged unless the entry is set.
	raw string
	// isEntry is true for key/value lines.
	isEntry bool
	key     string
	value   string
}

// Parse reads a properties file. It never fails: malformed input is kept as
// it is and treated as best it can be, like Java does.
func Parse(data []byte) *File {
	f := &File{newline: "\n"}
	if bytes.Contains(data, []byte("\r\n")) {
		f.newline = "\r\n"
	}
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	// Java ends lines at \n, \r\n or a lone \r.
	data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
	data = bytes.ReplaceAll(data, []byte("\r"), []byte("\n"))
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 64*1024), 16*1024*1024)
	var pending []string
	for sc.Scan() {
		text := sc.Text()
		pending = append(pending, text)
		if continues(text) && !isComment(pending[0]) {
			continue
		}
		f.lines = append(f.lines, parseLogical(pending))
		pending = nil
	}
	if len(pending) > 0 {
		f.lines = append(f.lines, parseLogical(pending))
	}
	return f
}

func isComment(s string) bool {
	t := strings.TrimLeft(s, " \t\f")
	return t == "" || t[0] == '#' || t[0] == '!'
}

// continues reports whether a line ends in an odd number of backslashes.
func continues(s string) bool {
	n := 0
	for i := len(s) - 1; i >= 0 && s[i] == '\\'; i-- {
		n++
	}
	return n%2 == 1
}

func parseLogical(phys []string) line {
	raw := strings.Join(phys, "\n")
	if isComment(phys[0]) {
		return line{raw: raw}
	}
	// Join continuation lines: drop the trailing backslash and the next
	// line's leading whitespace.
	var b strings.Builder
	for i, p := range phys {
		if i > 0 {
			p = strings.TrimLeft(p, " \t\f")
		}
		if i < len(phys)-1 {
			p = p[:len(p)-1]
		}
		b.WriteString(p)
	}
	logical := strings.TrimLeft(b.String(), " \t\f")
	key, rest := splitKey(logical)
	return line{raw: raw, isEntry: true, key: unescape(key), value: unescape(rest)}
}

// splitKey splits a logical line into the escaped key and escaped value.
func splitKey(s string) (string, string) {
	i := 0
	for i < len(s) {
		c := s[i]
		if c == '\\' {
			i += 2
			continue
		}
		if c == '=' || c == ':' || c == ' ' || c == '\t' || c == '\f' {
			break
		}
		i++
	}
	if i > len(s) {
		i = len(s)
	}
	key := s[:i]
	rest := strings.TrimLeft(s[i:], " \t\f")
	if rest != "" && (rest[0] == '=' || rest[0] == ':') {
		rest = strings.TrimLeft(rest[1:], " \t\f")
	}
	return key, rest
}

func unescape(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c != '\\' || i == len(s)-1 {
			b.WriteByte(c)
			continue
		}
		i++
		switch s[i] {
		case 't':
			b.WriteByte('\t')
		case 'n':
			b.WriteByte('\n')
		case 'r':
			b.WriteByte('\r')
		case 'f':
			b.WriteByte('\f')
		case 'u':
			if i+4 < len(s) {
				if r, err := strconv.ParseUint(s[i+1:i+5], 16, 32); err == nil {
					b.WriteRune(rune(r)) //nolint:gosec // at most 0xFFFF
					i += 4
					continue
				}
			}
			b.WriteByte('u')
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

// escape escapes a key or value the way Properties.store does, except that
// non-ASCII characters are written as UTF-8 rather than \uXXXX.
func escape(s string, isKey bool) string {
	var b strings.Builder
	for i, r := range s {
		switch r {
		case ' ':
			if i == 0 || isKey {
				b.WriteString(`\ `)
			} else {
				b.WriteByte(' ')
			}
		case '\t':
			b.WriteString(`\t`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\f':
			b.WriteString(`\f`)
		case '=', ':', '#', '!', '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		default:
			if r < 0x20 || r == 0x7f || r == utf8.RuneError {
				b.WriteString(`\u`)
				b.WriteString(strconv.FormatInt(int64(r)|0x10000, 16)[1:])
				continue
			}
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Get returns the value of the last entry with the key.
func (f *File) Get(key string) (string, bool) {
	for i := len(f.lines) - 1; i >= 0; i-- {
		if l := f.lines[i]; l.isEntry && l.key == key {
			return l.value, true
		}
	}
	return "", false
}

// Set sets a key. An existing entry is rewritten in place (duplicates after
// the first are removed, since Java would let the last one win and that
// would hide the change); a new key is appended at the end.
func (f *File) Set(key, value string) {
	found := false
	out := f.lines[:0]
	for _, l := range f.lines {
		if l.isEntry && l.key == key {
			if found {
				continue
			}
			found = true
			if l.value == value {
				out = append(out, l)
				continue
			}
			l.value = value
			l.raw = escape(key, true) + "=" + escape(value, false)
		}
		out = append(out, l)
	}
	f.lines = out
	if !found {
		// A file that ends in a dangling continuation would swallow the
		// new line; end it with a blank line first.
		if n := len(f.lines); n > 0 && f.lines[n-1].isEntry && continues(f.lines[n-1].raw) {
			f.lines = append(f.lines, line{raw: ""})
		}
		f.lines = append(f.lines, line{raw: escape(key, true) + "=" + escape(value, false), isEntry: true, key: key, value: value})
	}
}

// Delete removes every entry with the key.
func (f *File) Delete(key string) {
	out := f.lines[:0]
	for _, l := range f.lines {
		if !l.isEntry || l.key != key {
			out = append(out, l)
		}
	}
	f.lines = out
}

// Keys returns the keys in file order, without duplicates.
func (f *File) Keys() []string {
	seen := map[string]bool{}
	var keys []string
	for _, l := range f.lines {
		if l.isEntry && !seen[l.key] {
			seen[l.key] = true
			keys = append(keys, l.key)
		}
	}
	return keys
}

// Map returns all entries; later duplicates win, as in Java.
func (f *File) Map() map[string]string {
	m := make(map[string]string, len(f.lines))
	for _, l := range f.lines {
		if l.isEntry {
			m[l.key] = l.value
		}
	}
	return m
}

// Bytes renders the file. Unchanged lines are written byte for byte.
func (f *File) Bytes() []byte {
	var b bytes.Buffer
	for _, l := range f.lines {
		b.WriteString(strings.ReplaceAll(l.raw, "\n", f.newline))
		b.WriteString(f.newline)
	}
	return b.Bytes()
}
