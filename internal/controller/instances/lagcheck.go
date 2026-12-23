// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

// "Why is it lagging?": spark watches the server for half a minute and
// writes what it saw to a file in the server's folder. The panel reads that
// file itself. Nothing is sent to spark's website; without
// "--save-to-file" the command would do that.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strings"
	"time"

	"connectrpc.com/connect"

	"github.com/azzzooiho/hearthkeep/internal/controller/lag"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
	"github.com/azzzooiho/hearthkeep/internal/say"
	"github.com/azzzooiho/hearthkeep/internal/spark"
)

const (
	profileSuffix = ".sparkprofile"
	// profileWait is how long spark may take to write its file. A server
	// that lags badly needs a while.
	profileWait = 90 * time.Second
)

// lagSeconds is how long spark watches, and lagPoll how often the panel
// looks for the file. Tests make them shorter.
var (
	lagSeconds = 30
	lagPoll    = time.Second
)

// LagStatus is the state of the lag finder on a server.
type LagStatus struct {
	Tool ToolStatus
	// Until is when the running check has seen enough, or nil.
	Until *time.Time
	// Error is why the last check failed.
	Error error
	At    time.Time
	// Report is the last answer, or nil.
	Report *lag.Report
	File   string
}

type lagRun struct {
	until time.Time
	busy  bool
	err   error
}

// Lag returns the last answer and whether a check is running.
func (m *Manager) Lag(ctx context.Context, id string) (LagStatus, error) {
	in, _, err := m.getWithTemplate(ctx, id)
	if err != nil {
		return LagStatus{}, err
	}
	var st LagStatus
	if st.Tool, err = m.toolStatus(ctx, in, toolSpark); err != nil {
		return st, err
	}
	m.mu.Lock()
	if r := m.lagRuns[id]; r != nil {
		if r.busy {
			until := r.until
			st.Until = &until
		}
		st.Error = r.err
	}
	m.mu.Unlock()
	last, err := m.d.Store.LagReport(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return st, nil
	}
	if err != nil {
		return st, err
	}
	var rep lag.Report
	if err := json.Unmarshal(last.Report, &rep); err != nil {
		return st, err
	}
	st.At, st.Report, st.File = last.At, &rep, last.File
	return st, nil
}

// CheckLag starts looking for the cause of lag. The answer is in Lag about
// half a minute later.
func (m *Manager) CheckLag(ctx context.Context, id string) error {
	in, _, err := m.getWithTemplate(ctx, id)
	if err != nil {
		return err
	}
	tool, err := m.toolStatus(ctx, in, toolSpark)
	switch {
	case err != nil:
		return err
	case !tool.Supported:
		return errNoTool(tool)
	case !tool.Installed:
		return say.Errorf("%w: add spark first", ErrState)
	case tool.Restart:
		return errToolRestart(toolSpark)
	case !m.isReady(id):
		return say.Errorf("%w: start the server first. Lag can only be measured while it runs", ErrState)
	}
	m.mu.Lock()
	if r := m.lagRuns[id]; r != nil && r.busy {
		m.mu.Unlock()
		return say.Errorf("%w: the panel is already looking", ErrState)
	}
	run := &lagRun{busy: true, until: time.Now().Add(time.Duration(lagSeconds) * time.Second)}
	m.lagRuns[id] = run
	bg := m.ctx
	m.mu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(bg, time.Duration(lagSeconds)*time.Second+2*profileWait)
		defer cancel()
		err := m.checkLag(ctx, in)
		if err != nil {
			m.d.Log.Warn("lag check", "instance", id, "err", err)
		}
		m.mu.Lock()
		run.busy, run.err = false, err
		m.mu.Unlock()
	}()
	return nil
}

// profiles lists the profile files on a server, by path.
func (m *Manager) profiles(ctx context.Context, in store.Instance) (map[string]FileInfo, error) {
	out := map[string]FileInfo{}
	list, err := m.ListFiles(ctx, in.ID, pluginDir(in, "spark", "spark"))
	if errors.Is(err, ErrFileMissing) {
		return out, nil
	}
	for _, f := range list {
		if !f.IsDir && strings.HasSuffix(f.Name, profileSuffix) {
			out[f.Path] = f
		}
	}
	return out, err
}

func (m *Manager) hostInfo(ctx context.Context) *agentv1.HostInfo {
	res, err := m.d.Agent.GetHostInfo(ctx, connect.NewRequest(&agentv1.GetHostInfoRequest{}))
	if err != nil {
		return &agentv1.HostInfo{}
	}
	return res.Msg.GetHost()
}

func (m *Manager) checkLag(ctx context.Context, in store.Instance) error {
	id := in.ID
	before, err := m.profiles(ctx, in)
	if err != nil {
		return err
	}
	start := m.hostInfo(ctx)
	if err := m.SendCommand(ctx, id, fmt.Sprintf("spark profiler start --timeout %d --save-to-file", lagSeconds)); err != nil {
		return err
	}
	if !sleepFor(ctx, time.Duration(lagSeconds)*time.Second) {
		return ctx.Err()
	}
	end := m.hostInfo(ctx)
	around := lag.Around{Pregen: m.pregenOn(id)}
	if all := end.GetCpuTicks() - start.GetCpuTicks(); start.GetCpuTicks() > 0 && end.GetCpuTicks() > start.GetCpuTicks() {
		around.Steal = float64(end.GetCpuStealTicks()-start.GetCpuStealTicks()) / float64(all)
	}
	file, err := m.newProfile(ctx, in, before)
	if err != nil {
		return err
	}
	b, err := m.readUpTo(ctx, id, file, spark.MaxFile)
	if err != nil {
		return err
	}
	p, err := spark.Parse(b)
	if err != nil {
		return say.Errorf("%w: the panel cannot read what this version of spark wrote", ErrInvalid)
	}
	rep, err := json.Marshal(lag.Analyse(p, around))
	if err != nil {
		return err
	}
	last, err := m.d.Store.LagReport(ctx, id)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	if err := m.d.Store.SetLagReport(ctx, id, store.LagReport{At: time.Now(), Report: rep, File: file}); err != nil {
		return err
	}
	if last.File != "" && last.File != file {
		if err := m.DeleteFiles(ctx, id, []string{last.File}); err != nil && !errors.Is(err, ErrFileMissing) {
			m.d.Log.Debug("delete old profile", "instance", id, "err", err)
		}
	}
	return nil
}

// newProfile waits for a file that was not there before and is complete.
func (m *Manager) newProfile(ctx context.Context, in store.Instance, before map[string]FileInfo) (string, error) {
	deadline := time.Now().Add(profileWait)
	sizes := map[string]int64{}
	for time.Now().Before(deadline) {
		if !m.isReady(in.ID) {
			return "", say.Errorf("%w: the server stopped before spark was done", ErrState)
		}
		now, err := m.profiles(ctx, in)
		if err != nil {
			return "", err
		}
		for p, f := range now {
			if _, old := before[p]; old {
				continue
			}
			if f.Size > 0 && sizes[p] == f.Size { // it stopped growing
				return p, nil
			}
			sizes[p] = f.Size
		}
		if !sleepFor(ctx, lagPoll) {
			return "", ctx.Err()
		}
	}
	return "", say.Errorf("%w: spark gave no answer. Look in the console for the reason, then try again", ErrState)
}

// LagFile is the raw report's path in the server's folder.
func (m *Manager) LagFile(ctx context.Context, id string) (string, error) {
	r, err := m.d.Store.LagReport(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return "", ErrFileMissing
	}
	if err != nil {
		return "", err
	}
	if path.Ext(r.File) != profileSuffix {
		return "", ErrFileMissing
	}
	return r.File, nil
}
