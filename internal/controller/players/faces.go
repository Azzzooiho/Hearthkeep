// SPDX-License-Identifier: AGPL-3.0-or-later

package players

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/version"
)

const (
	faceFor  = time.Hour
	facesMax = 500
	// skinMax is far more than a 64x64 picture needs.
	skinMax = 64 << 10
)

type cachedFace struct {
	png []byte
	err error
	at  time.Time
}

// Face returns the face of a Java account's skin as a small PNG (8x8
// pixels). ErrUnknown means the account has no skin of its own, or is not
// a real one.
func (l *Lookup) Face(ctx context.Context, id string) ([]byte, error) {
	id = strings.ToLower(strings.ReplaceAll(id, "-", ""))
	// Real accounts have version 4 IDs. Those of offline and Bedrock
	// players would only cost Mojang a useless question.
	if !hexID.MatchString(id) || id[12] != '4' {
		return nil, ErrUnknown
	}
	l.mu.Lock()
	c, ok := l.faces[id]
	l.mu.Unlock()
	if ok && time.Since(c.at) < faceFor {
		return c.png, c.err
	}
	b, err := l.face(ctx, id)
	if err != nil && err != ErrUnknown { //nolint:errorlint // our own value, returned as it is
		return nil, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.faces == nil || len(l.faces) >= facesMax {
		l.faces = map[string]cachedFace{}
	}
	l.faces[id] = cachedFace{b, err, time.Now()}
	return b, err
}

func (l *Lookup) face(ctx context.Context, id string) ([]byte, error) {
	var profile struct {
		Properties []struct{ Name, Value string }
	}
	if err := l.get(ctx, l.Session+"/session/minecraft/profile/"+id, &profile); err != nil {
		return nil, err
	}
	for _, p := range profile.Properties {
		if p.Name != "textures" {
			continue
		}
		raw, err := base64.StdEncoding.DecodeString(p.Value)
		if err != nil {
			return nil, ErrUnknown
		}
		var tex struct {
			Textures struct {
				Skin struct {
					URL string `json:"url"`
				} `json:"SKIN"`
			} `json:"textures"`
		}
		if json.Unmarshal(raw, &tex) != nil || tex.Textures.Skin.URL == "" {
			return nil, ErrUnknown
		}
		return l.skin(ctx, tex.Textures.Skin.URL)
	}
	return nil, ErrUnknown
}

func (l *Lookup) skin(ctx context.Context, address string) ([]byte, error) {
	u, err := url.Parse(address)
	// Only the path is used: the address comes from another site and must
	// not send the panel anywhere else.
	if err != nil || !strings.HasPrefix(u.Path, "/texture/") {
		return nil, ErrUnknown
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, l.Textures+u.EscapedPath(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", version.UserAgent())
	res, err := l.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: HTTP %d", ErrUnavailable, res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, skinMax))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	return cutFace(b)
}

// cutFace takes the face, with the hat over it, out of a skin.
func cutFace(skin []byte) ([]byte, error) {
	// The size is checked before the picture is unpacked.
	cfg, err := png.DecodeConfig(bytes.NewReader(skin))
	if err != nil || cfg.Width != 64 || cfg.Height != 64 && cfg.Height != 32 {
		return nil, ErrUnknown
	}
	img, err := png.Decode(bytes.NewReader(skin))
	if err != nil {
		return nil, ErrUnknown
	}
	out := image.NewRGBA(image.Rect(0, 0, 8, 8))
	draw.Draw(out, out.Bounds(), img, image.Pt(8, 8), draw.Src)
	if cfg.Height == 64 || seeThrough(img) {
		draw.Draw(out, out.Bounds(), img, image.Pt(40, 8), draw.Over)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, out); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// seeThrough says whether the hat part of an old, half-height skin has any
// transparent spot. The game ignores a hat without one, because old skins
// were often saved with a solid background.
func seeThrough(img image.Image) bool {
	for y := range 32 {
		for x := 32; x < 64; x++ {
			if _, _, _, a := img.At(x, y).RGBA(); a < 0x8000 {
				return true
			}
		}
	}
	return false
}
