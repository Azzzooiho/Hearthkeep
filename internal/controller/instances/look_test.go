// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"

	"github.com/azzzooiho/hearthkeep/internal/controller/store"
)

func testPicture(t *testing.T, w, h int, asPNG bool) []byte {
	t.Helper()
	var b bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	err := jpeg.Encode(&b, img, nil)
	if asPNG {
		b.Reset()
		err = png.Encode(&b, img)
	}
	if err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestLook(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	id := h.create(t, nil).ID
	look := func() Look {
		t.Helper()
		in, err := h.m.Get(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		l, err := h.m.Look(ctx, in)
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	if l := look(); l.Banner != "hills" || l.Icon != "pickaxe" || l.Accent == "" || l.Tagline != "" {
		t.Fatalf("a new server's look: %+v", l)
	}

	// Data hidden in a photo must not survive.
	secret := []byte("GPS 52.37 4.89")
	photo := testPicture(t, 300, 100, false)
	photo = append(append(append([]byte{}, photo[:2]...), append([]byte{0xff, 0xe1, 0, byte(len(secret) + 2)}, secret...)...), photo[2:]...)
	c := LookChange{Tagline: " Friday nights ", Accent: "#AA3355", Banner: OwnImage, BannerImage: photo, Icon: "castle",
		ListIcon: testPicture(t, 64, 64, true), ListMessage: "Friday nights"}
	if err := h.m.SetLook(ctx, id, c); err != nil {
		t.Fatal(err)
	}
	if l := look(); l.Tagline != "Friday nights" || l.Accent != "#aa3355" || l.Banner != OwnImage || l.Icon != "castle" || l.Game != "hills" {
		t.Fatalf("%+v", l)
	}
	b, ct, err := h.m.LookPicture(ctx, id, store.BannerImage)
	if err != nil || ct != "image/jpeg" || bytes.Contains(b, secret) {
		t.Fatalf("%v %s, hidden data kept: %v", err, ct, bytes.Contains(b, secret))
	}
	if cfg, _, err := image.DecodeConfig(strings.NewReader(h.agent.file(id, "server-icon.png"))); err != nil || cfg.Width != 64 {
		t.Fatalf("server-icon.png: %v %v", cfg, err)
	}
	if !strings.Contains(h.agent.file(id, "server.properties"), "motd=Friday nights") {
		t.Fatal("the message of the day was not changed")
	}
	if l, err := h.m.ServerList(ctx, id); err != nil || !l.HasIcon || l.Current != "Friday nights" {
		t.Fatalf("%+v %v", l, err)
	}

	// The picture stays when only something else changes, and a copy has it.
	if err := h.m.SetLook(ctx, id, LookChange{Banner: OwnImage}); err != nil {
		t.Fatal(err)
	}
	cp, err := h.m.Clone(ctx, id, "", "alex")
	if err != nil {
		t.Fatal(err)
	}
	if b2, _, err := h.m.LookPicture(ctx, cp.ID, store.BannerImage); err != nil || !bytes.Equal(b, b2) {
		t.Fatalf("the copy's banner: %v", err)
	}

	for name, bad := range map[string]LookChange{
		"no icon yet":     {Icon: OwnImage},
		"unknown banner":  {Banner: "../x"},
		"color":           {Accent: "red;}"},
		"two lines":       {Tagline: "a\nb"},
		"too long":        {Tagline: strings.Repeat("a", MaxTagline+1)},
		"not a picture":   {Icon: OwnImage, IconImage: []byte("<svg onload=alert(1)>")},
		"too large":       {Icon: OwnImage, IconImage: testPicture(t, maxLookSide+1, 1, true)},
		"icon size":       {ListIcon: testPicture(t, 65, 64, true)},
		"message newline": {ListMessage: "a\nop=everyone"},
	} {
		if err := h.m.SetLook(ctx, id, bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
