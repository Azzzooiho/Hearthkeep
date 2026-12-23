// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/controller/store"
)

// withExif puts an Exif block with an orientation and a place into a JPEG.
func withExif(t *testing.T, img image.Image, orientation uint16) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	be := binary.BigEndian
	tiff := []byte("MM\x00\x2a\x00\x00\x00\x08")
	tiff = be.AppendUint16(tiff, 1)
	tiff = be.AppendUint16(tiff, 0x0112)
	tiff = be.AppendUint16(tiff, 3)
	tiff = be.AppendUint32(tiff, 1)
	tiff = be.AppendUint16(tiff, orientation)
	tiff = append(tiff, 0, 0, 0, 0, 0, 0)
	tiff = append(tiff, "GPS 52.3702 N 4.8952 E"...)
	seg := append([]byte("Exif\x00\x00"), tiff...)
	out := []byte{0xff, 0xd8, 0xff, 0xe1}
	out = be.AppendUint16(out, uint16(len(seg)+2))
	out = append(out, seg...)
	return append(out, buf.Bytes()[2:]...)
}

func TestShrinkPhoto(t *testing.T) {
	// Left half red, right half blue, twice as wide as allowed.
	img := image.NewRGBA(image.Rect(0, 0, 2*maxPhotoSide, 800))
	for y := range 800 {
		for x := range 2 * maxPhotoSide {
			c := color.RGBA{R: 255, A: 255}
			if x >= maxPhotoSide {
				c = color.RGBA{B: 255, A: 255}
			}
			img.Set(x, y, c)
		}
	}
	red := func(m image.Image, x, y int) bool {
		r, _, b, _ := m.At(x, y).RGBA()
		return r > b
	}
	read := func(raw []byte) image.Image {
		t.Helper()
		b, err := shrinkPhoto(raw)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(b, []byte("GPS")) || bytes.Contains(b, []byte("Exif")) {
			t.Error("the place is still in the photo")
		}
		m, err := jpeg.Decode(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	m := read(withExif(t, img, 1))
	if s := m.Bounds().Size(); s != image.Pt(maxPhotoSide, 400) || !red(m, 10, 10) || red(m, maxPhotoSide-10, 10) {
		t.Errorf("as it is: %v", s)
	}
	m = read(withExif(t, img, 3)) // upside down
	if red(m, 10, 10) || !red(m, maxPhotoSide-10, 10) {
		t.Error("not turned around")
	}
	m = read(withExif(t, img, 6)) // the phone was held upright
	if s := m.Bounds().Size(); s != image.Pt(400, maxPhotoSide) || !red(m, 10, 10) || red(m, 10, maxPhotoSide-10) {
		t.Errorf("a quarter turn: %v", s)
	}
	var p bytes.Buffer
	if err := png.Encode(&p, img.SubImage(image.Rect(0, 0, 40, 20))); err != nil {
		t.Fatal(err)
	}
	if s := read(p.Bytes()).Bounds().Size(); s != image.Pt(40, 20) {
		t.Errorf("a small one grew: %v", s)
	}

	// A tiny file that claims to be enormous.
	bomb := bytes.Clone(p.Bytes())
	binary.BigEndian.PutUint32(bomb[16:], 60000)
	binary.BigEndian.PutUint32(bomb[20:], 60000)
	binary.BigEndian.PutUint32(bomb[29:], crc32.ChecksumIEEE(bomb[12:29]))
	for name, raw := range map[string][]byte{"text": []byte("<svg onload=alert(1)>"), "empty": nil, "cut off": p.Bytes()[:60], "bomb": bomb} {
		if _, err := shrinkPhoto(raw); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestMemories(t *testing.T) {
	h, id := onPaper(t)
	ctx := context.Background()
	list := func() []store.Memory {
		t.Helper()
		l, err := h.store.Memories(ctx, store.MemoryFilter{Instances: []string{id}, Limit: 100})
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	m, err := h.m.AddMemory(ctx, store.Memory{InstanceID: id, Title: " The castle ", Body: "We built it\r\ntogether", Author: "alex"})
	if err != nil || m.Title != "The castle" || m.Body != "We built it\ntogether" || m.Kind != MemoryOwn || m.Season != 1 {
		t.Fatalf("%+v, %v", m, err)
	}
	for name, bad := range map[string]store.Memory{
		"no title":     {Title: "  "},
		"control":      {Title: "a\x1bb"},
		"the future":   {Title: "a", At: time.Now().Add(72 * time.Hour)},
		"long ago":     {Title: "a", At: time.Unix(0, 0)},
		"a novel":      {Title: "a", Body: string(bytes.Repeat([]byte("a"), 4001))},
		"a long title": {Title: string(bytes.Repeat([]byte("a"), 101))},
	} {
		bad.InstanceID = id
		if _, err := h.m.AddMemory(ctx, bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}

	img := withExif(t, image.NewGray(image.Rect(0, 0, 30, 20)), 1)
	if err := h.m.SetPhoto(ctx, id, m.ID, img); err != nil {
		t.Fatal(err)
	}
	files := func() int {
		l, _ := os.ReadDir(h.m.d.PhotoDir)
		return len(l)
	}
	if b, got, err := h.m.Photo(ctx, id, m.ID); err != nil || len(b) == 0 || got.Photo == "" || files() != 1 {
		t.Fatalf("%d bytes, %+v, %v, %d files", len(b), got, err, files())
	}
	if err := h.m.SetPhoto(ctx, id, m.ID, img); err != nil || files() != 1 { // the old one goes
		t.Errorf("%v, %d files", err, files())
	}
	// A photo that nothing points to is swept away.
	if err := os.WriteFile(filepath.Join(h.m.d.PhotoDir, "0123456789abcdef.jpg"), img, 0o600); err != nil {
		t.Fatal(err)
	}
	h.m.sweepPhotos(ctx)
	if files() != 1 {
		t.Errorf("%d files after sweeping", files())
	}
	if err := h.m.DeleteMemory(ctx, id, m.ID); err != nil || files() != 0 || len(list()) != 0 {
		t.Errorf("%v, %d files, %d memories", err, files(), len(list()))
	}

	// The panel tells each moment once, and never again when deleted.
	h.writeFile(t, id, "usercache.json", `[{"name":"Alex","uuid":"61699b2e-d327-4a01-9f1e-0ea8c3f06bc6"}]`)
	stats := func(ticks string) {
		t.Helper()
		h.writeFile(t, id, "world/stats/61699b2e-d327-4a01-9f1e-0ea8c3f06bc6.json", `{"stats":{"minecraft:custom":{"minecraft:play_time":`+ticks+`}}}`)
		h.writeFile(t, id, "world/advancements/61699b2e-d327-4a01-9f1e-0ea8c3f06bc6.json",
			`{"minecraft:story/enter_the_nether":{"criteria":{"entered_nether":"`+time.Now().UTC().Add(time.Minute).Format("2006-01-02 15:04:05 +0000")+`"},"done":true}}`)
		later := time.Now().Add(time.Duration(len(ticks)) * time.Second)
		for _, d := range []string{"stats", "advancements"} {
			_ = os.Chtimes(h.agent.path(id, "world/"+d+"/61699b2e-d327-4a01-9f1e-0ea8c3f06bc6.json"), later, later)
		}
		if err := h.m.CountPlayers(ctx, id); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if err := h.m.FindMemories(ctx, id); err != nil {
				t.Fatal(err)
			}
		}
	}
	kinds := func() string {
		s := ""
		for _, x := range list() {
			s += x.Kind + " "
		}
		return s
	}
	stats("7300000") // 101 hours: from before the panel counted, so no day is known
	if kinds() != "first " {
		t.Errorf("the first look: %s", kinds())
	}
	stats("18100000") // past 250
	if kinds() != "played first " && kinds() != "first played " {
		t.Errorf("after playing: %s", kinds())
	}
	for _, x := range list() {
		if x.Kind == MemoryPlayed && x.Data["hours"] != 250.0 {
			t.Errorf("%v", x.Data)
		}
		if err := h.m.DeleteMemory(ctx, id, x.ID); err != nil {
			t.Fatal(err)
		}
	}
	stats("18200000")
	if kinds() != "" {
		t.Errorf("told again: %s", kinds())
	}
}
