// SPDX-License-Identifier: AGPL-3.0-or-later

// Package steamcmd drives SteamCMD to install or update a game server. It
// types commands into SteamCMD's interactive prompt one at a time instead
// of passing them as arguments, so a password never appears in a process
// list or a container's configuration, and so a Steam Guard code can be
// asked for when Steam wants one.
//
// Sources (checked December 2026):
//   - Commands (force_install_dir, login, app_update … validate, quit and
//     @sSteamCmdForcePlatformType): https://developer.valvesoftware.com/wiki/SteamCMD
//   - force_install_dir must come before login, and the platform must be
//     forced to download a Windows-only server on Linux: the same page, and
//     FJurmanovic/acc-server-manager (local/service/steam_service.go).
//   - Output: "Steam>" is SteamCMD's prompt; "Success! App 'N' fully
//     installed." and "ERROR! …" end app_update; "Waiting for user
//     info...OK" ends a successful login.
//     UNVERIFIED: the exact wording of the Steam Guard prompts ("Steam
//     Guard code:", "Two-factor code:"), the phone confirmation message and
//     the login failure lines ("FAILED (…)", "ERROR (…)"), which need a real
//     account to see. The patterns below are deliberately loose.
package steamcmd

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/say"
)

// Session is a running SteamCMD with its standard input open.
type Session interface {
	// Send types a line; redact lists text to hide in its output.
	Send(ctx context.Context, line string, redact ...string) error
	// Lines delivers output lines; it is closed when SteamCMD exits.
	Lines() <-chan string
}

// Request says what to install.
type Request struct {
	App int
	// Platform forces the platform ("windows" for Windows-only servers).
	Platform string
	// Beta is a branch name, empty for the default one.
	Beta     string
	Validate bool
	// Username is empty for an anonymous login.
	Username string
	Password string
}

// Asker asks the person installing for a Steam Guard code.
type Asker func(ctx context.Context, message string) (string, error)

// Timeouts for each phase; variables so tests can shorten them.
var (
	// StartTimeout covers SteamCMD updating itself on its first run.
	StartTimeout = 15 * time.Minute
	// LoginTimeout covers logging in, not counting the time a person
	// takes to type a Steam Guard code.
	LoginTimeout = 5 * time.Minute
	// CodeTimeout is how long to wait for a Steam Guard code or for the
	// login to be confirmed in the Steam app.
	CodeTimeout = 10 * time.Minute
	// UpdateTimeout covers the download (ARK is over 10 GB).
	UpdateTimeout = 6 * time.Hour
)

var (
	ansiRe     = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)
	promptRe   = regexp.MustCompile(`(^|\s)Steam>\s*$`)
	loggedInRe = regexp.MustCompile(`(?i)Waiting for user info\.\.\.\s*OK`)
	guardRe    = regexp.MustCompile(`(?i)(steam guard code|two-factor code|auth(entication)? code)\s*:\s*$`)
	phoneRe    = regexp.MustCompile(`(?i)confirm the login in the Steam Mobile app`)
	loginErrRe = regexp.MustCompile(`(?i)(?:FAILED|ERROR)\s*\(([^)]+)\)|Login Failure:\s*(.+)`)
	successRe  = regexp.MustCompile(`Success! App '(\d+)' (fully installed|already up to date)`)
	appErrRe   = regexp.MustCompile(`ERROR! (.+)`)
	branchRe   = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
	// userRe is what Steam allows in account names.
	userRe = regexp.MustCompile(`^[A-Za-z0-9_]{1,64}$`)
)

// ErrLogin is a refused login; the message says why.
var ErrLogin = say.New("Steam refused the login")

// Run installs or updates req.App through s. log receives progress for the
// person watching; ask is called when Steam wants a Steam Guard code.
func Run(ctx context.Context, s Session, req Request, log func(string), ask Asker) error {
	if req.App <= 0 {
		return errors.New("no Steam app ID")
	}
	if req.Beta != "" && !branchRe.MatchString(req.Beta) {
		return say.Errorf("invalid branch name %q", req.Beta)
	}
	if req.Username != "" && !userRe.MatchString(req.Username) {
		return say.New("invalid Steam account name")
	}
	if strings.ContainsAny(req.Password, "\r\n") {
		return say.New("the Steam password cannot contain line breaks")
	}
	r := &reader{lines: s.Lines()}

	log("Starting SteamCMD (it updates itself the first time)…")
	if err := r.until(ctx, StartTimeout, func(l string) (bool, error) { return promptRe.MatchString(l), nil }); err != nil {
		return say.Errorf("SteamCMD did not start: %w", err)
	}
	// Commands before the login produce no prompt of their own we rely on,
	// so they are sent together; SteamCMD runs them in order.
	if req.Platform != "" {
		if err := s.Send(ctx, "@sSteamCmdForcePlatformType "+req.Platform); err != nil {
			return err
		}
	}
	if err := s.Send(ctx, "force_install_dir /data"); err != nil {
		return err
	}
	if req.Username == "" {
		log("Logging in to Steam anonymously…")
		if err := s.Send(ctx, "login anonymous"); err != nil {
			return err
		}
	} else {
		log("Logging in to Steam as " + req.Username + "…")
		line := "login " + req.Username
		if req.Password != "" {
			line += " " + quote(req.Password)
		}
		if err := s.Send(ctx, line, req.Password, quote(req.Password)); err != nil {
			return err
		}
	}
	if err := login(ctx, s, r, log, ask); err != nil {
		return err
	}

	update := "app_update " + strconv.Itoa(req.App)
	if req.Beta != "" {
		update += " -beta " + req.Beta
	}
	if req.Validate {
		update += " validate"
	}
	log("Downloading the server files (this can take a long time)…")
	if err := s.Send(ctx, update); err != nil {
		return err
	}
	if err := s.Send(ctx, "quit"); err != nil {
		return err
	}
	result := say.New("SteamCMD stopped without saying whether the download worked")
	err := r.until(ctx, UpdateTimeout, func(l string) (bool, error) {
		if m := successRe.FindStringSubmatch(l); m != nil && m[1] == strconv.Itoa(req.App) {
			result = nil
		} else if m := appErrRe.FindStringSubmatch(l); m != nil {
			result = fmt.Errorf("SteamCMD: %s", strings.TrimSpace(m[1]))
		}
		return false, nil // read until SteamCMD exits
	})
	if err != nil && !errors.Is(err, errExited) {
		return err
	}
	if result == nil {
		log("Server files are up to date.")
	}
	return result
}

// login waits for the login to finish, answering Steam Guard prompts.
func login(ctx context.Context, s Session, r *reader, log func(string), ask Asker) error {
	deadline := LoginTimeout
	for {
		var guard, phone string
		err := r.until(ctx, deadline, func(l string) (bool, error) {
			if m := loginErrRe.FindStringSubmatch(l); m != nil {
				return true, fmt.Errorf("%w: %s", ErrLogin, strings.TrimSpace(m[1]+m[2]))
			}
			switch {
			case loggedInRe.MatchString(l), promptRe.MatchString(l):
				// Logged in, or back at the prompt with no error.
				return true, nil
			case guardRe.MatchString(l):
				guard = l
				return true, nil
			case phoneRe.MatchString(l):
				phone = l
				return true, nil
			}
			return false, nil
		})
		if err != nil {
			if errors.Is(err, errExited) {
				return say.Errorf("%w: SteamCMD stopped while logging in", ErrLogin)
			}
			return err
		}
		switch {
		case guard != "":
			if ask == nil {
				return say.Errorf("%w: Steam asked for a Steam Guard code", ErrLogin)
			}
			log("Steam wants a Steam Guard code. Enter it on the server's page.")
			actx, cancel := context.WithTimeout(ctx, CodeTimeout)
			code, err := ask(actx, "Steam Guard code (from your email or the Steam app)")
			cancel()
			if err != nil {
				return fmt.Errorf("no Steam Guard code: %w", err)
			}
			code = strings.TrimSpace(code)
			if code == "" || strings.ContainsAny(code, " \r\n") || len(code) > 16 {
				return say.Errorf("%w: that is not a Steam Guard code", ErrLogin)
			}
			if err := s.Send(ctx, code, code); err != nil {
				return err
			}
			deadline = LoginTimeout
		case phone != "":
			log("Confirm the login in the Steam app on your phone.")
			deadline = CodeTimeout
		default:
			log("Logged in to Steam.")
			return nil
		}
	}
}

// quote wraps a password with spaces or quotes in double quotes, the way
// SteamCMD splits its command line.
func quote(p string) string {
	if !strings.ContainsAny(p, " \t\"") {
		return p
	}
	return `"` + strings.ReplaceAll(p, `"`, `\"`) + `"`
}

var errExited = errors.New("SteamCMD exited")

// reader reads lines until a condition holds.
type reader struct {
	lines <-chan string
	last  []string // the most recent lines, for error messages
}

// exited reports that SteamCMD stopped, with its last words when there
// were any, so the person sees why.
func (r *reader) exited() error {
	if len(r.last) == 0 {
		return errExited
	}
	return say.Errorf("%w; its last output was: %s", errExited, strings.Join(r.last, " | "))
}

// until reads lines until match returns true or an error, SteamCMD exits
// (errExited), or the timeout passes.
func (r *reader) until(ctx context.Context, timeout time.Duration, match func(string) (bool, error)) error {
	t := time.NewTimer(timeout)
	defer t.Stop()
	for {
		select {
		case l, ok := <-r.lines:
			if !ok {
				return r.exited()
			}
			// SteamCMD colours its output (the prompt is "\x1b[1m\nSteam>"
			// and "\x1b[0m" follows it), which would hide the text from
			// the patterns below.
			l = ansiRe.ReplaceAllString(l, "")
			if t := strings.TrimSpace(l); t != "" {
				if r.last = append(r.last, t); len(r.last) > 5 {
					r.last = r.last[1:]
				}
			}
			done, err := match(l)
			if err != nil {
				return err
			}
			if done {
				return nil
			}
		case <-t.C:
			if len(r.last) > 0 {
				return say.Errorf("no answer from SteamCMD within %s; its last output was: %s", timeout, strings.Join(r.last, " | "))
			}
			return say.Errorf("no answer from SteamCMD within %s", timeout)
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}
