// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

// Memories: moments a group shares. The panel finds the big ones in what it
// counts anyway (leaderboards, race results, seasons); people add their own.
// Each moment has a key, so it is told once however often the panel looks.

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	_ "image/png" // photos
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // photos

	"github.com/azzzooiho/hearthkeep/internal/controller/racing"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/mcstats"
	"github.com/azzzooiho/hearthkeep/internal/say"
)

// Kinds of memories.
const (
	MemoryOwn    = "own"    // written by someone
	MemoryFirst  = "first"  // the first dragon, wither, nether or end of a season
	MemoryPlayed = "played" // hours of play
	MemoryJoined = "joined"
	MemoryRace   = "race"
	MemoryTitle  = "title" // a championship
	MemorySeason = "season"
)

const (
	// MaxPhotoUpload is the largest file accepted, before it is made small.
	MaxPhotoUpload = 15 << 20
	maxPhotoSide   = 1600
	maxPhotoPixels = 50_000_000
	// maxPhotoStore is the space all photos together may take.
	maxPhotoStore = 1 << 30
	// maxOwnMemories is how many a server's people can add.
	maxOwnMemories = 5000
)

// playedHours are the hours of play worth telling.
var playedHours = []int64{24, 100, 250, 500, 1000, 2500, 5000}

// toldFirsts are the firsts that are a moment for the group.
var toldFirsts = []string{mcstats.FirstNether, mcstats.FirstEnd, mcstats.FirstDragon, mcstats.FirstWither}

// Memory errors.
var (
	ErrPhotoFormat = say.New("this file is not a photo the panel can read; use a JPEG, PNG or WebP")
	ErrPhotoSpace  = say.New("there is no room for more photos. Delete some old ones first")
)

// photoMu is held while photos are read, which takes memory.
var photoMu sync.Mutex

// memoryLoop looks for new moments now and then.
func (m *Manager) memoryLoop(ctx context.Context) {
	m.sweepPhotos(ctx)
	for wait := 30 * time.Second; sleepFor(ctx, wait); wait = countInterval {
		all, err := m.d.Store.Instances(ctx)
		if err != nil {
			continue
		}
		for _, in := range all {
			if err := m.FindMemories(ctx, in.ID); err != nil && ctx.Err() == nil {
				m.d.Log.Debug("memories", "instance", in.ID, "err", err)
			}
		}
	}
}

// FindMemories tells the moments that happened since the last time.
func (m *Manager) FindMemories(ctx context.Context, id string) error {
	m.remembering.Lock()
	defer m.remembering.Unlock()
	seasons, err := m.d.Store.Seasons(ctx, id)
	if err != nil || len(seasons) == 0 {
		return err
	}
	seasonAt := func(at time.Time) int {
		for _, s := range seasons { // the current one first
			if !at.Before(s.StartedAt) {
				return s.Number
			}
		}
		return seasons[len(seasons)-1].Number
	}
	tell := func(kind, key string, season int, at time.Time, data map[string]any) error {
		return m.d.Store.TellMemory(ctx, store.Memory{InstanceID: id, Season: season, Kind: kind, Key: key, At: at, Data: data})
	}
	hidden, err := m.d.Store.HiddenPlayers(ctx, id)
	if err != nil {
		return err
	}
	for _, s := range seasons {
		if s.EndedAt != nil {
			if err := tell(MemorySeason, fmt.Sprintf("season:%d", s.Number), s.Number, *s.EndedAt, map[string]any{"number": s.Number, "name": s.Name}); err != nil {
				return err
			}
		}
	}
	cur := seasons[0]
	var players []store.PlayerStats
	for _, s := range slices.Backward(seasons) { // the current one last
		if players, err = m.d.Store.PlayerStats(ctx, id, s.Number, s.World); err != nil {
			return err
		}
		players = slices.DeleteFunc(players, func(p store.PlayerStats) bool { return hidden[p.AccountID] })
		if err := m.tellFirsts(ctx, id, s, players); err != nil {
			return err
		}
	}
	if err := m.tellHours(ctx, id, cur, players); err != nil {
		return err
	}
	seen, err := m.d.Store.SeenPlayers(ctx, id, maxCounted)
	if err != nil {
		return err
	}
	for _, p := range seen {
		if hidden[p.AccountID] {
			continue
		}
		if err := tell(MemoryJoined, "joined:"+strings.ToLower(p.Name), seasonAt(p.FirstSeen), p.FirstSeen, map[string]any{"player": p.Name, "account": p.AccountID}); err != nil {
			return err
		}
	}
	return m.tellRaces(ctx, id, seasonAt)
}

func (m *Manager) tellFirsts(ctx context.Context, id string, s store.Season, players []store.PlayerStats) error {
	for _, what := range toldFirsts {
		var who store.PlayerStats
		var at int64
		for _, p := range players {
			// Numbers that were carried over can be older than the season.
			if t := p.Firsts[what]; t >= s.StartedAt.Unix() && t > 0 && (at == 0 || t < at) {
				who, at = p, t
			}
		}
		if at == 0 {
			continue
		}
		if err := m.d.Store.TellMemory(ctx, store.Memory{
			InstanceID: id, Season: s.Number, Kind: MemoryFirst, Key: fmt.Sprintf("first:%d:%s", s.Number, what), At: time.Unix(at, 0),
			Data: map[string]any{"what": what, "player": who.Name, "account": who.AccountID},
		}); err != nil {
			return err
		}
	}
	return nil
}

func (m *Manager) tellHours(ctx context.Context, id string, s store.Season, players []store.PlayerStats) error {
	have, err := m.d.Store.MemoryKeys(ctx, id, MemoryPlayed)
	if err != nil {
		return err
	}
	started, err := m.d.Store.MemoriesStarted(ctx, id)
	if err != nil {
		return err
	}
	for _, p := range players {
		h := p.Counts[mcstats.PlayTime] / 20 / 3600
		first := true // only the highest one is told when several were passed
		for _, n := range slices.Backward(playedHours) {
			key := fmt.Sprintf("played:%s:%d", p.AccountID, n)
			if h < n || have[key] {
				continue
			}
			state := store.MemoryGone
			if first && started {
				state = store.MemoryShown // earlier ones have no date
			}
			first = false
			if err := m.d.Store.TellMemory(ctx, store.Memory{
				InstanceID: id, Season: s.Number, Kind: MemoryPlayed, Key: key, At: p.UpdatedAt, State: state,
				Data: map[string]any{"player": p.Name, "account": p.AccountID, "hours": n},
			}); err != nil {
				return err
			}
		}
	}
	return nil
}

func (m *Manager) tellRaces(ctx context.Context, id string, seasonAt func(time.Time) int) error {
	in, t, err := m.getWithTemplate(ctx, id)
	if err != nil || racing.ResultDir(t.Racing) == "" {
		return err
	}
	told := map[string]bool{}
	const page = 200
	for off := 0; ; off += page {
		races, err := m.d.Store.Races(ctx, id, racing.Race, page, off)
		if err != nil {
			return err
		}
		for _, r := range races {
			fix, err := m.d.Store.RaceCorrections(ctx, r.ID)
			if err != nil {
				return err
			}
			list := make([]racing.Correction, len(fix))
			for i := range fix {
				list[i] = fix[i].Correction
			}
			w := raceWinner(r.Session, list)
			if w == nil {
				continue
			}
			key := fmt.Sprintf("race:%d", r.ID)
			told[key] = true
			if err := m.d.Store.TellMemory(ctx, store.Memory{
				InstanceID: in.ID, Season: seasonAt(r.Session.At), Kind: MemoryRace, Key: key, At: r.Session.At,
				Data: map[string]any{"player": w.Name, "driver": w.Key, "track": r.Names.Track, "race": r.ID, "drivers": len(r.Session.Lines)},
			}); err != nil {
				return err
			}
		}
		if len(races) < page {
			break
		}
	}
	champs, err := m.d.Store.Championships(ctx, id)
	if err != nil {
		return err
	}
	for _, c := range champs {
		if c.FinishedAt == nil {
			continue
		}
		st, err := m.count(ctx, c)
		if err != nil {
			return err
		}
		if len(st.Drivers) == 0 || st.Drivers[0].Points == 0 {
			continue
		}
		key := fmt.Sprintf("title:%d", c.ID)
		told[key] = true
		if err := m.d.Store.TellMemory(ctx, store.Memory{
			InstanceID: id, Season: seasonAt(*c.FinishedAt), Kind: MemoryTitle, Key: key, At: *c.FinishedAt,
			Data: map[string]any{"player": st.Drivers[0].Name, "driver": st.Drivers[0].Key, "name": c.Name, "championship": c.ID, "points": st.Drivers[0].Points},
		}); err != nil {
			return err
		}
	}
	// A deleted race or a reopened championship has no winner any more.
	for _, kind := range []string{MemoryRace, MemoryTitle} {
		keys, err := m.d.Store.MemoryKeys(ctx, id, kind)
		if err != nil {
			return err
		}
		for k := range keys {
			if !told[k] {
				if err := m.d.Store.ForgetMemory(ctx, id, k); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// raceWinner is who won a race against somebody.
func raceWinner(s *racing.Session, fix []racing.Correction) *racing.Driver {
	if len(s.Lines) < 2 {
		return nil
	}
	for _, row := range racing.Classify(s, fix) {
		if row.Position == 1 && len(s.Lines[row.Line].Drivers) > 0 {
			return &s.Drivers[s.Lines[row.Line].Drivers[0]]
		}
	}
	return nil
}

func memoryText(title, body string) (string, string, error) {
	title, body = strings.TrimSpace(title), strings.TrimSpace(strings.ReplaceAll(body, "\r\n", "\n"))
	ctrl := func(r rune) bool { return r < ' ' && r != '\n' }
	if utf8.RuneCountInString(title) > 100 || strings.ContainsFunc(title, func(r rune) bool { return r < ' ' }) {
		return "", "", say.Errorf("%w: a title can have up to 100 characters", ErrInvalid)
	}
	if utf8.RuneCountInString(body) > 4000 || strings.ContainsFunc(body, ctrl) {
		return "", "", say.Errorf("%w: a text can have up to 4000 characters", ErrInvalid)
	}
	return title, body, nil
}

func memoryTime(at time.Time) (time.Time, error) {
	if at.IsZero() {
		return time.Now(), nil
	}
	if at.After(time.Now().Add(24*time.Hour)) || at.Year() < 2000 {
		return at, say.Errorf("%w: choose a day that has been", ErrInvalid)
	}
	return at, nil
}

// AddMemory saves someone's own memory.
func (m *Manager) AddMemory(ctx context.Context, mem store.Memory) (store.Memory, error) {
	var err error
	if mem.Title, mem.Body, err = memoryText(mem.Title, mem.Body); err != nil {
		return mem, err
	}
	if mem.Title == "" {
		return mem, say.Errorf("%w: give the memory a title", ErrInvalid)
	}
	if mem.At, err = memoryTime(mem.At); err != nil {
		return mem, err
	}
	seasons, err := m.d.Store.Seasons(ctx, mem.InstanceID)
	if err != nil {
		return mem, err
	}
	mem.Season = seasons[len(seasons)-1].Number
	for _, s := range seasons {
		if !mem.At.Before(s.StartedAt) {
			mem.Season = s.Number
			break
		}
	}
	have, err := m.d.Store.CountOwnMemories(ctx, mem.InstanceID)
	if err != nil {
		return mem, err
	}
	if have >= maxOwnMemories {
		return mem, say.Errorf("%w: this server has %d memories, which is the most it can have", ErrState, have)
	}
	mem.Kind = MemoryOwn
	id, err := m.d.Store.AddMemory(ctx, mem)
	if err != nil {
		return mem, err
	}
	return m.d.Store.Memory(ctx, mem.InstanceID, id)
}

// EditMemory changes a memory's texts, day and whether it is shown.
func (m *Manager) EditMemory(ctx context.Context, mem store.Memory) (store.Memory, error) {
	old, err := m.d.Store.Memory(ctx, mem.InstanceID, mem.ID)
	if err != nil {
		return mem, err
	}
	if mem.Title, mem.Body, err = memoryText(mem.Title, mem.Body); err != nil {
		return mem, err
	}
	if mem.Title == "" && old.Kind == MemoryOwn {
		return mem, say.Errorf("%w: give the memory a title", ErrInvalid)
	}
	if mem.At.IsZero() || old.Kind != MemoryOwn { // the panel knows when its own happened
		mem.At = old.At
	} else if mem.At, err = memoryTime(mem.At); err != nil {
		return mem, err
	}
	if err := m.d.Store.EditMemory(ctx, mem); err != nil {
		return mem, err
	}
	return m.d.Store.Memory(ctx, mem.InstanceID, mem.ID)
}

// DeleteMemory removes a memory and its photo.
func (m *Manager) DeleteMemory(ctx context.Context, id string, mem int64) error {
	old, err := m.d.Store.Memory(ctx, id, mem)
	if err != nil {
		return err
	}
	if err := m.d.Store.DeleteMemory(ctx, id, mem); err != nil {
		return err
	}
	m.removePhoto(old.Photo)
	return nil
}

func (m *Manager) removePhoto(name string) {
	if name == "" {
		return
	}
	if err := os.Remove(filepath.Join(m.d.PhotoDir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
		m.d.Log.Warn("remove a photo", "err", err)
	}
}

// SetPhoto gives a memory a photo, or takes it away when raw is empty.
func (m *Manager) SetPhoto(ctx context.Context, id string, mem int64, raw []byte) error {
	photoMu.Lock()
	defer photoMu.Unlock()
	old, err := m.d.Store.Memory(ctx, id, mem)
	if err != nil {
		return err
	}
	if len(raw) == 0 {
		if err := m.d.Store.SetMemoryPhoto(ctx, id, mem, "", 0); err != nil {
			return err
		}
		m.removePhoto(old.Photo)
		return nil
	}
	b, err := shrinkPhoto(raw)
	if err != nil {
		return err
	}
	_, used, err := m.d.Store.Photos(ctx)
	if err != nil {
		return err
	}
	if used-old.PhotoSize+int64(len(b)) > maxPhotoStore || m.freeDisk(ctx) < int64(len(b)) {
		return fmt.Errorf("%w: %w", ErrState, ErrPhotoSpace)
	}
	if err := os.MkdirAll(m.d.PhotoDir, 0o750); err != nil {
		return err
	}
	name := newID() + ".jpg"
	if err := os.WriteFile(filepath.Join(m.d.PhotoDir, name), b, 0o640); err != nil { //nolint:gosec // like the panel's other files
		return err
	}
	if err := m.d.Store.SetMemoryPhoto(ctx, id, mem, name, int64(len(b))); err != nil {
		m.removePhoto(name)
		return err
	}
	m.removePhoto(old.Photo)
	return nil
}

// Photo reads a memory's photo, a JPEG.
func (m *Manager) Photo(ctx context.Context, id string, mem int64) ([]byte, store.Memory, error) {
	x, err := m.d.Store.Memory(ctx, id, mem)
	if err != nil {
		return nil, x, err
	}
	if x.Photo == "" {
		return nil, x, store.ErrNotFound
	}
	b, err := os.ReadFile(filepath.Join(m.d.PhotoDir, filepath.Base(x.Photo)))
	if errors.Is(err, os.ErrNotExist) {
		return nil, x, store.ErrNotFound
	}
	return b, x, err
}

// sweepPhotos removes photos nobody shows any more, such as those of a
// deleted server.
func (m *Manager) sweepPhotos(ctx context.Context) {
	if m.d.PhotoDir == "" {
		return
	}
	photoMu.Lock()
	defer photoMu.Unlock()
	list, err := os.ReadDir(m.d.PhotoDir)
	if err != nil {
		return // none yet
	}
	used, _, err := m.d.Store.Photos(ctx)
	if err != nil {
		return
	}
	for _, f := range list {
		if !used[f.Name()] && strings.HasSuffix(f.Name(), ".jpg") {
			m.removePhoto(f.Name())
		}
	}
}

// shrinkPhoto redraws a photo at a sensible size. That drops everything
// that is not the picture, such as where it was taken.
func shrinkPhoto(raw []byte) ([]byte, error) {
	bad := fmt.Errorf("%w: %w", ErrInvalid, ErrPhotoFormat)
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || !slices.Contains([]string{"jpeg", "png", "webp"}, format) || cfg.Width < 1 || cfg.Height < 1 {
		return nil, bad
	}
	if int64(cfg.Width)*int64(cfg.Height) > maxPhotoPixels {
		return nil, say.Errorf("%w: the photo has too many pixels; make it smaller first", ErrInvalid)
	}
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, bad
	}
	w, h := cfg.Width, cfg.Height
	if big := max(w, h); big > maxPhotoSide {
		w, h = max(1, w*maxPhotoSide/big), max(1, h*maxPhotoSide/big)
	}
	small := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(small, small.Bounds(), image.White, image.Point{}, draw.Src) // JPEG has no see-through
	draw.ApproxBiLinear.Scale(small, small.Bounds(), src, src.Bounds(), draw.Over, nil)
	img := small
	if format == "jpeg" {
		img = turn(small, orientation(raw))
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 82}); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// orientation reads how a phone was held from a JPEG's Exif data: 1 to 8.
func orientation(b []byte) int {
	for i := 2; i+4 <= len(b) && b[i] == 0xff; {
		n := int(b[i+2])<<8 | int(b[i+3])
		if n < 2 || i+2+n > len(b) || b[i+1] == 0xda {
			break
		}
		if seg := b[i+4 : i+2+n]; b[i+1] == 0xe1 && bytes.HasPrefix(seg, []byte("Exif\x00\x00")) {
			return tiffOrientation(seg[6:])
		}
		i += 2 + n
	}
	return 1
}

func tiffOrientation(b []byte) int {
	if len(b) < 8 {
		return 1
	}
	var o binary.ByteOrder = binary.LittleEndian
	if b[0] == 'M' {
		o = binary.BigEndian
	}
	at := int64(o.Uint32(b[4:]))
	if at+2 > int64(len(b)) {
		return 1
	}
	n := int64(o.Uint16(b[at:]))
	for i := range n {
		e := at + 2 + i*12
		if e+12 > int64(len(b)) {
			break
		}
		if o.Uint16(b[e:]) == 0x0112 {
			if v := int(o.Uint16(b[e+8:])); v >= 1 && v <= 8 {
				return v
			}
			break
		}
	}
	return 1
}

// turn puts a picture upright.
func turn(src *image.RGBA, o int) *image.RGBA {
	if o <= 1 {
		return src
	}
	w, h := src.Rect.Dx(), src.Rect.Dy()
	dw, dh := w, h
	if o >= 5 {
		dw, dh = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := range h {
		for x := range w {
			var dx, dy int
			switch o {
			case 2:
				dx, dy = w-1-x, y
			case 3:
				dx, dy = w-1-x, h-1-y
			case 4:
				dx, dy = x, h-1-y
			case 5:
				dx, dy = y, x
			case 6:
				dx, dy = h-1-y, x
			case 7:
				dx, dy = h-1-y, w-1-x
			case 8:
				dx, dy = y, w-1-x
			}
			dst.SetRGBA(dx, dy, src.RGBAAt(x, y))
		}
	}
	return dst
}
