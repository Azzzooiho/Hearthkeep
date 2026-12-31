// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"time"

	"connectrpc.com/connect"

	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
)

// Progress is how far a start or a download is.
type Progress struct {
	Label string
	// Step and Steps place the stage among all of them; 0 when unknown.
	Step, Steps int
	// Done and Total count things such as mods; Total is 0 when unknown.
	Done, Total int
	// Percent is 0 to 100, or -1 when unknown.
	Percent int
}

// stageTracker follows a start through its template's stages.
type stageTracker struct {
	stages []templates.Stage
	cur    int // index of the current stage, -1 before the first
	p      Progress
}

func newStageTracker(stages []templates.Stage) *stageTracker {
	return &stageTracker{stages: stages, cur: -1}
}

// line handles a console line and reports whether the progress changed.
// Stages only move forward: a line of an earlier one is ignored.
func (s *stageTracker) line(text string) bool {
	for i := len(s.stages) - 1; i >= max(s.cur, 0); i-- {
		st := s.stages[i]
		re := compiled(st.Pattern)
		m := re.FindStringSubmatch(text)
		if m == nil {
			continue
		}
		if i != s.cur {
			s.cur = i
			s.p = Progress{Label: st.Label, Step: i + 1, Steps: len(s.stages), Percent: -1}
		}
		num := func(name string, to *int) {
			if n, err := strconv.Atoi(group(re, m, name)); err == nil && n >= 0 {
				*to = n
			}
		}
		num("done", &s.p.Done)
		num("total", &s.p.Total)
		num("percent", &s.p.Percent)
		s.p.Percent = min(s.p.Percent, 100)
		return true
	}
	if s.cur >= 0 {
		if c := s.stages[s.cur].Count; c != "" && compiled(c).MatchString(text) {
			s.p.Done++
			if s.p.Total > 0 {
				s.p.Done = min(s.p.Done, s.p.Total)
			}
			return true
		}
	}
	return false
}

func (m *Manager) setProgress(id string, p *Progress) {
	l := m.get(id)
	m.mu.Lock()
	l.progress = p
	m.mu.Unlock()
}

// maxNotices bounds how many minor problems of a start are shown.
const maxNotices = 5

// noteMinor remembers a problem that does not stop the server, such as a
// plugin that was left out.
func (m *Manager) noteMinor(id string, t *templates.Template, text string) {
	for _, p := range t.Problems {
		if !p.Minor {
			continue
		}
		title, fix, ok := p.Match(text)
		if !ok {
			continue
		}
		n := store.Problem{Title: title, Fix: fix}
		l := m.get(id)
		m.mu.Lock()
		if len(l.notices) < maxNotices && !slices.Contains(l.notices, n) {
			l.notices = append(l.notices, n)
		}
		m.mu.Unlock()
		return
	}
}

// loadProblems reads why servers crashed before the panel restarted.
func (m *Manager) loadProblems(ctx context.Context) {
	runs, err := m.d.Store.Runs(ctx)
	if err != nil {
		m.d.Log.Error("read last runs", "err", err)
		return
	}
	for id, r := range runs {
		if r.Problem != nil {
			l := m.get(id)
			m.mu.Lock()
			l.problem = r.Problem
			m.mu.Unlock()
		}
	}
}

const (
	// explainLines is how much of the console is searched for the cause of
	// a crash.
	explainLines = 1000
	// explainWait lets the last lines of a crash arrive.
	explainWait = 500 * time.Millisecond
)

// explainCrash looks for a known cause in the console of a run that ended
// unexpectedly and shows it.
func (m *Manager) explainCrash(ctx context.Context, in store.Instance, rt *agentv1.InstanceRuntime) {
	p := templates.OutOfMemory
	title, fix, ok := p.Title, p.Fix, rt.GetOomKilled()
	if !ok {
		t, err := m.Template(in)
		if err != nil {
			return
		}
		time.Sleep(explainWait)
		lines, err := m.runLines(ctx, in.ID, rt.GetStartedAtUnix())
		if err != nil {
			m.d.Log.Debug("read console after a crash", "instance", in.ID, "err", err)
			return
		}
		if title, fix, ok = t.Explain(lines); !ok {
			return
		}
		if title == p.Title {
			m.storeMemory(ctx, in.ID, nil, true) // Java itself ran out
		}
	}
	m.setProblem(ctx, in.ID, rt.GetStartedAtUnix(), store.Problem{Title: title, Fix: fix})
}

func (m *Manager) setProblem(ctx context.Context, id string, startedAt int64, p store.Problem) {
	if startedAt != 0 {
		if err := m.d.Store.SetRunProblem(ctx, id, time.Unix(startedAt, 0), p); err != nil {
			m.d.Log.Error("record crash cause", "instance", id, "err", err)
		}
	}
	l := m.get(id)
	m.mu.Lock()
	// A newer run may have begun while the console was read.
	stale := startedAt != 0 && l.rt.GetStartedAtUnix() != startedAt
	if !stale {
		l.problem = &p
	}
	m.mu.Unlock()
	if !stale {
		m.panel(ctx, id, p.Title+". "+p.Fix)
	}
}

// runLines returns the game's own last console lines since startedAt.
func (m *Manager) runLines(ctx context.Context, id string, startedAt int64) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	stream, err := m.d.Agent.AttachConsole(ctx, connect.NewRequest(&agentv1.AttachConsoleRequest{InstanceId: id, History: explainLines}))
	if err != nil {
		return nil, err
	}
	defer func() { _ = stream.Close() }()
	// The first message is the history.
	if !stream.Receive() {
		return nil, stream.Err()
	}
	var out []string
	for _, l := range stream.Msg().GetLines() {
		if l.GetTimeUnixMs() >= startedAt*1000 && gameLine(l) {
			out = append(out, l.GetText())
		}
	}
	return out, nil
}

// gameLine says whether the game printed a line, not the panel or a user.
func gameLine(l *agentv1.ConsoleLine) bool {
	return l.GetStream() != agentv1.ConsoleStream_CONSOLE_STREAM_PANEL && l.GetStream() != agentv1.ConsoleStream_CONSOLE_STREAM_STDIN
}

// Resources says what a server may use, used and stores.
type Resources struct {
	// MemoryLimit is the most memory the server may use, 0 for no limit.
	MemoryLimit int64
	// Run is the current or last run, or nil.
	Run *store.Run
	// DiskBytes is the size of the server's files, or -1 when it could not
	// be read.
	DiskBytes int64
	// Compressed is the machine's compressed memory, or nil for games that
	// do not offer it.
	Compressed *CompressedMemory
}

type diskUse struct {
	bytes int64
	at    time.Time
}

// diskUseAge is how long a server's measured size is shown again.
const diskUseAge = time.Minute

// Resources tells what a server may use and used in its last run.
func (m *Manager) Resources(ctx context.Context, id string) (Resources, error) {
	in, t, err := m.getWithTemplate(ctx, id)
	if err != nil {
		return Resources{}, err
	}
	out := Resources{MemoryLimit: t.MemoryLimitBytes(t.WithDefaults(in.Settings)), DiskBytes: -1}
	if t.Runtime.Memory.Compress {
		c := m.compressedMemory(ctx)
		out.Compressed = &c
	}
	switch r, err := m.d.Store.LastRun(ctx, id); {
	case err == nil:
		out.Run = &r
	case !errors.Is(err, store.ErrNotFound):
		return out, err
	}
	l := m.get(id)
	// One measurement at a time per server: large ones take a while.
	l.diskMu.Lock()
	defer l.diskMu.Unlock()
	if l.disk != nil && time.Since(l.disk.at) < diskUseAge {
		out.DiskBytes = l.disk.bytes
		return out, nil
	}
	res, err := m.d.Agent.GetDiskUsage(ctx, connect.NewRequest(&agentv1.GetDiskUsageRequest{InstanceId: id}))
	if err != nil {
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
		m.d.Log.Warn("measure files", "instance", id, "err", err)
		return out, nil
	}
	out.DiskBytes = int64(res.Msg.GetBytes()) //nolint:gosec // disk sizes fit int64
	l.disk = &diskUse{bytes: out.DiskBytes, at: time.Now()}
	return out, nil
}

// storePeak stores the peaks of a run so far.
func (m *Manager) storePeak(ctx context.Context, id string, mem uint64, cpu float64) {
	if err := m.d.Store.RunPeak(ctx, id, int64(mem), cpu); err != nil { //nolint:gosec // memory fits int64
		m.d.Log.Warn("store peak use", "instance", id, "err", err)
	}
}

var steamProgressRe = regexp.MustCompile(`^\s*Update state \(0x[0-9a-fA-F]+\) ([a-z ]+), progress: ([0-9.]+)`)

// steamProgress reads SteamCMD's download lines, such as
// " Update state (0x61) downloading, progress: 12.34 (123 / 456)".
func steamProgress(text string) *Progress {
	m := steamProgressRe.FindStringSubmatch(text)
	if m == nil {
		return nil
	}
	label := "Downloading the game"
	switch m[1] {
	case "downloading":
	case "verifying install", "validating":
		label = "Checking the game's files"
	case "preallocating", "reconfiguring":
		label = "Preparing the download"
	case "committing":
		label = "Installing the download"
	default:
		return nil
	}
	pct, _ := strconv.ParseFloat(m[2], 64)
	return &Progress{Label: label, Percent: min(max(int(pct), 0), 100)}
}
