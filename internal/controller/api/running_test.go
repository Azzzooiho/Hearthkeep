// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/azzzooiho/hearthkeep/internal/controller/instances"
	"github.com/azzzooiho/hearthkeep/internal/controller/rbac"
)

func TestMemoryErrorHidesOtherServers(t *testing.T) {
	e := &instances.MemoryError{Need: 11 << 30, Free: 6 << 30, Total: 32 << 30, Stoppable: []instances.Stoppable{
		{ID: "acc", Name: "ACC", Frees: 6 << 30, Enough: true}, {ID: "secret", Name: "Private", Frees: 8 << 30},
	}}
	b, err := json.Marshal(memoryErr(e, &rbac.Set{PerInstance: map[string]map[rbac.Perm]bool{"acc": {rbac.View: true}}}))
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if strings.Contains(s, "Private") || strings.Contains(s, "secret") || !strings.Contains(s, "ACC") || !strings.Contains(s, `"canStop":false`) {
		t.Error(s)
	}
}
