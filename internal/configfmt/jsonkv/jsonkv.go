// SPDX-License-Identifier: AGPL-3.0-or-later

// Package jsonkv edits values in a JSON config file by path, such as
// Assetto Corsa Competizione's cfg/settings.json, keeping the order of keys
// and the type of each value, and writing the file back in the encoding it
// was read in. ACC's files are UTF-16 little endian with a byte order mark;
// UTF-8 files (with or without a BOM) and UTF-16 big endian are handled too.
//
// A path is keys separated by dots; a number selects an array element, so
// "sessions.0.sessionType" is the type of the first session. Keys that
// contain dots cannot be addressed.
package jsonkv

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/azzzooiho/hearthkeep/internal/configfmt/textenc"
)

// Encoding names how a file's bytes are stored.
type Encoding = textenc.Encoding

// Encodings, re-exported for callers of this package.
const (
	UTF8      = textenc.UTF8
	UTF8BOM   = textenc.UTF8BOM
	UTF16LE   = textenc.UTF16LE
	UTF16LENo = textenc.UTF16LENo
	UTF16BE   = textenc.UTF16BE
)

// Kind is the JSON type a value is written as.
type Kind string

// Kinds of values.
const (
	Auto   Kind = ""       // keep the existing type, or guess for a new key
	String Kind = "string" // always a JSON string
	Number Kind = "number" // a JSON number; "true"/"false" become 1/0
	Bool   Kind = "bool"   // true or false
)

// File is a parsed JSON document.
type File struct {
	enc  Encoding
	root *node
	// bad is set when the file is not valid JSON; Bytes then returns the
	// original bytes and Set does nothing, so a broken file is never lost.
	bad  error
	orig []byte
}

type nodeKind int

const (
	kObject nodeKind = iota
	kArray
	kString
	kNumber
	kBool
	kNull
)

type node struct {
	kind  nodeKind
	keys  []string // object keys, in order
	vals  []*node  // object values or array elements
	str   string   // string value, or the raw number
	truth bool
}

// Parse reads a JSON file. An empty file is an empty object stored in
// newEnc (the encoding the game expects for files it has not written yet).
// A file that is not valid JSON is kept as it is: Get finds nothing and Err
// says why.
func Parse(data []byte, newEnc Encoding) *File {
	if len(bytes.TrimSpace(data)) == 0 {
		if newEnc == "" {
			newEnc = UTF8
		}
		return &File{enc: newEnc, root: &node{kind: kObject}}
	}
	f := &File{orig: data}
	enc, text, err := textenc.Detect(data)
	f.enc = enc
	if err != nil {
		f.bad = err
		return f
	}
	dec := json.NewDecoder(bytes.NewReader(text))
	dec.UseNumber()
	root, err := parseValue(dec)
	if err == nil {
		if _, err2 := dec.Token(); !errors.Is(err2, io.EOF) {
			err = errors.New("extra data after the JSON value")
		}
	}
	if err != nil {
		f.bad = fmt.Errorf("not valid JSON: %w", err)
		return f
	}
	f.root = root
	return f
}

// Err reports why the file could not be parsed.
func (f *File) Err() error { return f.bad }

// Encoding is the file's encoding.
func (f *File) Encoding() Encoding { return f.enc }

func parseValue(dec *json.Decoder) (*node, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch t := tok.(type) {
	case json.Delim:
		switch t {
		case '{':
			n := &node{kind: kObject}
			for dec.More() {
				kt, err := dec.Token()
				if err != nil {
					return nil, err
				}
				k, _ := kt.(string)
				v, err := parseValue(dec)
				if err != nil {
					return nil, err
				}
				if i := n.index(k); i >= 0 {
					n.vals[i] = v // later duplicate wins, as in most parsers
					continue
				}
				n.keys = append(n.keys, k)
				n.vals = append(n.vals, v)
			}
			_, err := dec.Token() // '}'
			return n, err
		case '[':
			n := &node{kind: kArray}
			for dec.More() {
				v, err := parseValue(dec)
				if err != nil {
					return nil, err
				}
				n.vals = append(n.vals, v)
			}
			_, err := dec.Token() // ']'
			return n, err
		}
		return nil, fmt.Errorf("unexpected %v", t)
	case string:
		return &node{kind: kString, str: t}, nil
	case json.Number:
		return &node{kind: kNumber, str: t.String()}, nil
	case bool:
		return &node{kind: kBool, truth: t}, nil
	case nil:
		return &node{kind: kNull}, nil
	}
	return nil, fmt.Errorf("unexpected token %v", tok)
}

func (n *node) index(key string) int {
	for i, k := range n.keys {
		if k == key {
			return i
		}
	}
	return -1
}

func (n *node) child(seg string) *node {
	switch n.kind {
	case kObject:
		if i := n.index(seg); i >= 0 {
			return n.vals[i]
		}
	case kArray:
		if key, value, ok := strings.Cut(seg, "="); ok {
			if i := n.pick(key, value); i >= 0 {
				return n.vals[i]
			}
			return nil
		}
		if i, err := strconv.Atoi(seg); err == nil && i >= 0 && i < len(n.vals) {
			return n.vals[i]
		}
	}
	return nil
}

// pick finds the first object of a list in which key has the value.
func (n *node) pick(key, value string) int {
	for i, v := range n.vals {
		if v.kind != kObject {
			continue
		}
		if k := v.index(key); k >= 0 && v.vals[k].str == value {
			return i
		}
	}
	return -1
}

// insert adds an object with key and value to a list, before the first one
// with a later value, so that a list in order stays in order.
func (n *node) insert(key, value string) *node {
	c := &node{kind: kObject, keys: []string{key}, vals: []*node{{kind: kString, str: value}}}
	at := len(n.vals)
	for i, v := range n.vals {
		if k := v.index(key); k >= 0 && v.vals[k].str > value {
			at = i
			break
		}
	}
	n.vals = slices.Insert(n.vals, at, c)
	return c
}

func (f *File) find(path string) *node {
	if f.root == nil {
		return nil
	}
	n := f.root
	for seg := range strings.SplitSeq(path, ".") {
		if n = n.child(seg); n == nil {
			return nil
		}
	}
	return n
}

// Get returns a scalar value as text: strings without quotes, numbers as
// written, booleans as "true" or "false", null as "". Objects and arrays
// are not scalars.
func (f *File) Get(path string) (string, bool) {
	n := f.find(path)
	if n == nil {
		return "", false
	}
	switch n.kind {
	case kString, kNumber:
		return n.str, true
	case kBool:
		return strconv.FormatBool(n.truth), true
	case kNull:
		return "", true
	}
	return "", false
}

// Set writes a value, keeping the type of an existing value (see SetKind).
func (f *File) Set(path, value string) { _ = f.SetKind(path, value, Auto) }

// SetKind writes a value as kind. With Auto an existing value keeps its
// type and a new key becomes a number or boolean when the text is one.
// Missing objects along the path are created. Elements of a list are not,
// unless they are named by a value they hold: "sessions.type=P.minutes" is
// the first session whose type is "P", which is added when there is none.
func (f *File) SetKind(path, value string, kind Kind) error {
	if f.bad != nil {
		return f.bad
	}
	segs := strings.Split(path, ".")
	n := f.root
	for _, seg := range segs[:len(segs)-1] {
		c := n.child(seg)
		if c == nil {
			key, value, named := strings.Cut(seg, "=")
			switch {
			case n.kind == kObject:
				c = &node{kind: kObject}
				n.keys = append(n.keys, seg)
				n.vals = append(n.vals, c)
			case named:
				c = n.insert(key, value)
			default:
				return fmt.Errorf("%s: no such element", path)
			}
		}
		if c.kind != kObject && c.kind != kArray {
			return fmt.Errorf("%s: %s is not an object", path, seg)
		}
		n = c
	}
	last := segs[len(segs)-1]
	old := n.child(last)
	v, err := scalar(value, kind, old)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	switch {
	case old != nil:
		*old = *v
	case n.kind == kObject:
		n.keys = append(n.keys, last)
		n.vals = append(n.vals, v)
	default:
		return fmt.Errorf("%s: no such element", path)
	}
	return nil
}

// Remove deletes a value, an object or an element of a list.
func (f *File) Remove(path string) {
	if f.bad != nil {
		return
	}
	n, last := f.root, path
	if i := strings.LastIndex(path, "."); i >= 0 {
		n, last = f.find(path[:i]), path[i+1:]
	}
	if n == nil {
		return
	}
	c := n.child(last)
	if i := slices.Index(n.vals, c); c != nil && i >= 0 {
		n.vals = slices.Delete(n.vals, i, i+1)
		if n.kind == kObject {
			n.keys = slices.Delete(n.keys, i, i+1)
		}
	}
}

// Empty says whether the file holds nothing.
func (f *File) Empty() bool { return f.bad == nil && f.root.kind == kObject && len(f.root.keys) == 0 }

// Raw returns any value as JSON.
func (f *File) Raw(path string) ([]byte, bool) {
	n := f.find(path)
	if n == nil {
		return nil, false
	}
	var b bytes.Buffer
	write(&b, n, 0)
	return b.Bytes(), true
}

// SetRaw replaces or adds a value of the top object with JSON.
func (f *File) SetRaw(key string, value []byte) error {
	if f.bad != nil {
		return f.bad
	}
	dec := json.NewDecoder(bytes.NewReader(value))
	dec.UseNumber()
	v, err := parseValue(dec)
	if err != nil {
		return err
	}
	if f.root.kind != kObject {
		return errors.New("the file does not hold an object")
	}
	if i := f.root.index(key); i >= 0 {
		f.root.vals[i] = v
		return nil
	}
	f.root.keys = append(f.root.keys, key)
	f.root.vals = append(f.root.vals, v)
	return nil
}

func scalar(value string, kind Kind, old *node) (*node, error) {
	if kind == Auto && old != nil {
		switch old.kind {
		case kNumber:
			kind = Number
		case kBool:
			kind = Bool
		case kString:
			kind = String
		}
	}
	if kind == Bool && old != nil && old.kind == kNumber {
		// Some games (ACC) write switches as 0 and 1: keep them numbers.
		kind = Number
	}
	if kind == Auto {
		switch {
		case value == "true" || value == "false":
			kind = Bool
		case isNumber(value):
			kind = Number
		default:
			kind = String
		}
	}
	switch kind {
	case Number:
		switch value {
		case "true":
			value = "1"
		case "false":
			value = "0"
		}
		if !isNumber(value) {
			return nil, fmt.Errorf("%q is not a number", value)
		}
		return &node{kind: kNumber, str: value}, nil
	case Bool:
		b, err := strconv.ParseBool(value)
		if err != nil {
			return nil, fmt.Errorf("%q is not true or false", value)
		}
		return &node{kind: kBool, truth: b}, nil
	}
	return &node{kind: kString, str: value}, nil
}

func isNumber(s string) bool {
	if s == "" {
		return false
	}
	var n json.Number
	return json.Unmarshal([]byte(s), &n) == nil && !strings.ContainsAny(s, "\" \t\n")
}

// Bytes renders the file with four-space indentation in its encoding.
func (f *File) Bytes() []byte {
	if f.bad != nil {
		return f.orig
	}
	var b bytes.Buffer
	write(&b, f.root, 0)
	b.WriteString("\n")
	return textenc.Encode(f.enc, b.Bytes())
}

func write(b *bytes.Buffer, n *node, depth int) {
	pad := func(d int) { b.WriteString(strings.Repeat("    ", d)) }
	switch n.kind {
	case kObject, kArray:
		open, closing := "{", "}"
		if n.kind == kArray {
			open, closing = "[", "]"
		}
		if len(n.vals) == 0 {
			b.WriteString(open + closing)
			return
		}
		b.WriteString(open + "\n")
		for i, v := range n.vals {
			pad(depth + 1)
			if n.kind == kObject {
				k, _ := json.Marshal(n.keys[i])
				b.Write(k)
				b.WriteString(": ")
			}
			write(b, v, depth+1)
			if i < len(n.vals)-1 {
				b.WriteString(",")
			}
			b.WriteString("\n")
		}
		pad(depth)
		b.WriteString(closing)
	case kString:
		var s bytes.Buffer
		enc := json.NewEncoder(&s)
		enc.SetEscapeHTML(false)
		_ = enc.Encode(n.str)
		b.Write(bytes.TrimRight(s.Bytes(), "\n"))
	case kNumber:
		b.WriteString(n.str)
	case kBool:
		b.WriteString(strconv.FormatBool(n.truth))
	case kNull:
		b.WriteString("null")
	}
}
