// SPDX-License-Identifier: AGPL-3.0-or-later

package trouble_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/azzzooiho/hearthkeep/internal/trouble"
)

func TestWords(t *testing.T) {
	for text, want := range map[string]string{
		`Get "https://fill.papermc.io/v3/projects/paper": dial tcp: lookup fill.papermc.io: no such host`:           "could not reach fill.papermc.io",
		`Get "http://127.0.0.1:1/v3/projects/paper/versions": dial tcp 127.0.0.1:1: connect: connection refused`:    "could not reach 127.0.0.1",
		`Get "https://registry-1.docker.io/v2/": context deadline exceeded`:                                         "could not reach registry-1.docker.io",
		`https://piston-meta.mojang.com/mc/game/version_manifest_v2.json: HTTP 503 Service Unavailable`:             "website piston-meta.mojang.com has a problem",
		`write /data/world/region/r.0.0.mca: no space left on device`:                                               "disk of this machine is full",
		`Get "http://%2Fvar%2Frun%2Fdocker.sock/v1.47/info": dial unix /var/run/docker.sock: connect: no such file`: "",
		`dial tcp 127.0.0.1:25575: connect: connection refused`:                                                     "",
		`https://example.org/a.jar: HTTP 404 Not Found`:                                                             "",
		`this version does not exist`: "",
	} {
		got := trouble.Words(errors.New(text))
		if want == "" {
			if got != nil {
				t.Errorf("%s\n became %q", text, got)
			}
			continue
		}
		if got == nil || !strings.Contains(got.Error(), want) {
			t.Errorf("%s\n became %v, want %q", text, got, want)
		}
	}
	if err := trouble.Words(fmt.Errorf(`Get "https://example.org/": %w`, context.Canceled)); err != nil {
		t.Errorf("a cancelled download became %q", err)
	}
	if trouble.Words(nil) != nil {
		t.Error("no error became one")
	}
}
