// SPDX-License-Identifier: AGPL-3.0-or-later

package say_test

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/azzzooiho/hearthkeep/internal/say"
)

func TestErrorf(t *testing.T) {
	kind := errors.New("not valid")
	cause := errors.New("disk full")
	err := fmt.Errorf("outside: %w", say.Errorf("%w: %d%% of %q could not be copied: %w", kind, 40, "world", cause))
	if !errors.Is(err, kind) || !errors.Is(err, cause) {
		t.Error("the wrapped errors are lost")
	}
	e, ok := say.Find(err)
	if !ok {
		t.Fatal("not found in the chain")
	}
	if e.Code != "ofCouldNotBeCopied" || !slices.Equal(e.Values, []string{"40", "world", "disk full"}) {
		t.Errorf("code %q, values %q", e.Code, e.Values)
	}
	if e.Error() != `not valid: 40% of "world" could not be copied: disk full` {
		t.Errorf("text %q", e.Error())
	}
	if got := say.Template("%w: %d%% of %q"); got != "{{v0}}% of “{{v1}}”" {
		t.Errorf("template %q", got)
	}
	if _, ok := say.Find(cause); ok {
		t.Error("found words in a plain error")
	}
}
