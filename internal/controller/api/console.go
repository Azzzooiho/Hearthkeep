// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/go-chi/chi/v5"

	"github.com/azzzooiho/hearthkeep/internal/controller/httpx"
	"github.com/azzzooiho/hearthkeep/internal/controller/instances"
	"github.com/azzzooiho/hearthkeep/internal/controller/rbac"
)

// Console WebSocket protocol (documented in docs/api.md):
//
// Server to client, one JSON object per message:
//
//	{"type":"lines","lines":[{"t":<unix ms>,"s":"stdout|stderr|stdin|panel","x":"text"}]}
//	{"type":"instance","instance":<InstanceView>}   on connect and on every change
//	{"type":"error","message":"..."}                 e.g. a command that failed
//
// Client to server:
//
//	{"type":"command","line":"say hello"}

const (
	consoleHistory    = 1000
	consoleStatusPoll = time.Second
	// consoleRecheckTicks is how many status polls pass between access checks.
	consoleRecheckTicks = 5
	wsWriteTimeout      = 10 * time.Second
	wsReadLimit         = 16 << 10
)

type wsLine struct {
	T int64  `json:"t"`
	S string `json:"s"`
	X string `json:"x"`
}

type wsOut struct {
	Type     string        `json:"type"`
	Lines    []wsLine      `json:"lines,omitempty"`
	Instance *InstanceView `json:"instance,omitempty"`
	Message  string        `json:"message,omitempty"`
}

type wsIn struct {
	Type string `json:"type"`
	Line string `json:"line"`
}

// consoleWS streams an instance's console and status, and accepts commands.
func (s *Server) consoleWS(w http.ResponseWriter, r *http.Request) {
	user := current(r.Context())
	if user == nil {
		writeProblem(w, http.StatusUnauthorized, "sign in required")
		return
	}
	id := chi.URLParam(r, "id")
	set, err := s.perms(r.Context(), user)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "could not load your permissions")
		return
	}
	if !set.Can(id, rbac.View) {
		writeProblem(w, http.StatusNotFound, "instance not found")
		return
	}
	if !set.Can(id, rbac.ConsoleRead) {
		writeProblem(w, http.StatusForbidden, "you do not have the "+string(rbac.ConsoleRead)+" permission on this server")
		return
	}
	var canWrite atomic.Bool
	canWrite.Store(set.Can(id, rbac.ConsoleWrite))
	// Browsers always send Origin on WebSocket requests; refuse other
	// sites (cross-site WebSocket hijacking).
	if r.Header.Get("Origin") == "" || !httpx.SameOrigin(r, httpx.Info(r.Context()), s.d.PublicURL) {
		writeProblem(w, http.StatusForbidden, "cross-origin request refused")
		return
	}
	inst, err := s.d.Instances.Get(r.Context(), id)
	if err != nil {
		writeProblem(w, http.StatusNotFound, "instance not found")
		return
	}
	// The origin was checked above against the panel's own host.
	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true, CompressionMode: websocket.CompressionContextTakeover})
	if err != nil {
		return
	}
	defer func() { _ = c.CloseNow() }()
	c.SetReadLimit(wsReadLimit)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	s.d.Log.Debug("console attached", "instance", id, "user", user.User.Username)

	var wmu sync.Mutex
	send := func(m wsOut) error {
		b, err := json.Marshal(m)
		if err != nil {
			return err
		}
		wctx, wcancel := context.WithTimeout(ctx, wsWriteTimeout)
		defer wcancel()
		wmu.Lock()
		defer wmu.Unlock()
		return c.Write(wctx, websocket.MessageText, b)
	}

	// Status: send on connect and whenever it changes.
	go func() {
		defer cancel()
		var last *InstanceView
		t := time.NewTicker(consoleStatusPoll)
		defer t.Stop()
		for tick := 1; ; tick++ {
			if tick%consoleRecheckTicks == 0 {
				read, write := s.consoleAccess(ctx, user, inst.ID)
				if !read {
					_ = send(wsOut{Type: "error", Message: "You no longer have access to this console."})
					_ = c.Close(websocket.StatusPolicyViolation, "access revoked")
					return
				}
				canWrite.Store(write)
			}
			cur, err := s.d.Instances.Get(ctx, inst.ID)
			if err != nil {
				_ = send(wsOut{Type: "error", Message: "The instance was deleted."})
				_ = c.Close(websocket.StatusNormalClosure, "instance deleted")
				return
			}
			v := s.instanceView(ctx, cur)
			// Usage changes every few seconds; that is fine to send.
			if last == nil || !reflect.DeepEqual(*last, v) {
				if err := send(wsOut{Type: "instance", Instance: &v}); err != nil {
					return
				}
				last = &v
			}
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()

	// Console lines. If the stream fails the socket stays open for status
	// and commands.
	go func() {
		err := s.d.Instances.FollowConsole(ctx, inst.ID, consoleHistory, func(ls []instances.ConsoleLine) error {
			out := make([]wsLine, len(ls))
			for i, l := range ls {
				out[i] = wsLine{T: l.Time.UnixMilli(), S: l.Stream, X: l.Text}
			}
			return send(wsOut{Type: "lines", Lines: out})
		})
		if err != nil && ctx.Err() == nil {
			s.d.Log.Warn("console stream ended", "instance", inst.ID, "err", err)
			_ = send(wsOut{Type: "error", Message: "The console connection to the node was lost. Reload to reconnect."})
		}
	}()

	// Commands.
	for {
		_, data, err := c.Read(ctx)
		if err != nil {
			return
		}
		var msg wsIn
		if json.Unmarshal(data, &msg) != nil || msg.Type != "command" {
			_ = send(wsOut{Type: "error", Message: "unknown message"})
			continue
		}
		if !canWrite.Load() {
			_ = send(wsOut{Type: "error", Message: "You do not have the " + string(rbac.ConsoleWrite) + " permission on this server."})
			continue
		}
		if err := s.d.Instances.SendCommand(ctx, inst.ID, msg.Line); err != nil {
			text := err.Error()
			var he interface{ GetStatus() int }
			if errors.As(s.instErr(err), &he) && he.GetStatus() >= 500 {
				text = "The command could not be sent."
			}
			_ = send(wsOut{Type: "error", Message: text})
			continue
		}
		s.audit(ctx, "instance.command", "instance:"+inst.ID, map[string]any{"command": msg.Line})
	}
}
