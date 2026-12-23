// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"context"
	"testing"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/controller/store"
)

func TestTour(t *testing.T) {
	p := adminPanel(t)
	ctx := context.Background()
	states := func(v map[string]any) map[string]string {
		out := map[string]string{}
		for _, s := range v["steps"].([]any) {
			m := s.(map[string]any)
			out[m["id"].(string)] = m["state"].(string)
			if pr, _ := m["problem"].(string); pr != "" {
				out[m["id"].(string)] += " " + pr
			}
		}
		return out
	}
	want := func(v map[string]any, id, state string) {
		t.Helper()
		if got := states(v)[id]; got != state {
			t.Fatalf("%s: got %q, want %q (%v)", id, got, state, v)
		}
	}
	get := func() map[string]any { return p.mustDo(200, "GET", "/api/v1/tour", nil) }
	put := func(body map[string]any) map[string]any { return p.mustDo(200, "PUT", "/api/v1/tour", body) }

	// A new admin starts with the tour open and only the account done.
	v := get()
	if v["open"] != true || len(states(v)) != 6 {
		t.Fatalf("new tour: %v", v)
	}
	want(v, "account", "done")
	want(v, "server", "todo")
	want(put(map[string]any{"skipped": []string{"play"}}), "play", "skipped")
	// Nobody can claim a step is done.
	p.mustDo(422, "PUT", "/api/v1/tour", map[string]any{"done": []string{"server"}})
	p.mustDo(422, "PUT", "/api/v1/tour", map[string]any{"skipped": []string{"nonsense"}})
	p.mustDo(422, "PUT", "/api/v1/tour", map[string]any{"server": "nowhere"})

	id := p.newInstance("Moss")
	want(get(), "server", "todo") // it exists, but nothing is installed
	if err := p.app.Store.SetInstalled(ctx, id, map[string]string{"version": "1"}); err != nil {
		t.Fatal(err)
	}
	v = get()
	want(v, "server", "done")
	if v["server"] != id {
		t.Fatalf("server: %v", v)
	}
	if err := p.app.Store.PlayerJoined(ctx, id, "Mara", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	want(get(), "play", "done") // a fact beats "skipped"

	// The link counts once a friend can open it.
	link := func(place string) {
		p.mustDo(200, "PUT", "/api/v1/instances/"+id+"/join", map[string]any{"place": place, "link": true})
	}
	link("internet")
	want(get(), "invite", "todo site")
	link("home")
	want(get(), "invite", "done")

	// A check that finds a problem does not finish the step.
	if _, err := p.app.Store.UpdateTour(ctx, 1, func(t *store.Tour) { t.Connected, t.Proven = id, true }); err != nil {
		t.Fatal(err)
	}
	want(get(), "connect", "done")
	p.mustDo(200, "POST", "/api/v1/instances/"+id+"/network/check", map[string]any{"outside": false})
	want(get(), "connect", "todo")

	// Leaving hides it; coming back goes on where it was, a replay forgets.
	put(map[string]any{"skipped": []string{"connect"}})
	if v := put(map[string]any{"open": false}); v["open"] != false || len(states(v)) != 0 {
		t.Fatalf("left: %v", v)
	}
	want(put(map[string]any{"open": true}), "connect", "skipped")
	want(put(map[string]any{"replay": true}), "connect", "todo")

	// Friends get their own short look around, without the machine's facts.
	f := p.invite(map[string]any{}, "mara")
	v = f.mustDo(200, "GET", "/api/v1/tour", nil)
	if v["open"] != true || len(states(v)) != 0 || v["server"] != nil {
		t.Fatalf("friend: %v", v)
	}
	f.mustDo(404, "PUT", "/api/v1/tour", map[string]any{"server": id})
	f.mustDo(200, "PUT", "/api/v1/tour", map[string]any{"open": false})
	if get()["open"] != true {
		t.Fatal("a friend closed the admin's tour")
	}
	p.guest().mustDo(401, "GET", "/api/v1/tour", nil)
}

// Everyone who had an account before the tour existed is left alone.
func TestTourAfterUpgrade(t *testing.T) {
	p := adminPanel(t)
	if _, err := p.app.Store.DB.Exec(`UPDATE users SET tour = ''`); err != nil {
		t.Fatal(err)
	}
	if v := p.mustDo(200, "GET", "/api/v1/tour", nil); v["open"] != false {
		t.Fatalf("tour: %v", v)
	}
	if v := p.mustDo(200, "PUT", "/api/v1/tour", map[string]any{"replay": true}); v["open"] != true {
		t.Fatalf("replay: %v", v)
	}
}
