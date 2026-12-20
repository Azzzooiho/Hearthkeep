// SPDX-License-Identifier: AGPL-3.0-or-later

package steamcmd

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeSteam answers typed commands like SteamCMD does.
type fakeSteam struct {
	mu     sync.Mutex
	sent   []string
	redact []string
	out    chan string
	// answer returns the output for a command, or nil.
	answer func(cmd string) []string
}

func newFake(answer func(string) []string) *fakeSteam {
	f := &fakeSteam{out: make(chan string, 100), answer: answer}
	f.out <- "Redirecting stderr to '/steam/Steam/logs/stderr.txt'"
	f.out <- "Loading Steam API...OK"
	f.out <- "Steam>"
	return f
}

func (f *fakeSteam) Send(_ context.Context, line string, redact ...string) error {
	f.mu.Lock()
	f.sent = append(f.sent, line)
	f.redact = append(f.redact, redact...)
	f.mu.Unlock()
	if line == "quit" {
		close(f.out)
		return nil
	}
	for _, l := range f.answer(line) {
		f.out <- l
	}
	return nil
}

func (f *fakeSteam) Lines() <-chan string { return f.out }

func installOK(cmd string) []string {
	switch {
	case cmd == "login anonymous":
		return []string{"Connecting anonymously to Steam Public...OK", "Waiting for client config...OK", "Waiting for user info...OK", "Steam>"}
	case strings.HasPrefix(cmd, "app_update 1007"):
		return []string{" Update state (0x61) downloading, progress: 50.00 (1 / 2)", "Success! App '1007' fully installed."}
	}
	return nil
}

func TestAnonymousInstall(t *testing.T) {
	f := newFake(installOK)
	var log []string
	err := Run(context.Background(), f, Request{App: 1007, Platform: "windows", Validate: true}, func(s string) { log = append(log, s) }, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"@sSteamCmdForcePlatformType windows", "force_install_dir /data", "login anonymous", "app_update 1007 validate", "quit"}
	if strings.Join(f.sent, "|") != strings.Join(want, "|") {
		t.Fatalf("sent %q", f.sent)
	}
	if log[len(log)-1] != "Server files are up to date." {
		t.Fatalf("log %q", log)
	}
}

func TestGuardCodeIsAskedAndHidden(t *testing.T) {
	f := newFake(func(cmd string) []string {
		switch {
		case strings.HasPrefix(cmd, "login bob "):
			return []string{"Logging in user 'bob' [U:1:1] to Steam Public...", "This computer has not been authenticated for your account using Steam Guard.", "Please check your email for the message from Steam, and enter the Steam Guard", "code from that message.", "Steam Guard code:"}
		case cmd == "X7K2Q":
			return []string{"OK", "Waiting for client config...OK", "Waiting for user info...OK", "Steam>"}
		}
		return installOK(strings.Replace(cmd, "2430930", "1007", 1))
	})
	asked := ""
	err := Run(context.Background(), f, Request{App: 1007, Username: "bob", Password: "pass word"}, func(string) {}, func(_ context.Context, msg string) (string, error) {
		asked = msg
		return " X7K2Q ", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if asked == "" {
		t.Fatal("no code was asked for")
	}
	if f.sent[1] != `login bob "pass word"` {
		t.Fatalf("login line %q", f.sent[1])
	}
	for _, r := range []string{"pass word", `"pass word"`, "X7K2Q"} {
		found := false
		for _, x := range f.redact {
			found = found || x == r
		}
		if !found {
			t.Fatalf("%q is not hidden from the output (%q)", r, f.redact)
		}
	}
}

func TestPhoneConfirmation(t *testing.T) {
	f := newFake(func(cmd string) []string {
		if strings.HasPrefix(cmd, "login bob") {
			return []string{"Please confirm the login in the Steam Mobile app on your phone.", "Waiting for confirmation...", "Waiting for user info...OK"}
		}
		return installOK(cmd)
	})
	var log []string
	if err := Run(context.Background(), f, Request{App: 1007, Username: "bob", Password: "x"}, func(s string) { log = append(log, s) }, nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(log, "\n"), "Confirm the login in the Steam app") {
		t.Fatalf("log %q", log)
	}
}

func TestWrongPassword(t *testing.T) {
	f := newFake(func(cmd string) []string {
		if strings.HasPrefix(cmd, "login") {
			return []string{"Logging in user 'bob' to Steam Public...FAILED (Invalid Password)", "Steam>"}
		}
		return nil
	})
	err := Run(context.Background(), f, Request{App: 1007, Username: "bob", Password: "nope"}, func(string) {}, nil)
	if !errors.Is(err, ErrLogin) || !strings.Contains(err.Error(), "Invalid Password") {
		t.Fatalf("got %v", err)
	}
	for _, s := range f.sent {
		if strings.HasPrefix(s, "app_update") {
			t.Fatal("downloaded after a failed login")
		}
	}
}

func TestDownloadError(t *testing.T) {
	f := newFake(func(cmd string) []string {
		if strings.HasPrefix(cmd, "app_update") {
			return []string{"ERROR! Failed to install app '1430110' (No subscription)"}
		}
		return installOK(cmd)
	})
	err := Run(context.Background(), f, Request{App: 1430110}, func(string) {}, nil)
	if err == nil || !strings.Contains(err.Error(), "No subscription") {
		t.Fatalf("got %v", err)
	}
}

func TestNoAnswerTimesOut(t *testing.T) {
	old := StartTimeout
	StartTimeout = 50 * time.Millisecond
	defer func() { StartTimeout = old }()
	f := &fakeSteam{out: make(chan string)}
	if err := Run(context.Background(), f, Request{App: 1}, func(string) {}, nil); err == nil || !strings.Contains(err.Error(), "did not start") {
		t.Fatalf("got %v", err)
	}
}

func TestBadInput(t *testing.T) {
	for _, r := range []Request{{}, {App: 1, Beta: "x y"}, {App: 1, Username: "a b"}, {App: 1, Username: "a", Password: "x\ny"}} {
		if err := Run(context.Background(), newFake(installOK), r, func(string) {}, nil); err == nil {
			t.Fatalf("accepted %+v", r)
		}
	}
}

func TestExitShowsLastOutput(t *testing.T) {
	f := &fakeSteam{out: make(chan string, 4)}
	f.out <- "[  0%] Checking for available update..."
	f.out <- "!!! Fatal Error: Steamcmd needs to be online to update."
	close(f.out)
	err := Run(context.Background(), f, Request{App: 1}, func(string) {}, nil)
	if !errors.Is(err, errExited) || !strings.Contains(err.Error(), "needs to be online") {
		t.Fatalf("got %v", err)
	}
}

// SteamCMD colours its prompt; the colour codes must not hide it.
func TestColouredPrompt(t *testing.T) {
	f := &fakeSteam{out: make(chan string, 100), answer: func(cmd string) []string {
		out := installOK(cmd)
		for i, l := range out {
			if l == "Steam>" {
				out[i] = "\x1b[1mSteam>"
			}
		}
		return out
	}}
	f.out <- "Loading Steam API...\x1b[0mOK"
	f.out <- "\x1b[1m"
	f.out <- "Steam>\x1b[0m"
	if err := Run(context.Background(), f, Request{App: 1007}, func(string) {}, nil); err != nil {
		t.Fatal(err)
	}
}
