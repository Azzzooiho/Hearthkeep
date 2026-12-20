// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"strings"
	"testing"
	"time"
)

func TestSteamAccountsAPI(t *testing.T) {
	admin := adminPanel(t)
	acct := admin.mustDo(201, "POST", "/api/v1/steam-accounts", map[string]any{"username": "racer", "password": "pw secret"})
	if _, leaked := acct["password"]; leaked || acct["username"] != "racer" {
		t.Fatalf("created: %v", acct)
	}
	id := acct["id"].(string)
	admin.mustDo(409, "POST", "/api/v1/steam-accounts", map[string]any{"username": "RACER", "password": "x"})
	admin.mustDo(204, "PUT", "/api/v1/steam-accounts/"+id+"/password", map[string]any{"password": "new pw"})

	maker := admin.invite(map[string]any{"roleId": admin.roleID("Server creator")}, "maker")
	list := maker.mustDo(200, "GET", "/api/v1/steam-accounts", nil)
	if s := strings.ToLower(strings.Join(func() []string {
		var out []string
		for _, a := range list["accounts"].([]any) {
			for k, v := range a.(map[string]any) {
				if s, ok := v.(string); ok {
					out = append(out, k+"="+s)
				}
			}
		}
		return out
	}(), " ")); !strings.Contains(s, "username=racer") || strings.Contains(s, "pw") {
		t.Fatalf("list: %s", s)
	}
	maker.mustDo(403, "POST", "/api/v1/steam-accounts", map[string]any{"username": "mine", "password": "x"})
	maker.mustDo(403, "DELETE", "/api/v1/steam-accounts/"+id, nil)

	// Only an admin may point a server at a saved account.
	acc := func(p *testPanel, want int, settings map[string]any) map[string]any {
		return p.mustDo(want, "POST", "/api/v1/instances", map[string]any{
			"name": "ACC", "templateId": "assetto-corsa-competizione", "settings": settings,
			"ports": map[string]any{"tcp": freeTCPPort(t), "udp": freeTCPPort(t)},
		})
	}
	acc(maker, 403, map[string]any{"steam_account": id})
	mine := acc(maker, 201, map[string]any{"steam_account": ""})["id"].(string)
	waitIdle(t, maker, mine)
	maker.mustDo(403, "PUT", "/api/v1/instances/"+mine+"/settings", map[string]any{"values": map[string]any{"steam_account": id}})
	theirs := acc(admin, 201, map[string]any{"steam_account": id})["id"].(string)
	waitIdle(t, admin, theirs)
	maker.mustDo(409, "POST", "/api/v1/instances/"+mine+"/prompt", map[string]any{"answer": "ABCDE"})

	admin.mustDo(204, "DELETE", "/api/v1/steam-accounts/"+id, nil)
	admin.mustDo(404, "DELETE", "/api/v1/steam-accounts/"+id, nil)
}

// waitIdle waits until an instance is no longer installing.
func waitIdle(t *testing.T, p *testPanel, id string) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		_, b, _ := p.do("GET", "/api/v1/instances/"+id, nil, nil)
		if b["state"] != "installing" && b["busy"] == nil {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("instance %s still busy", id)
}
