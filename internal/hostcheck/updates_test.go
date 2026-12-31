// SPDX-License-Identifier: AGPL-3.0-or-later

package hostcheck

import (
	"reflect"
	"testing"
)

func TestParseUpdates(t *testing.T) {
	got := parseUpdates([]byte(`Reading package lists...
Inst openssl [3.0.15-1~deb12u1] (3.0.16-1~deb12u1 Debian-Security:12/oldstable-security [amd64]) []
Inst docker-ce [5:28.1.0-1~debian.12~bookworm] (5:29.0.1-1~debian.12~bookworm Docker CE:bookworm [amd64])
Inst tzdata [2025a-0+deb12u1] (2025b-0+deb12u2 Debian:12.11/oldstable, Debian:12-updates/oldstable-updates [all])
Inst linux-image-6.1.0-37-amd64 (6.1.140-1 Debian-Security:12/oldstable-security [amd64])
Conf openssl (3.0.16-1~deb12u1 Debian-Security:12/oldstable-security [amd64])
`))
	want := []Update{
		{Package: "openssl", From: "3.0.15-1~deb12u1", To: "3.0.16-1~deb12u1", Security: true},
		{Package: "docker-ce", From: "5:28.1.0-1~debian.12~bookworm", To: "5:29.0.1-1~debian.12~bookworm", Docker: true},
		{Package: "tzdata", From: "2025a-0+deb12u1", To: "2025b-0+deb12u2"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v", got)
	}
	if got := parseUpdates(nil); got == nil || len(got) != 0 {
		t.Errorf("nothing waits: %v", got)
	}
}
