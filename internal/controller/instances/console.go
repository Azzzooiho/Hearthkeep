// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"connectrpc.com/connect"

	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
)

// ConsoleLine is one line of console output.
type ConsoleLine struct {
	Time time.Time
	// Stream is "stdout", "stderr", "stdin" (commands typed in the panel)
	// or "panel" (messages from the panel itself).
	Stream string
	Text   string
}

func streamName(s agentv1.ConsoleStream) string {
	switch s {
	case agentv1.ConsoleStream_CONSOLE_STREAM_STDERR:
		return "stderr"
	case agentv1.ConsoleStream_CONSOLE_STREAM_STDIN:
		return "stdin"
	case agentv1.ConsoleStream_CONSOLE_STREAM_PANEL:
		return "panel"
	default:
		return "stdout"
	}
}

// maxCommandLen bounds a console command.
const maxCommandLen = 4096

// FollowConsole sends the last history lines and then new lines to fn
// until ctx ends or fn fails. The console keeps working across restarts
// of the game: lines from install tasks and the panel appear too.
func (m *Manager) FollowConsole(ctx context.Context, id string, history int, fn func([]ConsoleLine) error) error {
	if _, err := m.Get(ctx, id); err != nil {
		return err
	}
	stream, err := m.d.Agent.AttachConsole(ctx, connect.NewRequest(&agentv1.AttachConsoleRequest{InstanceId: id, History: uint32(max(0, history))})) //nolint:gosec // bounded
	if err != nil {
		return fmt.Errorf("%w: %w", ErrAgent, err)
	}
	defer func() { _ = stream.Close() }()
	for stream.Receive() {
		in := stream.Msg().GetLines()
		out := make([]ConsoleLine, len(in))
		for i, l := range in {
			out[i] = ConsoleLine{Time: time.UnixMilli(l.GetTimeUnixMs()), Stream: streamName(l.GetStream()), Text: l.GetText()}
		}
		if err := fn(out); err != nil {
			return err
		}
	}
	if ctx.Err() != nil {
		return nil
	}
	return stream.Err()
}

// SendCommand sends a console command to the running game, by stdin or
// RCON as the template says.
func (m *Manager) SendCommand(ctx context.Context, id, line string) error {
	line = strings.TrimRight(line, "\r\n")
	if line == "" || len(line) > maxCommandLen || strings.ContainsAny(line, "\r\n") || !utf8.ValidString(line) {
		return fmt.Errorf("%w: a command is one line of up to %d characters", ErrInvalid, maxCommandLen)
	}
	in, err := m.Get(ctx, id)
	if err != nil {
		return err
	}
	t, err := m.Template(in)
	if err != nil {
		return err
	}
	l := m.get(id)
	m.mu.Lock()
	isRunning := running(l.rt)
	m.mu.Unlock()
	if !isRunning {
		return fmt.Errorf("%w: the server is not running", ErrState)
	}
	if t.Console.Input == "none" {
		return fmt.Errorf("%w: this game has no console to send commands to", ErrState)
	}
	m.noteCommand(id, t.Lifecycle.Stop.Command, line)
	if t.Console.Input == "rcon" {
		m.consoleLines(ctx, id, agentv1.ConsoleStream_CONSOLE_STREAM_STDIN, line)
		out, err := m.rcon(ctx, in, t, line)
		if err != nil {
			return fmt.Errorf("%w: %w", ErrAgent, err)
		}
		if out = strings.TrimRight(out, "\r\n"); out != "" {
			m.consoleLines(ctx, id, agentv1.ConsoleStream_CONSOLE_STREAM_STDOUT, strings.Split(out, "\n")...)
		}
		return nil
	}
	if _, err := m.d.Agent.SendInput(ctx, connect.NewRequest(&agentv1.SendInputRequest{InstanceId: id, Line: line})); err != nil {
		return fmt.Errorf("%w: %w", ErrAgent, err)
	}
	return nil
}

// Players returns the last player list, or nil when unknown.
func (m *Manager) Players(id string) *Players {
	m.mu.Lock()
	defer m.mu.Unlock()
	l := m.live[id]
	if l == nil || !l.ready || l.players == nil {
		return nil
	}
	p := *l.players
	return &p
}

// HostAddresses returns the node's LAN addresses, for the port forwarding
// help.
func (m *Manager) HostAddresses(ctx context.Context) []string {
	res, err := m.d.Agent.GetHostInfo(ctx, connect.NewRequest(&agentv1.GetHostInfoRequest{}))
	if err != nil {
		return []string{}
	}
	if a := res.Msg.GetHost().GetIpAddresses(); a != nil {
		return a
	}
	return []string{}
}
