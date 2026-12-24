// SPDX-License-Identifier: AGPL-3.0-or-later

// Package discord tells a Discord channel what happens on the panel's
// servers, through a webhook the owner made.
package discord

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/say"
	"github.com/azzzooiho/hearthkeep/internal/version"
)

// Kinds of messages.
const (
	JoinRequests = "joinRequests"
	Crashes      = "crashes"
	Backups      = "backups"
)

const (
	settingLink = "discord_webhook" // sealed
	settingOff  = "discord_off"     // kinds turned off, as a JSON list

	maxQueue  = 50
	maxLength = 2000 // characters Discord takes in one message
)

// Errors for people.
var (
	ErrLink    = say.New("this is not a Discord webhook link. It starts with https://discord.com/api/webhooks/")
	ErrGone    = say.New("Discord does not know this webhook any more. Make a new one and paste its link here")
	ErrNoLink  = say.New("no Discord webhook link is set")
	errRefused = "Discord answered with status %d"
)

// Deps are what the service needs.
type Deps struct {
	Store *store.Store
	Box   store.Sealer
	Log   *slog.Logger
	// HTTP and Base replace Discord in tests.
	HTTP *http.Client
	Base string
	// Gather is how long events are collected into one message; Retry are
	// the waits before trying again.
	Gather time.Duration
	Retry  []time.Duration
}

type event struct {
	kind, action, instance, text string
}

// Service sends the messages.
type Service struct {
	d     Deps
	queue chan event

	mu      sync.Mutex
	problem error
	sentAt  time.Time
}

// New returns the service; Run sends.
func New(d Deps) *Service {
	if d.HTTP == nil {
		d.HTTP = &http.Client{Timeout: 20 * time.Second}
	}
	c := *d.HTTP
	// The link is a secret: never carry it to another address.
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	d.HTTP = &c
	if d.Gather == 0 {
		d.Gather = 3 * time.Second
	}
	if d.Retry == nil {
		d.Retry = []time.Duration{5 * time.Second, 30 * time.Second, 3 * time.Minute}
	}
	return &Service{d: d, queue: make(chan event, maxQueue)}
}

var linkPattern = regexp.MustCompile(`^/api/(?:v\d{1,2}/)?webhooks/(\d{5,25})/([A-Za-z0-9_-]{20,200})$`)

// ParseLink checks a webhook link and returns it in one form. Only
// Discord's own addresses are taken, so the panel cannot be made to send
// anything elsewhere.
func ParseLink(link string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(link))
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return "", ErrLink
	}
	if !slices.Contains([]string{"discord.com", "discordapp.com", "ptb.discord.com", "canary.discord.com"}, strings.ToLower(u.Host)) {
		return "", ErrLink
	}
	p := linkPattern.FindStringSubmatch(u.Path)
	if p == nil {
		return "", ErrLink
	}
	return "https://discord.com/api/webhooks/" + p[1] + "/" + p[2], nil
}

// View is what the settings page shows. The link itself is never shown
// again.
type View struct {
	Set     bool
	Off     []string
	Problem error
	SentAt  time.Time
}

// View returns the settings and how the last message went.
func (s *Service) View(ctx context.Context) (View, error) {
	link, err := s.d.Store.SecretSetting(ctx, s.d.Box, settingLink)
	if err != nil {
		return View{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return View{Set: link != "", Off: s.off(ctx), Problem: s.problem, SentAt: s.sentAt}, nil
}

func (s *Service) off(ctx context.Context) []string {
	off := []string{}
	if v, err := s.d.Store.GetSetting(ctx, settingOff); err == nil {
		_ = json.Unmarshal([]byte(v), &off)
	}
	return off
}

// Set saves a new link after trying it with a first message.
func (s *Service) Set(ctx context.Context, link string) error {
	link, err := ParseLink(link)
	if err != nil {
		return err
	}
	if err := s.post(ctx, link, "Hearthkeep is connected. Messages about your servers will appear here."); err != nil {
		return err
	}
	return s.d.Store.SetSecretSetting(ctx, s.d.Box, settingLink, link)
}

// Remove forgets the link.
func (s *Service) Remove(ctx context.Context) error {
	s.result(nil, false)
	return s.d.Store.SetSecretSetting(ctx, s.d.Box, settingLink, "")
}

// SetOff says which kinds of messages are not sent.
func (s *Service) SetOff(ctx context.Context, off []string) error {
	b, err := json.Marshal(off)
	if err != nil {
		return err
	}
	return s.d.Store.SetSetting(ctx, settingOff, string(b))
}

// Test sends a message now.
func (s *Service) Test(ctx context.Context) error {
	link, err := s.d.Store.SecretSetting(ctx, s.d.Box, settingLink)
	if err != nil {
		return err
	}
	if link == "" {
		return ErrNoLink
	}
	return s.post(ctx, link, "This is a test from Hearthkeep. It works.")
}

// OnAudit picks what is worth a message out of the audit log.
func (s *Service) OnAudit(e store.AuditEntry) {
	id, _ := strings.CutPrefix(e.Target, "instance:")
	ev := event{action: e.Action, instance: id}
	switch e.Action {
	case "instance.crashed":
		ev.kind, ev.text = Crashes, "💥 **%s** stopped unexpectedly."
		if oom, _ := e.Details["oom_killed"].(bool); oom {
			ev.text = "💥 **%s** stopped because it ran out of memory."
		}
	case "instance.crash_loop":
		ev.kind, ev.text = Crashes, "🛑 **%s** keeps crashing, so it is not started again by itself. Its page in the panel says more."
	case "backup.failed":
		ev.kind, ev.text = Backups, "⚠️ A backup of **%s** failed. Its Backups page says why."
	case "backup.copy_problem":
		ev.kind, ev.instance = Backups, ""
		switch e.Details["problem"] {
		case "missing":
			ev.text = "⚠️ The backup disk is not connected. Backups are still made, but not copied."
		case "full":
			ev.text = "⚠️ The backup disk is full. Backups are still made, but not copied."
		default:
			ev.text = "⚠️ Backups cannot be copied to the backup disk. The Backup disk page says why."
		}
	case "backup.copy_ok_again":
		ev.kind, ev.instance, ev.text = Backups, "", "✅ Backups are copied to the backup disk again."
	default:
		return
	}
	s.add(ev)
}

// JoinRequest says that someone asked to join. What they wrote is left out:
// it comes from a stranger.
func (s *Service) JoinRequest(instance, player string) {
	s.add(event{kind: JoinRequests, action: "join", instance: instance, text: "👋 " + Escape(player) + " wants to join **%s**. Answer on its Players page."})
}

func (s *Service) add(e event) {
	select {
	case s.queue <- e:
	default:
		s.d.Log.Warn("too many Discord messages are waiting; one was left out", "kind", e.kind)
	}
}

var special = strings.NewReplacer(`\`, `\\`, `*`, `\*`, `_`, `\_`, `~`, `\~`, "`", "\\`", `|`, `\|`, `>`, `\>`, `<`, `\<`,
	`[`, `\[`, `]`, `\]`, `(`, `\(`, `)`, `\)`, `#`, `\#`, `:`, `\:`, `@`, "@\u200b", "\n", " ", "\r", " ")

// Escape makes a name show as it is written: no formatting, links or
// mentions.
func Escape(name string) string { return special.Replace(name) }

// Run sends messages until ctx ends.
func (s *Service) Run(ctx context.Context) {
	for {
		var batch []event
		select {
		case <-ctx.Done():
			return
		case e := <-s.queue:
			batch = append(batch, e)
		}
		// What happens together is one message.
		wait := time.NewTimer(s.d.Gather)
	gather:
		for len(batch) < maxQueue {
			select {
			case <-ctx.Done():
				wait.Stop()
				return
			case e := <-s.queue:
				batch = append(batch, e)
			case <-wait.C:
				break gather
			}
		}
		wait.Stop()
		s.send(ctx, batch)
	}
}

func (s *Service) send(ctx context.Context, batch []event) {
	link, err := s.d.Store.SecretSetting(ctx, s.d.Box, settingLink)
	if err != nil {
		s.d.Log.Error("read the Discord link", "err", err)
		return
	}
	if link == "" {
		return
	}
	text := s.text(ctx, batch)
	if text == "" {
		return
	}
	for try := 0; ; try++ {
		err := s.post(ctx, link, text)
		if err == nil || ctx.Err() != nil {
			return
		}
		var wait *waitError
		if errors.Is(err, ErrGone) || try >= len(s.d.Retry) {
			s.d.Log.Warn("a Discord message could not be sent", "err", err)
			return
		}
		pause := s.d.Retry[try]
		if errors.As(err, &wait) && wait.after > pause {
			pause = min(wait.after, 10*time.Minute)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(pause):
		}
	}
}

// text writes one line per event, leaving out what is turned off and what
// a later line says better.
func (s *Service) text(ctx context.Context, batch []event) string {
	off := s.off(ctx)
	looping := map[string]bool{}
	for _, e := range batch {
		if e.action == "instance.crash_loop" {
			looping[e.instance] = true
		}
	}
	var lines []string
	length := 0
	for _, e := range batch {
		if slices.Contains(off, e.kind) || (e.action == "instance.crashed" && looping[e.instance]) {
			continue
		}
		line := e.text
		if e.instance != "" {
			in, err := s.d.Store.Instance(ctx, e.instance)
			if err != nil {
				continue // deleted in the meantime
			}
			line = strings.Replace(line, "%s", Escape(in.Name), 1)
		}
		if slices.Contains(lines, line) {
			continue
		}
		if length += len([]rune(line)) + 1; length > maxLength-100 {
			lines = append(lines, "… and more. Open the panel to see everything.")
			break
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

type waitError struct {
	err   error
	after time.Duration
}

func (w *waitError) Error() string { return w.err.Error() }
func (w *waitError) Unwrap() error { return w.err }

func (s *Service) post(ctx context.Context, link, text string) error {
	err := s.request(ctx, link, text)
	if ctx.Err() == nil {
		s.result(err, err == nil)
	}
	return err
}

func (s *Service) result(err error, sent bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.problem = err
	if sent {
		s.sentAt = time.Now()
	}
}

func (s *Service) request(ctx context.Context, link, text string) error {
	if s.d.Base != "" {
		link = s.d.Base + strings.TrimPrefix(link, "https://discord.com")
	}
	body, err := json.Marshal(map[string]any{
		"content": text, "username": "Hearthkeep",
		// Nobody is ever pinged, whatever a name contains.
		"allowed_mentions": map[string]any{"parse": []string{}},
		// No previews of links.
		"flags": 1 << 2,
	})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, link, bytes.NewReader(body))
	if err != nil {
		return ErrLink
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Hearthkeep/"+version.Version)
	res, err := s.d.HTTP.Do(req)
	if err != nil {
		// The error's text has the address in it, and that is the secret.
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return say.Errorf("Discord could not be reached: %w", err)
	}
	defer func() { _ = res.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 1<<16))
	switch {
	case res.StatusCode >= 200 && res.StatusCode < 300:
		return nil
	case res.StatusCode == http.StatusNotFound, res.StatusCode == http.StatusUnauthorized, res.StatusCode == http.StatusForbidden:
		return ErrGone
	}
	err = fmt.Errorf(errRefused, res.StatusCode)
	if sec, perr := strconv.ParseFloat(res.Header.Get("Retry-After"), 64); perr == nil && sec > 0 {
		return &waitError{err, time.Duration(sec * float64(time.Second))}
	}
	return err
}
