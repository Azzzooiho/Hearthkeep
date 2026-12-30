// SPDX-License-Identifier: AGPL-3.0-or-later

// Package console keeps an instance's recent console output and fans new
// lines out to subscribers.
package console

import (
	"bytes"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Stream says where a line came from.
type Stream int

// Streams.
const (
	Stdout Stream = iota + 1
	Stderr
	Stdin
	Panel
)

// Line is one line of console output.
type Line struct {
	Time   time.Time
	Stream Stream
	Text   string
}

// MaxLineBytes caps a single line; longer output is split.
const MaxLineBytes = 16 * 1024

// Buffer is a ring of recent lines with subscribers. Subscribers that fall
// behind lose lines rather than block the game's output.
type Buffer struct {
	mu    sync.Mutex
	lines []Line
	start int
	size  int
	subs  map[chan []Line]struct{}
	now   func() time.Time
}

// NewBuffer keeps up to capacity lines.
func NewBuffer(capacity int) *Buffer {
	return &Buffer{lines: make([]Line, capacity), subs: map[chan []Line]struct{}{}, now: time.Now}
}

// Add appends lines and notifies subscribers.
func (b *Buffer) Add(lines ...Line) {
	if len(lines) == 0 {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	// Copy so subscribers get the stamped lines and never share the
	// caller's slice.
	stamped := make([]Line, len(lines))
	for i, l := range lines {
		if l.Time.IsZero() {
			l.Time = b.now()
		}
		stamped[i] = l
		idx := (b.start + b.size) % len(b.lines)
		b.lines[idx] = l
		if b.size < len(b.lines) {
			b.size++
		} else {
			b.start = (b.start + 1) % len(b.lines)
		}
	}
	for ch := range b.subs {
		select {
		case ch <- stamped:
		default: // slow subscriber: drop
		}
	}
}

// Recent returns up to n of the newest lines, oldest first.
func (b *Buffer) Recent(n int) []Line {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.recentLocked(n)
}

func (b *Buffer) recentLocked(n int) []Line {
	if n > b.size || n < 0 {
		n = b.size
	}
	out := make([]Line, n)
	for i := range n {
		out[i] = b.lines[(b.start+b.size-n+i)%len(b.lines)]
	}
	return out
}

// Subscribe returns the newest n lines and a channel of new lines. The
// returned function unsubscribes.
func (b *Buffer) Subscribe(n int) ([]Line, <-chan []Line, func()) {
	ch := make(chan []Line, 256)
	b.mu.Lock()
	hist := b.recentLocked(n)
	b.subs[ch] = struct{}{}
	b.mu.Unlock()
	var once sync.Once
	return hist, ch, func() {
		once.Do(func() {
			b.mu.Lock()
			delete(b.subs, ch)
			b.mu.Unlock()
		})
	}
}

// Writer turns a byte stream into lines for a buffer.
type Writer struct {
	buf    *Buffer
	stream Stream
	mu     sync.Mutex
	part   []byte

	// filter, when set, rewrites each line (to hide secrets).
	filter func(string) string
	// take, when set, may keep a line for itself: it is not stored.
	take func(string) bool
	// idle, when set, emits a partial line once no output arrives for this
	// long, so prompts that wait for input without a newline are seen.
	idle  time.Duration
	timer *time.Timer
}

// SetFilter rewrites every line before it is stored, e.g. to hide a
// password a program prints back.
func (w *Writer) SetFilter(f func(string) string) {
	w.mu.Lock()
	w.filter = f
	w.mu.Unlock()
}

// TakeLines gives every line to f first; those f takes are not stored.
func (w *Writer) TakeLines(f func(string) bool) {
	w.mu.Lock()
	w.take = f
	w.mu.Unlock()
}

// FlushWhenIdle emits a partial line after d without new output.
func (w *Writer) FlushWhenIdle(d time.Duration) {
	w.mu.Lock()
	w.idle = d
	w.mu.Unlock()
}

// armLocked (re)starts the idle timer; w.mu is held.
func (w *Writer) armLocked() {
	if w.idle <= 0 {
		return
	}
	if len(w.part) == 0 {
		if w.timer != nil {
			w.timer.Stop()
		}
		return
	}
	if w.timer == nil {
		w.timer = time.AfterFunc(w.idle, w.Flush)
		return
	}
	w.timer.Reset(w.idle)
}

// NewWriter returns a writer that adds the lines it is given to buf.
func NewWriter(buf *Buffer, stream Stream) *Writer {
	return &Writer{buf: buf, stream: stream}
}

// Write splits p into lines. A trailing partial line is kept until the next
// write or Flush.
func (w *Writer) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	n := len(p)
	var out []Line
	for len(p) > 0 {
		i := bytes.IndexByte(p, '\n')
		if i < 0 {
			w.part = append(w.part, p...)
			for len(w.part) > MaxLineBytes {
				out = append(out, w.line(w.part[:MaxLineBytes]))
				w.part = w.part[MaxLineBytes:]
			}
			break
		}
		w.part = append(w.part, p[:i]...)
		p = p[i+1:]
		for len(w.part) > MaxLineBytes {
			out = append(out, w.line(w.part[:MaxLineBytes]))
			w.part = w.part[MaxLineBytes:]
		}
		if l := w.line(w.part); w.take == nil || !w.take(l.Text) {
			out = append(out, l)
		}
		w.part = w.part[:0]
	}
	w.armLocked()
	w.buf.Add(out...)
	return n, nil
}

// Flush emits a pending partial line (for example a prompt).
func (w *Writer) Flush() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.part) > 0 {
		w.buf.Add(w.line(w.part))
		w.part = w.part[:0]
	}
}

func (w *Writer) line(b []byte) Line {
	s := strings.TrimRight(string(b), "\r")
	// Carriage-return progress output: keep the last state.
	if i := strings.LastIndexByte(s, '\r'); i >= 0 {
		s = s[i+1:]
	}
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "\uFFFD")
	}
	if w.filter != nil {
		s = w.filter(s)
	}
	return Line{Stream: w.stream, Text: s}
}
