// SPDX-License-Identifier: AGPL-3.0-or-later

package helper

import (
	"context"

	"github.com/azzzooiho/hearthkeep/internal/zram"
)

// MemoryRequest turns the machine's compressed memory on or off. There is
// nothing else to ask for: the size and everything else is fixed.
type MemoryRequest struct {
	On bool `json:"on"`
}

// MemoryState says whether the machine compresses memory.
type MemoryState struct {
	On bool `json:"on"`
	// Ours is false when another program set it up.
	Ours bool `json:"ours"`
}

// Memory reads whether the machine compresses memory.
func (h *Helper) Memory() (MemoryState, error) {
	on, ours, err := zram.State(h.Root)
	return MemoryState{On: on, Ours: ours}, err
}

// SetMemory turns compressed memory on or off, now and at every start of the
// machine. The work is done by hearthkeep-zram.service.
func (h *Helper) SetMemory(ctx context.Context, r MemoryRequest) (MemoryState, error) {
	s, err := h.Memory()
	if err != nil {
		return s, err
	}
	if s.On && !s.Ours {
		return s, userErrorf("another program on this machine already takes care of compressed memory, so Hearthkeep leaves it alone")
	}
	h.Log.Info("compressed memory", "on", r.On)
	systemctl := func(args ...string) error {
		_, err := h.Sys.Command(ctx, "systemctl", append(args, zram.Unit)...)
		return err
	}
	_ = systemctl("reset-failed")
	if r.On {
		if err := systemctl("start"); err != nil {
			h.Log.Error("turn on compressed memory", "err", err)
			return s, userErrorf("this machine does not allow it. \"journalctl -u hearthkeep-zram\" on the machine says why")
		}
		if err := systemctl("enable", "--quiet"); err != nil {
			return s, err
		}
		return h.Memory()
	}
	if s.On {
		// Stopping does nothing unless the service counts as started. It does
		// not after a failed try, or when it was turned on by hand.
		if err := systemctl("start"); err != nil {
			return s, err
		}
		stopErr := systemctl("stop")
		if s, err = h.Memory(); err != nil {
			return s, err
		}
		if s.On {
			h.Log.Error("turn off compressed memory", "err", stopErr)
			_ = systemctl("reset-failed")
			_ = systemctl("start")
			return s, userErrorf("there is not enough free memory to turn it off right now. Stop a game server and try again")
		}
	}
	if err := systemctl("disable", "--quiet"); err != nil {
		return s, err
	}
	return s, nil
}
