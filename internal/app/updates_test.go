// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/azzzooiho/hearthkeep/internal/controller/updates"
	"github.com/azzzooiho/hearthkeep/internal/release/releasetest"
)

func TestUpdateAPI(t *testing.T) {
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"tag_name":"v1.1.0","html_url":"https://github.com/o/r/releases/tag/v1.1.0","body":"New things"}`))
	}))
	defer gh.Close()
	admin := adminPanel(t, func(o *Options) {
		o.Updates = func(i *updates.Installer) {
			i.Current, i.BaseURL = "1.0.0", gh.URL
			i.Keys, i.KeyErr = releasetest.NewKey(t).Pub, nil
		}
	})
	admin.guest().mustDo(401, "GET", "/api/v1/system/update", nil)
	admin.guest().mustDo(401, "POST", "/api/v1/system/update/install", map[string]any{"version": "1.1.0"})

	if v := admin.mustDo(200, "GET", "/api/v1/system/update", nil); v["available"] != false || v["current"] != "1.0.0" {
		t.Fatalf("%v", v)
	}
	v := admin.mustDo(200, "POST", "/api/v1/system/update/check", nil)
	if v["available"] != true || v["latest"] != "1.1.0" || v["notes"] != "New things" {
		t.Fatalf("%v", v)
	}
	// There is no helper in the tests.
	if v["canInstall"] != false || !strings.Contains(v["reason"].(string), "helper") {
		t.Fatalf("%v", v)
	}
	admin.mustDo(409, "POST", "/api/v1/system/update/install", map[string]any{"version": "1.1.0"})
	v = admin.mustDo(200, "PUT", "/api/v1/system/update/preferences", map[string]any{"beta": false, "auto": true})
	if v["auto"] != true || v["beta"] != false {
		t.Fatalf("%v", v)
	}
}

// install.sh checks releases with the same keys as the panel.
func TestInstallScriptHasTheSigningKeys(t *testing.T) {
	sh, err := os.ReadFile("../../packaging/install.sh")
	if err != nil {
		t.Fatal(err)
	}
	pub, err := os.ReadFile("../release/signing.pub")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^SIGNING_KEYS="(.*)"$`).FindStringSubmatch(string(sh))
	if m == nil {
		t.Fatal("no SIGNING_KEYS in install.sh")
	}
	var keys []string
	for _, l := range strings.Split(string(pub), "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "untrusted comment:") {
			keys = append(keys, l)
		}
	}
	want := strings.Join(keys, " ")
	if m[1] != want {
		t.Fatalf("install.sh has keys %q, signing.pub has %q", m[1], want)
	}
}
