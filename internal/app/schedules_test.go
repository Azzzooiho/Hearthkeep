// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"fmt"
	"testing"
)

func TestSchedulesAPI(t *testing.T) {
	admin := adminPanel(t)
	id := admin.newInstance("Survival")
	base := "/api/v1/instances/" + id + "/schedules"

	nightly := map[string]any{"name": "Nightly restart", "cron": "0  4 * * *", "action": "restart", "warnMinutes": 5, "onlyWhenEmpty": true, "enabled": true}
	sc := admin.mustDo(201, "POST", base, nightly)
	if sc["cron"] != "0 4 * * *" || len(sc["nextRuns"].([]any)) != 3 || sc["createdBy"] != "admin" {
		t.Fatalf("created: %v", sc)
	}
	sid := fmt.Sprintf("%s/%d", base, int64(sc["id"].(float64)))

	// Bad cron, empty command, @every are refused with a reason.
	admin.mustDo(422, "POST", base, map[string]any{"name": "x", "cron": "0 4 * *", "action": "restart", "enabled": true})
	admin.mustDo(422, "POST", base, map[string]any{"name": "x", "cron": "@every 5m", "action": "restart", "enabled": true})
	admin.mustDo(422, "POST", base, map[string]any{"name": "x", "cron": "* * * * *", "action": "command", "command": " ", "enabled": true})

	list := admin.mustDo(200, "GET", base, nil)
	if len(list["schedules"].([]any)) != 1 || list["timeZone"] == "" || list["canWarn"] != true {
		t.Fatalf("list: %v", list)
	}
	prev := admin.mustDo(200, "GET", "/api/v1/schedule-preview?cron=*/30+*+*+*+*", nil)
	if len(prev["nextRuns"].([]any)) != 3 {
		t.Fatalf("preview: %v", prev)
	}
	admin.mustDo(422, "GET", "/api/v1/schedule-preview?cron=nope", nil)

	// Turning it off clears the next runs.
	nightly["enabled"] = false
	if got := admin.mustDo(200, "PUT", sid, nightly); got["enabled"] != false || len(got["nextRuns"].([]any)) != 0 {
		t.Fatalf("disabled: %v", got)
	}

	// A user who may schedule but not restart can't schedule a restart,
	// nor change or run one, but can schedule a backup.
	r := admin.mustDo(201, "POST", "/api/v1/roles", map[string]any{"name": "Planner", "permissions": []string{"instance.view", "schedule", "backups"}})
	p := admin.invite(map[string]any{"roleId": r["id"], "instanceId": id}, "planner")
	p.mustDo(200, "GET", base, nil)
	p.mustDo(403, "POST", base, map[string]any{"name": "x", "cron": "0 4 * * *", "action": "restart", "enabled": true})
	p.mustDo(403, "PUT", sid, map[string]any{"name": "x", "cron": "0 4 * * *", "action": "backup", "enabled": true})
	p.mustDo(403, "POST", sid+"/run", nil)
	p.mustDo(403, "DELETE", sid, nil)
	b := p.mustDo(201, "POST", base, map[string]any{"name": "Backup", "cron": "@daily", "action": "backup", "enabled": true})
	p.mustDo(204, "DELETE", fmt.Sprintf("%s/%d", base, int64(b["id"].(float64))), nil)

	// Someone without "schedule" sees nothing.
	v := admin.invite(map[string]any{"roleId": admin.roleID("Operator"), "instanceId": id}, "operator")
	v.mustDo(403, "GET", base, nil)

	admin.mustDo(204, "DELETE", sid, nil)
	admin.mustDo(404, "DELETE", sid, nil)
}
