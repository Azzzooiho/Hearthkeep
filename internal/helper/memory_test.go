// SPDX-License-Identifier: AGPL-3.0-or-later

package helper

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompressedMemory(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	r.h.Root = t.TempDir()
	put := func(p, v string) {
		p = filepath.Join(r.h.Root, p)
		if err := errors.Join(os.MkdirAll(filepath.Dir(p), 0o750), os.WriteFile(p, []byte(v), 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	// set is what the service does to the machine.
	set := func(on bool) {
		if !on {
			put("proc/swaps", "Filename Type Size Used Priority\n")
			_ = os.Remove(filepath.Join(r.h.Root, "run/hearthkeep-zram"))
			return
		}
		put("proc/swaps", "Filename Type Size Used Priority\n/dev/zram1 partition 8 0 100\n")
		put("run/hearthkeep-zram", "1")
	}
	set(false)
	var calls []string
	var startErr error
	full := false
	r.sys.command = func(_ context.Context, name string, args ...string) (string, error) {
		calls = append(calls, args[0])
		if name != "systemctl" || args[len(args)-1] != "hearthkeep-zram.service" {
			t.Fatalf("ran %s %v", name, args)
		}
		switch {
		case args[0] == "start" && startErr != nil:
			return "", startErr
		case args[0] == "start":
			set(true)
		case args[0] == "stop" && !full:
			set(false)
		}
		return "", nil
	}
	try := func(on bool, wantOn bool, want, message string) {
		t.Helper()
		calls = nil
		s, err := r.h.SetMemory(ctx, MemoryRequest{On: on})
		if s.On != wantOn || strings.Join(calls, " ") != want {
			t.Fatalf("%+v, ran %v", s, calls)
		}
		if (err == nil) != (message == "") || err != nil && !strings.Contains(err.Error(), message) {
			t.Fatalf("error %v", err)
		}
	}
	try(true, true, "reset-failed start enable", "")
	full = true
	try(false, true, "reset-failed start stop reset-failed start", "not enough free memory")
	full = false
	try(false, false, "reset-failed start stop disable", "")
	try(false, false, "reset-failed disable", "")
	startErr = errors.New("exit status 1")
	try(true, false, "reset-failed start", "does not allow it")
	put("proc/swaps", "Filename Type Size Used Priority\n/dev/zram0 partition 8 0 100\n")
	try(true, true, "", "another program")
	try(false, true, "", "another program")
}
