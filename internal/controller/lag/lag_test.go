// SPDX-License-Identifier: AGPL-3.0-or-later

package lag

import (
	"os"
	"testing"

	"github.com/azzzooiho/hearthkeep/internal/spark"
)

func load(t *testing.T, name string) *spark.Profile {
	t.Helper()
	b, err := os.ReadFile("../../spark/testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	p, err := spark.Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCows(t *testing.T) {
	r := Analyse(load(t, "cows.sparkprofile"), Around{})
	t.Logf("%+v", r)
	if r.Verdict != OK || !r.Clear || !r.Parts || len(r.Causes) == 0 {
		t.Fatalf("%+v", r)
	}
	if c := r.Causes[0]; c.Kind != KindCrowd || c.What != "cow" || c.Count < 149 || c.X != 8 || c.Share < .5 || c.Major {
		t.Errorf("%+v", c)
	}
}
