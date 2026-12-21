// SPDX-License-Identifier: AGPL-3.0-or-later

// Package helper is Hearthkeep's small privileged service. The panel never
// runs as root; the few jobs that need root are done here, asked for over
// a Unix socket that only the panel's group can open.
//
// The jobs are fixed and typed. Nothing the panel sends is ever run as a
// command, used as a path or trusted as "already checked": a version number
// is validated, and files are copied to a root-only folder and verified
// there before use.
package helper

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"
)

// Locations on an installed system.
const (
	SocketPath = "/run/hearthkeep/helper.sock"
	StateDir   = "/var/lib/hearthkeep-helper"
	// StagingDir, inside the panel's data folder, is where the panel puts
	// a downloaded release: updates/<version>/.
	StagingDir = "updates"
)

// Phases of an update.
const (
	PhaseIdle       = "idle"
	PhaseQueued     = "queued"
	PhaseInstalling = "installing"
	PhaseChecking   = "checking"
	PhaseRolling    = "rolling-back"
	PhaseDone       = "done"
	PhaseRolledBack = "rolled-back"
	PhaseFailed     = "failed"
)

// State is the progress or the result of the last update. It is kept on
// disk so it survives restarts of the panel, the helper and the machine.
type State struct {
	Phase string `json:"phase"`
	From  string `json:"from,omitempty"`
	To    string `json:"to,omitempty"`
	// Error says in plain words why the update did not go through.
	Error string `json:"error,omitempty"`
	// Log is the end of the new version's log when it failed to start.
	Log        string    `json:"log,omitempty"`
	StartedAt  time.Time `json:"startedAt,omitzero"`
	FinishedAt time.Time `json:"finishedAt,omitzero"`
}

// Active reports whether an update is under way.
func (s State) Active() bool {
	switch s.Phase {
	case PhaseQueued, PhaseInstalling, PhaseChecking, PhaseRolling:
		return true
	}
	return false
}

// Status is what the panel can ask for.
type Status struct {
	State State `json:"state"`
	// RollbackReady is true when the package of the installed version is
	// kept, so a failed update can be undone.
	RollbackReady bool `json:"rollbackReady"`
}

// UpdateRequest asks for the staged release of Version to be installed.
type UpdateRequest struct {
	Version string `json:"version"`
	// Previous is the installed version, staged too because the helper has
	// no copy of its package. Usually empty.
	Previous string `json:"previous,omitempty"`
}

type errorBody struct {
	Error string `json:"error"`
}

func (h *Helper) statePath() string { return filepath.Join(h.Dir, "state.json") }

func (h *Helper) readState() (State, error) {
	b, err := os.ReadFile(h.statePath())
	if errors.Is(err, os.ErrNotExist) {
		return State{Phase: PhaseIdle}, nil
	}
	if err != nil {
		return State{}, err
	}
	var s State
	if err := json.Unmarshal(b, &s); err != nil {
		return State{}, err
	}
	return s, nil
}

func (h *Helper) writeState(s State) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return writeSynced(h.statePath(), b)
}

// writeSynced replaces path in one step, so a power cut leaves either the
// old or the new content.
func writeSynced(path string, b []byte) error {
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600) //nolint:gosec // the helper's own folder
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		_ = os.Remove(tmp)
	}
	return err
}
