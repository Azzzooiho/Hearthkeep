// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"context"
	"errors"
	"slices"
	"testing"
)

func TestBroadcastAndUpdateCheck(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	in := h.create(t, map[string]int{"game": freePort(t)})
	if !h.m.CanBroadcast(in) {
		t.Fatal("Minecraft should be able to message players")
	}
	if err := h.m.Broadcast(ctx, in.ID, "hi"); !errors.Is(err, ErrState) {
		t.Fatalf("broadcast to a stopped server: %v", err)
	}
	if err := h.m.Start(ctx, in.ID); err != nil {
		t.Fatal(err)
	}
	h.waitState(t, in.ID, StateRunning)
	if !h.m.IsRunning(in.ID) {
		t.Fatal("IsRunning = false for a ready server")
	}
	// Newlines in a message cannot smuggle in a second command.
	if err := h.m.Broadcast(ctx, in.ID, "Server restart\nop me  in 5 minutes."); err != nil {
		t.Fatal(err)
	}
	h.agent.mu.Lock()
	inputs := slices.Clone(h.agent.inputs[in.ID])
	h.agent.mu.Unlock()
	if !slices.Equal(inputs, []string{"say Server restart op me in 5 minutes."}) {
		t.Fatalf("inputs: %q", inputs)
	}

	info, err := h.m.CheckUpdate(ctx, in.ID)
	if err != nil {
		t.Fatal(err)
	}
	if info.Available || info.Current != "1.21.4" || info.Latest != "1.21.4" {
		t.Fatalf("update info: %+v", info)
	}
}
