// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

// A server's look: banner, icon, colour and tagline.

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	"github.com/azzzooiho/hearthkeep/internal/say"
)

// OwnImage is the banner or icon of a look that has its own picture.
const OwnImage = "own"

// MaxTagline is the longest tagline, in characters.
const MaxTagline = 80

// maxLookSide limits how large a picture is decoded; the web UI sends far
// smaller ones.
const maxLookSide = 1600

// serverIconSide is the size Minecraft wants for its server list.
const serverIconSide = 64

var accentRe = regexp.MustCompile(`^#[0-9a-f]{6}$`)

// Look is how a server looks, with the game's defaults filled in.
type Look struct {
	store.Look
	// Game is the game's own scene, which also picks the default tagline.
	Game string
}

// LookChange is a new look. Pictures are PNG or JPEG.
type LookChange struct {
	Tagline, Accent, Banner, Icon string
	BannerImage, IconImage        []byte
	// ListIcon, a 64x64 picture, becomes the icon in the game's server list.
	ListIcon []byte
	// ListMessage becomes the message in the game's server list.
	ListMessage string
}

// ServerList is what a game's own server list shows.
type ServerList struct {
	// Icon and Message say whether the game has them.
	Icon, Message bool
	// HasIcon means there is a picture that a new one would replace.
	HasIcon bool
	Current string
}

func fillLook(l store.Look, t *templates.Template) Look {
	d := templates.DefaultLook
	if t != nil && t.Look != nil {
		d = *t.Look
	}
	out := Look{Look: l, Game: d.Banner}
	for _, f := range []struct {
		v *string
		d string
	}{{&out.Accent, d.Accent}, {&out.Banner, d.Banner}, {&out.Icon, d.Icon}} {
		if *f.v == "" {
			*f.v = f.d
		}
	}
	return out
}

// Look returns a server's look.
func (m *Manager) Look(ctx context.Context, in store.Instance) (Look, error) {
	l, err := m.d.Store.LookOf(ctx, in.ID)
	if err != nil {
		return Look{}, err
	}
	t, _ := m.d.Templates.Get(in.TemplateID)
	return fillLook(l, t), nil
}

// ServerList returns what the game's server list shows now.
func (m *Manager) ServerList(ctx context.Context, id string) (ServerList, error) {
	in, err := m.Get(ctx, id)
	if err != nil {
		return ServerList{}, err
	}
	t, err := m.Template(in)
	if err != nil {
		return ServerList{}, err
	}
	out := ServerList{}
	if t.ServerList == nil || in.InstallState != store.InstallInstalled {
		return out, nil
	}
	if f := t.ServerList.Icon; f != "" {
		out.Icon = true
		if _, err := m.StatFile(ctx, id, f); err == nil {
			out.HasIcon = true
		} else if !errors.Is(err, ErrFileMissing) {
			return out, err
		}
	}
	if k := t.ServerList.Message; k != "" {
		out.Message = true
		out.Current, _ = t.WithDefaults(in.Settings)[k].(string)
	}
	return out, nil
}

// SetLook changes a server's look and, when asked, the game's server list.
func (m *Manager) SetLook(ctx context.Context, id string, c LookChange) error {
	in, err := m.Get(ctx, id)
	if err != nil {
		return err
	}
	t, err := m.Template(in)
	if err != nil {
		return err
	}
	c.Tagline = strings.TrimSpace(c.Tagline)
	c.Accent = strings.ToLower(c.Accent)
	hidden := func(s string) bool { return strings.ContainsFunc(s, unicode.IsControl) }
	switch {
	case len([]rune(c.Tagline)) > MaxTagline || hidden(c.Tagline):
		return say.Errorf("%w: the tagline can have up to %d characters, on one line", ErrInvalid, MaxTagline)
	case c.Accent != "" && !accentRe.MatchString(c.Accent):
		return say.Errorf("%w: choose a color such as #b84f17", ErrInvalid)
	case c.Banner != "" && c.Banner != OwnImage && !slices.Contains(templates.LookBanners, c.Banner),
		c.Icon != "" && c.Icon != OwnImage && !slices.Contains(templates.LookIcons, c.Icon):
		return say.Errorf("%w: choose one of the pictures shown", ErrInvalid)
	}
	banner, err := m.lookImage(ctx, id, store.BannerImage, c.Banner, c.BannerImage)
	if err != nil {
		return err
	}
	icon, err := m.lookImage(ctx, id, store.IconImage, c.Icon, c.IconImage)
	if err != nil {
		return err
	}
	list := t.ServerList
	if (c.ListIcon != nil || c.ListMessage != "") && (list == nil || in.InstallState != store.InstallInstalled) {
		return say.Errorf("%w: this game's server list can't be changed here", ErrInvalid)
	}
	if c.ListIcon != nil {
		img, err := decodeLook(c.ListIcon)
		if err != nil {
			return err
		}
		if list.Icon == "" || img.Bounds().Dx() != serverIconSide || img.Bounds().Dy() != serverIconSide {
			return say.Errorf("%w: the picture for the server list must be 64 by 64 pixels", ErrInvalid)
		}
		var b bytes.Buffer
		if err := png.Encode(&b, img); err != nil {
			return err
		}
		if err := m.writeFile(ctx, id, list.Icon, b.Bytes()); err != nil {
			return fileErr(err)
		}
	}
	if c.ListMessage != "" {
		if list.Message == "" || hidden(c.ListMessage) {
			return say.Errorf("%w: this game's server list can't be changed here", ErrInvalid)
		}
		if _, err := m.SaveSettings(ctx, id, map[string]any{list.Message: c.ListMessage}); err != nil {
			return err
		}
	}
	return m.d.Store.PutLook(ctx, store.Look{InstanceID: id, Tagline: c.Tagline, Accent: c.Accent, Banner: c.Banner, Icon: c.Icon}, banner, icon)
}

// lookImage checks and redraws a picture. Without a new one, a look that
// uses its own picture must have it already.
func (m *Manager) lookImage(ctx context.Context, id string, which store.LookImage, choice string, raw []byte) ([]byte, error) {
	if choice != OwnImage {
		return nil, nil
	}
	if len(raw) == 0 {
		_, err := m.d.Store.LookImage(ctx, id, which)
		if errors.Is(err, store.ErrNotFound) {
			return nil, say.Errorf("%w: choose a picture first", ErrInvalid)
		}
		return nil, err
	}
	img, err := decodeLook(raw)
	if err != nil {
		return nil, err
	}
	// Redrawing drops everything that is not the picture, such as where a
	// photo was taken.
	var b bytes.Buffer
	if which == store.IconImage {
		err = png.Encode(&b, img)
	} else {
		err = jpeg.Encode(&b, img, &jpeg.Options{Quality: 85})
	}
	return b.Bytes(), err
}

func decodeLook(raw []byte) (image.Image, error) {
	bad := say.Errorf("%w: this file is not a picture the panel can read; use a PNG or JPEG", ErrInvalid)
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || (format != "png" && format != "jpeg") {
		return nil, bad
	}
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > maxLookSide || cfg.Height > maxLookSide {
		return nil, say.Errorf("%w: the picture can be up to %d pixels wide and high", ErrInvalid, maxLookSide)
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, bad
	}
	return img, nil
}

// LookPicture returns a server's own banner or icon and its type.
func (m *Manager) LookPicture(ctx context.Context, id string, which store.LookImage) ([]byte, string, error) {
	b, err := m.d.Store.LookImage(ctx, id, which)
	if which == store.IconImage {
		return b, "image/png", err
	}
	return b, "image/jpeg", err
}
