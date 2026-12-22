// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/say"

	"connectrpc.com/connect"

	"github.com/azzzooiho/hearthkeep/images"
	"github.com/azzzooiho/hearthkeep/internal/controller/installers/steamcmd"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
)

// Prompt is a question an install is waiting on, such as a Steam Guard code.
type Prompt struct {
	Kind    string
	Message string
	Since   time.Time
}

// PromptSteamGuard asks for a Steam Guard code.
const PromptSteamGuard = "steamGuard"

// ErrNoPrompt means the instance is not waiting for an answer.
var ErrNoPrompt = say.New("the server is not waiting for an answer")

// AnswerPrompt gives the waiting install its answer.
func (m *Manager) AnswerPrompt(_ context.Context, id, answer string) error {
	answer = strings.TrimSpace(answer)
	if answer == "" || len(answer) > 64 || strings.ContainsAny(answer, "\r\n") {
		return say.Errorf("%w: enter the code Steam sent you", ErrInvalid)
	}
	l := m.get(id)
	m.mu.Lock()
	defer m.mu.Unlock()
	if l.prompt == nil || l.answer == nil {
		return ErrNoPrompt
	}
	select {
	case l.answer <- answer:
		l.prompt = nil
		return nil
	default:
		return ErrNoPrompt
	}
}

// ask shows a prompt on the instance and waits for AnswerPrompt.
func (m *Manager) ask(ctx context.Context, id, kind, message string) (string, error) {
	l := m.get(id)
	ch := make(chan string, 1)
	m.mu.Lock()
	l.prompt = &Prompt{Kind: kind, Message: message, Since: time.Now()}
	l.answer = ch
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		if l.answer == ch {
			l.prompt, l.answer = nil, nil
		}
		m.mu.Unlock()
	}()
	select {
	case a := <-ch:
		return a, nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// steamProfile is the agent folder that keeps one login's SteamCMD state,
// so Steam remembers the machine and rarely asks for a code again.
func steamProfile(account int64) string {
	if account == 0 {
		return "anonymous"
	}
	return "acct-" + strconv.FormatInt(account, 10)
}

// SteamAccountRef is how a steamAccount setting names an account.
func SteamAccountRef(v any) int64 {
	s, _ := v.(string)
	id, err := strconv.ParseInt(s, 10, 64)
	if err != nil || id <= 0 {
		return 0
	}
	return id
}

// steamInstall downloads a template's server with SteamCMD.
func (m *Manager) steamInstall(ctx context.Context, in store.Instance, t *templates.Template, vals map[string]any, ops *installOps) (map[string]string, error) {
	st := t.Steam
	req := steamcmd.Request{App: st.App, Platform: st.Platform, Validate: st.Validate}
	if st.BetaSetting != "" {
		req.Beta = templates.Format(vals[st.BetaSetting])
	}
	var account int64
	if st.AccountSetting != "" {
		account = SteamAccountRef(vals[st.AccountSetting])
		if account == 0 {
			return m.steamUploaded(ctx, in, t)
		}
		if m.d.Box == nil {
			return nil, say.New("saved Steam accounts are not available")
		}
		a, err := m.d.Store.SteamAccount(ctx, account)
		if errors.Is(err, store.ErrNotFound) {
			return nil, say.New("the Steam account chosen in Settings was removed; choose another one")
		}
		if err != nil {
			return nil, err
		}
		pw, err := m.d.Box.Open(a.Sealed, store.SteamAAD(a.ID))
		if err != nil {
			return nil, say.New("the saved Steam password cannot be read; enter it again on the Steam accounts page")
		}
		req.Username, req.Password = a.Username, string(pw)
		ops.Log("Logging in to Steam as " + a.Username + ".")
	}

	image := images.Resolve("hearthkeep/steamcmd")
	if err := m.pullImage(ctx, in.ID, image); err != nil {
		return nil, err
	}
	var redact []string
	if req.Password != "" {
		redact = []string{req.Password}
	}
	sess, err := m.openTask(ctx, in.ID, &agentv1.RunTaskRequest{
		InstanceId:     in.ID,
		Image:          image,
		MemoryBytes:    2 << 30,
		TimeoutSeconds: 7 * 60 * 60, // the download timeout plus time to log in
		SteamProfile:   steamProfile(account),
		Stdin:          true,
		Redact:         redact,
	})
	if err != nil {
		return nil, err
	}
	defer sess.close()
	asker := func(ctx context.Context, msg string) (string, error) {
		ops.Log("Steam wants a Steam Guard code: open the server page and enter it there.")
		return m.ask(ctx, in.ID, PromptSteamGuard, msg)
	}
	err = steamcmd.Run(ctx, sess, req, ops.Log, asker)
	if account != 0 && !errors.Is(err, steamcmd.ErrLogin) {
		if terr := m.d.Store.TouchSteamAccount(context.WithoutCancel(ctx), account, time.Now()); terr != nil {
			m.d.Log.Warn("record Steam account use", "err", terr)
		}
	}
	if err != nil {
		return nil, err
	}
	if len(st.Remove) > 0 {
		if err := ops.Delete(ctx, st.Remove...); err != nil {
			return nil, say.Errorf("remove files after the download: %w", err)
		}
	}
	return map[string]string{"version": "steam", "steamApp": strconv.Itoa(st.App)}, nil
}

// steamUploaded handles a Steam template with no account chosen: the files
// must have been uploaded.
func (m *Manager) steamUploaded(ctx context.Context, in store.Instance, t *templates.Template) (map[string]string, error) {
	if t.Upload == nil {
		return nil, say.New("choose the Steam account to download with in Settings")
	}
	for _, p := range t.Upload.Requires {
		ok, err := m.exists(ctx, in.ID, p)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, say.Errorf("no Steam account is chosen in Settings and %s was not uploaded. Choose a Steam account that owns the game, or upload the server files first", p)
		}
	}
	m.panel(ctx, in.ID, "No Steam account chosen: using the uploaded server files.")
	return map[string]string{"version": "uploaded"}, nil
}

// taskSession runs an agent task with input, as a steamcmd.Session.
type taskSession struct {
	m      *Manager
	id     string
	lines  chan string
	cancel context.CancelFunc
	done   chan struct{}
	once   sync.Once
}

func (m *Manager) openTask(ctx context.Context, id string, req *agentv1.RunTaskRequest) (*taskSession, error) {
	ctx, cancel := context.WithCancel(ctx)
	stream, err := m.d.Agent.RunTask(ctx, connect.NewRequest(req))
	if err != nil {
		cancel()
		return nil, err
	}
	s := &taskSession{m: m, id: id, lines: make(chan string, 256), cancel: cancel, done: make(chan struct{})}
	go func() {
		defer close(s.done)
		defer close(s.lines)
		defer func() { _ = stream.Close() }()
		for stream.Receive() {
			msg := stream.Msg()
			texts := make([]string, 0, len(msg.GetLines()))
			for _, l := range msg.GetLines() {
				texts = append(texts, l.GetText())
				if p := steamProgress(l.GetText()); p != nil {
					m.setProgress(id, p)
				}
			}
			if len(texts) > 0 {
				m.consoleLines(ctx, id, agentv1.ConsoleStream_CONSOLE_STREAM_STDOUT, texts...)
			}
			for _, t := range texts {
				select {
				case s.lines <- t:
				case <-ctx.Done():
					return
				}
			}
		}
		if err := stream.Err(); err != nil && ctx.Err() == nil {
			m.d.Log.Warn("task stream ended", "instance", id, "err", err)
		}
	}()
	return s, nil
}

func (s *taskSession) Send(ctx context.Context, line string, redact ...string) error {
	_, err := s.m.d.Agent.SendTaskInput(ctx, connect.NewRequest(&agentv1.SendTaskInputRequest{
		InstanceId: s.id, Data: line, Redact: redact,
	}))
	return err
}

func (s *taskSession) Lines() <-chan string { return s.lines }

func (s *taskSession) close() {
	s.once.Do(func() {
		s.cancel()
		<-s.done
	})
}

// SteamProfile returns the agent folder name for an account's SteamCMD state.
func SteamProfile(account int64) string { return steamProfile(account) }
