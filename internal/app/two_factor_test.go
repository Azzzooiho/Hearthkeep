// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"encoding/base32"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/controller/auth"
)

// totpFor computes a code from the secret text the setup call returned.
func totpFor(t *testing.T, secretText string, offset int64) string {
	t.Helper()
	secret, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ReplaceAll(secretText, " ", ""))
	if err != nil {
		t.Fatal(err)
	}
	return auth.TOTPCode(secret, auth.TOTPStep(time.Now())+offset)
}

func (p *testPanel) login(username, password, code string) (int, map[string]any) {
	p.t.Helper()
	body := map[string]any{"username": username, "password": password}
	if code != "" {
		body["code"] = code
	}
	status, out, _ := p.do("POST", "/api/v1/auth/login", body, nil)
	if status == 200 {
		p.csrf = out["csrfToken"].(string)
	}
	return status, out
}

func TestTwoFactorLogin(t *testing.T) {
	admin := adminPanel(t)
	admin.mustDo(422, "POST", "/api/v1/auth/two-factor/enable", map[string]any{"code": "x"})
	admin.mustDo(409, "POST", "/api/v1/auth/two-factor/enable", map[string]any{"code": "123456"})
	// Requiring two-step login before having it would lock the admin out.
	admin.mustDo(409, "PUT", "/api/v1/security", map[string]any{"requireTwoFactor": "everyone"})

	setup := admin.mustDo(200, "POST", "/api/v1/auth/two-factor/setup", map[string]any{"password": "a-long-password"})
	if !strings.HasPrefix(setup["qrCode"].(string), "data:image/png;base64,") ||
		!strings.HasPrefix(setup["uri"].(string), "otpauth://totp/Hearthkeep:admin?") {
		t.Fatalf("setup: %v", setup)
	}
	secret := setup["secret"].(string)
	// (Wrong passwords and codes count towards the sign-in limit of 5, so
	// this test makes only three below.)
	used := totpFor(t, secret, 0)
	codes := admin.mustDo(200, "POST", "/api/v1/auth/two-factor/enable", map[string]any{"code": used})["recoveryCodes"].([]any)
	if len(codes) != 10 {
		t.Fatalf("recovery codes: %v", codes)
	}
	st := admin.mustDo(200, "GET", "/api/v1/auth/two-factor", nil)
	if st["enabled"] != true || st["recoveryCodesLeft"].(float64) != 10 {
		t.Fatalf("status: %v", st)
	}

	// The password alone now asks for the code, without counting a failure.
	g := admin.guest()
	status, out := g.login("admin", "a-long-password", "")
	if status != 401 || !strings.Contains(fmt.Sprint(out), "body.code") || out["title"] != "Two-step code required" {
		t.Fatalf("no code: %d %v", status, out)
	}
	if status, _ := g.login("admin", "wrong-password", totpFor(t, secret, 1)); status != 401 {
		t.Fatal("a wrong password with a right code signed in")
	}
	if status, _ := g.login("admin", "a-long-password", "000000"); status != 401 {
		t.Fatal("a wrong code signed in")
	}
	// The code used to turn it on cannot be used again. (The same text, not
	// a new one: 30 seconds may have ended since, giving a fresh code.)
	if status, _ := g.login("admin", "a-long-password", used); status != 401 {
		t.Fatal("a used code signed in")
	}
	if status, out := g.login("admin", "a-long-password", totpFor(t, secret, 1)); status != 200 || out["user"].(map[string]any)["twoFactor"] != true {
		t.Fatalf("right code: %d %v", status, out)
	}
	// A recovery code works once.
	rc := codes[0].(string)
	g2 := admin.guest()
	if status, _ := g2.login("admin", "a-long-password", strings.ToUpper(rc)); status != 200 {
		t.Fatal("recovery code refused")
	}
	if status, _ := admin.guest().login("admin", "a-long-password", rc); status != 401 {
		t.Fatal("recovery code worked twice")
	}

	// The password alone neither turns it off nor makes new codes.
	for _, what := range []string{"disable", "recovery-codes"} {
		admin.mustDo(422, "POST", "/api/v1/auth/two-factor/"+what, map[string]any{"password": "a-long-password"})
	}
	admin.mustDo(422, "POST", "/api/v1/auth/two-factor/disable", map[string]any{"password": "a-long-password", "code": rc})
	admin.mustDo(401, "POST", "/api/v1/auth/two-factor/disable", map[string]any{"password": "nope", "code": codes[1]})
	fresh := admin.mustDo(200, "POST", "/api/v1/auth/two-factor/recovery-codes", map[string]any{"password": "a-long-password", "code": codes[1]})["recoveryCodes"].([]any)
	admin.mustDo(204, "POST", "/api/v1/auth/two-factor/disable", map[string]any{"password": "a-long-password", "code": fresh[0]})
}

// enableTwoFactor turns two-step login on for the panel's user.
func (p *testPanel) enableTwoFactor(password string) []any {
	p.t.Helper()
	s := p.mustDo(200, "POST", "/api/v1/auth/two-factor/setup", map[string]any{"password": password})
	return p.mustDo(200, "POST", "/api/v1/auth/two-factor/enable", map[string]any{"code": totpFor(p.t, s["secret"].(string), 0)})["recoveryCodes"].([]any)
}

func TestTwoFactorPolicy(t *testing.T) {
	admin := adminPanel(t)
	codes := admin.enableTwoFactor("a-long-password")
	// Everyone must use it now: a new user can only reach their two-step
	// settings until they turn it on.
	admin.mustDo(200, "PUT", "/api/v1/security", map[string]any{"requireTwoFactor": "everyone"})
	friend := admin.invite(map[string]any{}, "friend")
	sess := friend.mustDo(200, "GET", "/api/v1/auth/session", nil)
	if sess["twoFactorSetupRequired"] != true {
		t.Fatalf("session: %v", sess)
	}
	friend.mustDo(403, "GET", "/api/v1/instances", nil)
	// Only the real sign-in addresses are let through, not any path with "/auth/" in it.
	friend.mustDo(403, "GET", "/api/v1/instances/auth/x", nil)
	friend.mustDo(403, "GET", "/api/v1/auth/../instances", nil)
	friend.enableTwoFactor("friend-password")
	friend.mustDo(200, "GET", "/api/v1/instances", nil)
	friend.mustDo(409, "POST", "/api/v1/auth/two-factor/disable", map[string]any{"password": "friend-password"})

	// An admin turns off the friend's two-step login (lost phone): the
	// friend is signed out.
	var friendID float64
	for _, u := range admin.mustDo(200, "GET", "/api/v1/users", nil)["users"].([]any) {
		if m := u.(map[string]any); m["username"] == "friend" {
			friendID = m["id"].(float64)
			if m["twoFactor"] != true {
				t.Fatalf("user list: %v", m)
			}
		}
	}
	mine := map[string]any{"yourPassword": "a-long-password"}
	friend.mustDo(403, "DELETE", "/api/v1/users/1/two-factor", mine)
	reset := "/api/v1/users/" + fmt.Sprint(int(friendID)) + "/two-factor"
	admin.mustDo(422, "DELETE", reset, map[string]any{})
	admin.mustDo(401, "DELETE", reset, map[string]any{"yourPassword": "nope"})
	admin.mustDo(204, "DELETE", reset, mine)
	friend.mustDo(401, "GET", "/api/v1/auth/session", nil)

	// With the policy off again, turning it off needs the password.
	admin.mustDo(200, "PUT", "/api/v1/security", map[string]any{"requireTwoFactor": "off"})
	admin.mustDo(401, "POST", "/api/v1/auth/two-factor/disable", map[string]any{"password": "nope"})
	admin.mustDo(204, "POST", "/api/v1/auth/two-factor/disable", map[string]any{"password": "a-long-password", "code": codes[0]})
	if status, _ := admin.guest().login("admin", "a-long-password", ""); status != 200 {
		t.Fatal("the password alone should work again")
	}
}

func TestAuditLogAPI(t *testing.T) {
	admin := adminPanel(t)
	friend := admin.invite(map[string]any{}, "friend")
	friend.mustDo(403, "GET", "/api/v1/audit", nil)
	es := admin.mustDo(200, "GET", "/api/v1/audit?action=setup.", nil)["entries"].([]any)
	if len(es) != 1 || es[0].(map[string]any)["action"] != "setup.completed" || es[0].(map[string]any)["username"] != "admin" {
		t.Fatalf("setup entries: %v", es)
	}
	page := admin.mustDo(200, "GET", "/api/v1/audit?limit=1", nil)
	next := page["next"].(float64)
	older := admin.mustDo(200, "GET", "/api/v1/audit?limit=1&before="+fmt.Sprint(int(next)), nil)["entries"].([]any)
	if len(older) != 1 || older[0].(map[string]any)["id"].(float64) >= next {
		t.Fatalf("paging: %v then %v", page, older)
	}
}

func TestUpdateCheckAPI(t *testing.T) {
	admin := adminPanel(t)
	friend := admin.invite(map[string]any{}, "friend")
	friend.mustDo(403, "GET", "/api/v1/system/update", nil)
	got := admin.mustDo(200, "GET", "/api/v1/system/update", nil)
	if got["current"] != "dev" || got["available"] != false {
		t.Fatalf("update info: %v", got)
	}
}

// Whoever sits at an administrator's computer cannot take over the panel.
func TestTakingOverNeedsYourPassword(t *testing.T) {
	admin := adminPanel(t)
	admin.invite(map[string]any{}, "friend")
	u := "/api/v1/users/2"
	admin.mustDo(422, "PATCH", u, map[string]any{"isAdmin": true})
	admin.mustDo(401, "PATCH", u, map[string]any{"isAdmin": true, "yourPassword": "nope"})
	admin.mustDo(200, "PATCH", u, map[string]any{"isAdmin": true, "yourPassword": "a-long-password"})
	admin.mustDo(200, "PATCH", u, map[string]any{"isAdmin": false}) // taking away needs no question
	admin.mustDo(422, "PUT", u+"/password", map[string]any{"password": "a-new-password"})
	admin.mustDo(204, "PUT", u+"/password", map[string]any{"password": "a-new-password", "yourPassword": "a-long-password"})
	if status, _ := admin.guest().login("friend", "a-new-password", ""); status != 200 {
		t.Fatal("the new password does not work")
	}
}
