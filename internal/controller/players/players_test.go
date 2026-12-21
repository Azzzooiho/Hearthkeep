// SPDX-License-Identifier: AGPL-3.0-or-later

package players

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestLookup(t *testing.T) {
	asked := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		switch r.URL.Path {
		case "/minecraft/profile/lookup/name/notch":
			_, _ = w.Write([]byte(`{"id":"069a79f444e94726a5befca90e38aaf5","name":"Notch"}`))
		case "/v2/xbox/xuid/Tim 203":
			_, _ = w.Write([]byte(`{"xuid":2533274793149236}`))
		case "/v2/xbox/xuid/nobody":
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"message":"Unable to find user in our cache. Please try specifying their Floodgate UUID instead"}`))
		case "/minecraft/profile/lookup/name/broken":
			http.Error(w, "x", http.StatusTooManyRequests)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	l := &Lookup{Java: srv.URL, Xbox: srv.URL, HTTP: srv.Client()}
	ctx := context.Background()
	for range 2 {
		a, err := l.JavaAccount(ctx, "notch")
		if err != nil || a.Name != "Notch" || a.ID != "069a79f4-44e9-4726-a5be-fca90e38aaf5" {
			t.Fatalf("%+v %v", a, err)
		}
	}
	if asked != 1 {
		t.Errorf("asked %d times; answers should be remembered", asked)
	}
	if a, err := l.XboxAccount(ctx, "Tim 203"); err != nil || a.ID != "2533274793149236" {
		t.Errorf("xbox: %+v %v", a, err)
	}
	for _, n := range []string{"nobody", "nowhere"} {
		if _, err := l.XboxAccount(ctx, n); !errors.Is(err, ErrUnknown) {
			t.Errorf("%s: %v", n, err)
		}
	}
	if _, err := l.JavaAccount(ctx, "typo"); !errors.Is(err, ErrUnknown) {
		t.Errorf("typo: %v", err)
	}
	before := asked
	for range 2 {
		if _, err := l.JavaAccount(ctx, "broken"); !errors.Is(err, ErrUnavailable) {
			t.Errorf("broken: %v", err)
		}
	}
	if asked != before+2 {
		t.Error("failures must not be remembered")
	}
	before = asked
	for _, n := range []string{"", "a b", "../x", "way_too_long_name_x", "é"} {
		if _, err := l.JavaAccount(ctx, n); !errors.Is(err, ErrBadName) {
			t.Errorf("%q: %v", n, err)
		}
	}
	if _, err := l.XboxAccount(ctx, "../../x"); !errors.Is(err, ErrBadName) {
		t.Errorf("path in gamertag: %v", err)
	}
	if asked != before {
		t.Error("bad names must not be sent anywhere")
	}
}

func TestIDs(t *testing.T) {
	// The well-known offline UUID of "Notch".
	if got := OfflineID("Notch"); got != "b50ad385-829d-3141-a216-7e7d7539ba7f" {
		t.Errorf("offline: %s", got)
	}
	if got, err := FloodgateID("2533274793149236"); err != nil || got != "00000000-0000-0000-0009-0000002a0334" {
		t.Errorf("floodgate: %s %v", got, err)
	}
	if _, err := FloodgateID("x"); err == nil {
		t.Error("bad XUID accepted")
	}
	if got := FloodgateName("Tim 203"); got != ".Tim_203" {
		t.Error(got)
	}
	if got := FloodgateName("A very long tag 1"); len(got) != 16 {
		t.Error(got)
	}
}
