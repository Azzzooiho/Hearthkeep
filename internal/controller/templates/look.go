// SPDX-License-Identifier: AGPL-3.0-or-later

package templates

import (
	"fmt"
	"regexp"
	"slices"
)

// Look is how a game's servers look until someone changes it.
type Look struct {
	// Accent is the color of buttons and links, as #rrggbb.
	Accent string `yaml:"accent"`
	Banner string `yaml:"banner"`
	Icon   string `yaml:"icon"`
}

// ServerList says what the panel can change in the game's own server list.
type ServerList struct {
	// Icon is the file of its picture, 64x64 PNG.
	Icon string `yaml:"icon"`
	// Message is the setting with its text.
	Message string `yaml:"message"`
}

// LookBanners and LookIcons are the pictures the web UI can draw; see
// web/src/look.
var (
	LookBanners = []string{"hills", "islands", "jungle", "mountains", "circuit", "city", "hearth", "snow"}
	LookIcons   = []string{"pickaxe", "swords", "castle", "house", "trees", "paw", "car", "flag", "flame", "anchor", "gem", "star"}
)

// DefaultLook is for games that don't have their own.
var DefaultLook = Look{Accent: "#b84f17", Banner: "hearth", Icon: "flame"}

var lookAccent = regexp.MustCompile(`^#[0-9a-f]{6}$`)

func (l *Look) check() error {
	switch {
	case l == nil:
		return nil
	case !lookAccent.MatchString(l.Accent):
		return fmt.Errorf("look: accent %q is not a color like #b84f17", l.Accent)
	case !slices.Contains(LookBanners, l.Banner):
		return fmt.Errorf("look: unknown banner %q", l.Banner)
	case !slices.Contains(LookIcons, l.Icon):
		return fmt.Errorf("look: unknown icon %q", l.Icon)
	}
	return nil
}
