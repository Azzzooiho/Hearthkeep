// SPDX-License-Identifier: AGPL-3.0-or-later

package console

import (
	"strings"
	"testing"
	"time"
)

func texts(ls []Line) string {
	var s []string
	for _, l := range ls {
		s = append(s, l.Text)
	}
	return strings.Join(s, "|")
}

func TestRingKeepsNewest(t *testing.T) {
	b := NewBuffer(3)
	for _, s := range []string{"a", "b", "c", "d", "e"} {
		b.Add(Line{Text: s})
	}
	if got := texts(b.Recent(10)); got != "c|d|e" {
		t.Fatalf("Recent = %s", got)
	}
	if got := texts(b.Recent(2)); got != "d|e" {
		t.Fatalf("Recent(2) = %s", got)
	}
}

func TestWriterSplitsLines(t *testing.T) {
	b := NewBuffer(10)
	w := NewWriter(b, Stdout)
	_, _ = w.Write([]byte("hello\r\nwor"))
	_, _ = w.Write([]byte("ld\nprogress 1%\rprogress 100%\n> "))
	if got := texts(b.Recent(10)); got != "hello|world|progress 100%" {
		t.Fatalf("got %s", got)
	}
	w.Flush()
	if got := texts(b.Recent(1)); got != "> " {
		t.Fatalf("flush: %s", got)
	}
	_, _ = w.Write([]byte("bad \xff utf8\n"))
	if got := b.Recent(1)[0].Text; got != "bad \uFFFD utf8" {
		t.Fatalf("utf8: %q", got)
	}
}

func TestLongLinesAreSplit(t *testing.T) {
	b := NewBuffer(10)
	w := NewWriter(b, Stdout)
	_, _ = w.Write([]byte(strings.Repeat("x", MaxLineBytes*2+5) + "\n"))
	ls := b.Recent(10)
	if len(ls) != 3 || len(ls[2].Text) != 5 {
		t.Fatalf("got %d lines", len(ls))
	}
}

func TestSubscribe(t *testing.T) {
	b := NewBuffer(10)
	b.Add(Line{Text: "old"})
	hist, ch, cancel := b.Subscribe(5)
	if texts(hist) != "old" {
		t.Fatalf("history %s", texts(hist))
	}
	b.Add(Line{Text: "new"})
	if got := texts(<-ch); got != "new" {
		t.Fatalf("live %s", got)
	}
	cancel()
	cancel()
	b.Add(Line{Text: "after"}) // must not block or panic
}

func TestSubscribersGetTimestamps(t *testing.T) {
	b := NewBuffer(10)
	_, live, cancel := b.Subscribe(0)
	defer cancel()
	b.Add(Line{Stream: Stdout, Text: "no time given"})
	ls := <-live
	if ls[0].Time.IsZero() {
		t.Fatal("live lines must carry the time they were added")
	}
	if h := b.Recent(1); !h[0].Time.Equal(ls[0].Time) {
		t.Fatalf("history and live times differ: %v %v", h[0].Time, ls[0].Time)
	}
}

func TestWriterFlushesPromptsWhenIdleAndFilters(t *testing.T) {
	buf := NewBuffer(10)
	w := NewWriter(buf, Stdout)
	w.FlushWhenIdle(20 * time.Millisecond)
	w.SetFilter(func(s string) string { return strings.ReplaceAll(s, "hunter2", "******") })
	_, _ = w.Write([]byte("login bob hunter2\nSteam Guard code:"))
	hist, _, unsub := buf.Subscribe(10)
	unsub()
	if len(hist) != 1 || hist[0].Text != "login bob ******" {
		t.Fatalf("before idle: %+v", hist)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		hist, _, unsub = buf.Subscribe(10)
		unsub()
		if len(hist) == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("prompt never flushed: %+v", hist)
		}
		time.Sleep(5 * time.Millisecond)
	}
	if hist[1].Text != "Steam Guard code:" {
		t.Fatalf("prompt %q", hist[1].Text)
	}
}

func TestTakeLines(t *testing.T) {
	b := NewBuffer(10)
	w := NewWriter(b, Stdout)
	w.TakeLines(func(s string) bool { return strings.HasPrefix(s, "[gc]") })
	_, _ = w.Write([]byte("one\n[gc] 5M\n[g"))
	_, _ = w.Write([]byte("c] 6M\ntwo\n"))
	if got := texts(b.Recent(10)); got != "one|two" {
		t.Fatalf("got %s", got)
	}
}
