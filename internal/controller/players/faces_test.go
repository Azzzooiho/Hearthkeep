// SPDX-License-Identifier: AGPL-3.0-or-later

package players

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFace(t *testing.T) {
	skin := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	red, blue := color.NRGBA{200, 0, 0, 255}, color.NRGBA{0, 0, 200, 255}
	for x := 8; x < 16; x++ {
		for y := 8; y < 16; y++ {
			skin.Set(x, y, red)
		}
	}
	skin.Set(40, 8, blue) // one pixel of hat
	var file bytes.Buffer
	if err := png.Encode(&file, skin); err != nil {
		t.Fatal(err)
	}
	texture := "http://textures.minecraft.net/texture/abc"
	asked := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		switch r.URL.Path {
		case "/session/minecraft/profile/069a79f444e94726a5befca90e38aaf5":
			v := base64.StdEncoding.EncodeToString([]byte(`{"textures":{"SKIN":{"url":"` + texture + `"}}}`))
			_, _ = w.Write([]byte(`{"properties":[{"name":"textures","value":"` + v + `"}]}`))
		case "/texture/abc":
			_, _ = w.Write(file.Bytes())
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer srv.Close()
	fresh := func() *Lookup { return &Lookup{Session: srv.URL, Textures: srv.URL, HTTP: srv.Client()} }
	l, ctx, id := fresh(), context.Background(), "069a79f4-44e9-4726-a5be-fca90e38aaf5"
	for range 2 {
		b, err := l.Face(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(bytes.NewReader(b))
		if err != nil || img.Bounds().Dx() != 8 {
			t.Fatalf("%v %v", img, err)
		}
		if r, _, b, _ := img.At(0, 0).RGBA(); r != 0 || b == 0 {
			t.Error("the hat is missing")
		}
		if r, _, _, _ := img.At(3, 3).RGBA(); r == 0 {
			t.Error("the face is missing")
		}
	}
	if asked != 2 {
		t.Errorf("asked %d times; faces should be remembered", asked)
	}
	// An address elsewhere, a Bedrock player and nonsense.
	texture = "http://192.168.1.1/admin"
	if _, err := fresh().Face(ctx, id); !errors.Is(err, ErrUnknown) {
		t.Errorf("elsewhere: %v", err)
	}
	before := asked
	for _, id := range []string{"00000000-0000-0000-0009-01f64f65c7c3", "../../x", ""} {
		if _, err := l.Face(ctx, id); !errors.Is(err, ErrUnknown) {
			t.Errorf("%q: %v", id, err)
		}
	}
	if asked != before {
		t.Error("asked Mojang about an impossible account")
	}
}

// Old skins with a solid background, such as Notch's, have no hat.
func TestOldSkinWithoutHat(t *testing.T) {
	for _, hole := range []bool{false, true} {
		skin := image.NewNRGBA(image.Rect(0, 0, 64, 32))
		for i := 3; i < len(skin.Pix); i += 4 {
			skin.Pix[i] = 255
		}
		skin.Set(8, 8, color.NRGBA{200, 0, 0, 255})
		if hole {
			skin.Set(63, 31, color.NRGBA{})
		}
		var file bytes.Buffer
		if err := png.Encode(&file, skin); err != nil {
			t.Fatal(err)
		}
		b, err := cutFace(file.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		face, err := png.Decode(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		if r, _, _, _ := face.At(0, 0).RGBA(); (r == 0) != hole {
			t.Errorf("transparent spot %v: red %d", hole, r)
		}
	}
}
