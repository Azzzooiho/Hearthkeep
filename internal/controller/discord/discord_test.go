// SPDX-License-Identifier: AGPL-3.0-or-later

package discord

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/db"
	"github.com/azzzooiho/hearthkeep/internal/secrets"
)

const link = "https://discord.com/api/webhooks/123456789012345678/abcdefghijklmnopqrstuvwxyz_-0123456789"

func TestParseLink(t *testing.T) {
	for in, ok := range map[string]bool{
		link: true, " " + link + "\n": true, strings.Replace(link, "discord.com", "discordapp.com", 1): true,
		strings.Replace(link, "/api/", "/api/v10/", 1): true, link + "?wait=true": true,
		"": false, "http" + link[5:]: false, link + "/slack": false, link + "/../../x": false,
		strings.Replace(link, "discord.com", "discord.com.evil.example", 1): false,
		strings.Replace(link, "discord.com", "user@discord.com", 1):         false,
		strings.Replace(link, "discord.com", "discord.com:8443", 1):         false,
		strings.Replace(link, "discord.com", "127.0.0.1", 1):                false,
		"https://discord.com/channels/1/2":                                  false,
	} {
		got, err := ParseLink(in)
		if (err == nil) != ok || (ok && got != link) {
			t.Errorf("%q: %q, %v", in, got, err)
		}
	}
}

type channel struct {
	*Service
	st   *store.Store
	got  chan map[string]any
	code chan int // answers; 204 when empty
}

func newChannel(t *testing.T) *channel {
	t.Helper()
	c := &channel{got: make(chan map[string]any, 100), code: make(chan int, 100)}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m map[string]any
		_ = json.NewDecoder(r.Body).Decode(&m)
		m["path"] = r.URL.Path
		c.got <- m
		select {
		case n := <-c.code:
			if n == 302 {
				w.Header().Set("Location", "/elsewhere")
			}
			w.WriteHeader(n)
		default:
			w.WriteHeader(204)
		}
	}))
	t.Cleanup(srv.Close)
	d, err := db.Open(context.Background(), filepath.Join(t.TempDir(), "t.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	c.st = store.New(d)
	for id, name := range map[string]string{"one": "Our *World*", "two": "Second"} {
		if err := c.st.CreateInstance(context.Background(), store.Instance{ID: id, Name: name, TemplateID: "x", NodeID: "local", InstallState: store.InstallInstalled}); err != nil {
			t.Fatal(err)
		}
	}
	box, err := secrets.New(make([]byte, secrets.KeySize))
	if err != nil {
		t.Fatal(err)
	}
	c.Service = New(Deps{Store: c.st, Box: box, Log: slog.New(slog.DiscardHandler), Base: srv.URL, Gather: 100 * time.Millisecond, Retry: []time.Duration{time.Millisecond, time.Millisecond}})
	c.st.OnAudit = c.OnAudit
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { c.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	return c
}

func (c *channel) next(t *testing.T) string {
	t.Helper()
	select {
	case m := <-c.got:
		s, _ := m["content"].(string)
		if p, _ := m["allowed_mentions"].(map[string]any)["parse"].([]any); p == nil || len(p) != 0 {
			t.Fatalf("mentions are allowed: %v", m)
		}
		return s
	case <-time.After(5 * time.Second):
		t.Fatal("no message")
		return ""
	}
}

func (c *channel) quiet(t *testing.T) {
	t.Helper()
	select {
	case m := <-c.got:
		t.Fatalf("unexpected message: %v", m)
	case <-time.After(300 * time.Millisecond):
	}
}

func TestMessages(t *testing.T) {
	ctx := context.Background()
	c := newChannel(t)
	audit := func(action, id string, details map[string]any) {
		t.Helper()
		target := ""
		if id != "" {
			target = "instance:" + id
		}
		if err := c.st.Audit(ctx, store.AuditEntry{Action: action, Target: target, Details: details}); err != nil {
			t.Fatal(err)
		}
	}
	audit("instance.crashed", "one", nil)
	c.quiet(t) // no link yet

	if err := c.Set(ctx, link); err != nil {
		t.Fatal(err)
	}
	c.next(t)
	if raw, _ := c.st.GetSetting(ctx, settingLink); raw == "" || strings.Contains(raw, "webhooks") {
		t.Fatalf("the link is stored as %q", raw)
	}

	// Together in one message; the crash loop says it better than the crash.
	audit("instance.crashed", "one", map[string]any{"oom_killed": true})
	audit("instance.crash_loop", "one", nil)
	audit("instance.crashed", "two", map[string]any{"oom_killed": true})
	audit("instance.start", "two", nil)
	c.JoinRequest("two", "a_b@everyone https://x.example")
	got := c.next(t)
	want := "🛑 **Our \\*World\\*** keeps crashing, so it is not started again by itself. Its page in the panel says more.\n" +
		"💥 **Second** stopped because it ran out of memory.\n" +
		"👋 a\\_b@\u200beveryone https\\://x.example wants to join **Second**. Answer on its Players page."
	if got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}

	if err := c.SetOff(ctx, []string{Crashes}); err != nil {
		t.Fatal(err)
	}
	audit("instance.crashed", "one", nil)
	c.quiet(t)
	audit("backup.copy_problem", "", map[string]any{"problem": "missing"})
	if got := c.next(t); !strings.Contains(got, "not connected") {
		t.Fatal(got)
	}

	// Discord has a bad moment: tried again.
	c.code <- 500
	audit("backup.failed", "one", nil)
	if a, b := c.next(t), c.next(t); a != b {
		t.Fatalf("%q then %q", a, b)
	}
	// The webhook was deleted: not tried again, and the page says so. A
	// redirect is not followed.
	c.code <- 404
	if err := c.Test(ctx); !errors.Is(err, ErrGone) {
		t.Fatal(err)
	}
	c.next(t)
	if v, err := c.View(ctx); err != nil || !v.Set || !errors.Is(v.Problem, ErrGone) {
		t.Fatalf("view = %+v, %v", v, err)
	}
	c.code <- 302
	if err := c.Test(ctx); err == nil {
		t.Fatal("followed a redirect")
	}
	c.next(t)
	c.quiet(t)
	// A link that does not work is not saved over one that does.
	c.code <- 404
	if err := c.Set(ctx, strings.Replace(link, "1234", "9999", 1)); !errors.Is(err, ErrGone) {
		t.Fatal(err)
	}
	c.next(t)
	if l, _ := c.st.SecretSetting(ctx, c.d.Box, settingLink); l != link {
		t.Fatalf("link = %q", l)
	}
	if err := c.Remove(ctx); err != nil {
		t.Fatal(err)
	}
	if err := c.Test(ctx); !errors.Is(err, ErrNoLink) {
		t.Fatal(err)
	}
}

// The link must not get into errors, which people see and logs keep.
func TestErrorsKeepTheLink(t *testing.T) {
	s := New(Deps{Base: "http://127.0.0.1:1", Log: slog.New(slog.DiscardHandler)})
	err := s.post(context.Background(), link, "x")
	if err == nil || strings.Contains(err.Error(), "webhooks") || strings.Contains(err.Error(), "abcdef") {
		t.Fatalf("err = %v", err)
	}
}
