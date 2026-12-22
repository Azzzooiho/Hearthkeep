// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"bytes"
	"context"
	"errors"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/azzzooiho/hearthkeep/internal/configfmt/ini"
	"github.com/azzzooiho/hearthkeep/internal/configfmt/textenc"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	"github.com/azzzooiho/hearthkeep/internal/textdiff"
)

// Every change to a text file made in the panel keeps the version before
// it. Changes made elsewhere (by the game, over SFTP) are noticed the next
// time the panel writes the file or starts the server.
const (
	keepVersions = 50
	// maxVersionSize is the largest file whose versions are kept.
	maxVersionSize = 512 << 10
)

// ErrVersionNotFound is returned for an unknown version of a file.
var ErrVersionNotFound = errors.New("that version is no longer kept")

type editKey struct{}

type edit struct{ by, source string }

// WithEditor names the user behind changes made with ctx.
func WithEditor(ctx context.Context, by string) context.Context {
	return context.WithValue(ctx, editKey{}, edit{by: by, source: store.VersionPanel})
}

// editing says how the user changes files with ctx.
func editing(ctx context.Context, source string) context.Context {
	e, _ := ctx.Value(editKey{}).(edit)
	e.source = source
	return context.WithValue(ctx, editKey{}, e)
}

func versionAAD(id, p string) []byte { return []byte("file-version:" + id + ":" + p) }

func cleanPath(p string) string { return strings.TrimPrefix(path.Clean("/"+p), "/") }

func keepsHistory(p string, data []byte) bool {
	return len(data) > 0 && len(data) <= maxVersionSize && !strings.HasPrefix(p, ".hearthkeep/")
}

// noticeOutside records the content a file has now, if it is not what the
// panel last saw. Without any version yet, one is only made when the file
// is about to change.
func (m *Manager) noticeOutside(ctx context.Context, id, p string, now []byte, changing bool) {
	p = cleanPath(p)
	if m.d.Box == nil || !keepsHistory(p, now) {
		return
	}
	last, err := m.d.Store.FileVersionBefore(ctx, id, p, 0)
	switch {
	case errors.Is(err, store.ErrNotFound):
		if changing {
			m.addVersion(ctx, id, p, now, edit{source: store.VersionBefore})
		}
		return
	case err != nil:
		m.d.Log.Warn("read the file history", "instance", id, "file", p, "err", err)
		return
	}
	if last.SHA256 == hashOf(now) {
		return
	}
	if old, err := m.d.Box.Open(last.ContentEnc, versionAAD(id, p)); err == nil && sameSettings(p, old, now) {
		return
	}
	m.addVersion(ctx, id, p, now, edit{source: store.VersionOutside})
}

// recordEdit stores what the panel just wrote.
func (m *Manager) recordEdit(ctx context.Context, id, p string, data []byte) {
	p = cleanPath(p)
	if m.d.Box == nil || !keepsHistory(p, data) {
		return
	}
	e, ok := ctx.Value(editKey{}).(edit)
	if !ok {
		e.source = store.VersionPanel
	}
	m.addVersion(ctx, id, p, data, e)
}

// addVersion never fails the change it belongs to; it only logs.
func (m *Manager) addVersion(ctx context.Context, id, p string, data []byte, e edit) {
	enc, err := m.d.Box.Seal(data, versionAAD(id, p))
	if err == nil {
		err = m.d.Store.AddFileVersion(context.WithoutCancel(ctx), store.FileVersion{
			InstanceID: id, Path: p, CreatedAt: time.Now(), CreatedBy: e.by, Source: e.source, SHA256: hashOf(data), ContentEnc: enc,
		}, keepVersions)
	}
	if err != nil {
		m.d.Log.Warn("keep a version of a file", "instance", id, "file", p, "err", err)
	}
}

// settingLines returns a .properties file's lines without comments, sorted:
// Minecraft writes the file again in its own order at every start.
func settingLines(data []byte) []string {
	var out []string
	for _, l := range textdiff.Lines(plainText(data)) {
		if t := strings.TrimSpace(l); t != "" && t[0] != '#' && t[0] != '!' {
			out = append(out, t)
		}
	}
	slices.Sort(out)
	return out
}

func isProperties(p string) bool { return strings.EqualFold(path.Ext(p), ".properties") }

func sameSettings(p string, a, b []byte) bool {
	if isProperties(p) {
		return slices.Equal(settingLines(a), settingLines(b))
	}
	trim := func(d []byte) string {
		ls := textdiff.Lines(plainText(d))
		for i := range ls {
			ls[i] = strings.TrimSpace(ls[i])
		}
		return strings.Join(slices.DeleteFunc(ls, func(l string) bool { return l == "" }), "\n")
	}
	return trim(a) == trim(b)
}

func plainText(data []byte) string {
	if _, text, err := textenc.Detect(data); err == nil && utf8.Valid(text) && bytes.IndexByte(text, 0) < 0 {
		return string(text)
	}
	return ""
}

// FileVersions lists the versions of a server's files, newest first; an
// empty path lists all files.
func (m *Manager) FileVersions(ctx context.Context, id, p string) ([]store.FileVersion, error) {
	if err := m.checkInstance(ctx, id); err != nil {
		return nil, err
	}
	if p != "" {
		p = cleanPath(p)
	}
	return m.d.Store.FileVersions(ctx, id, p, 200)
}

// FileVersion describes one version, without its content.
func (m *Manager) FileVersion(ctx context.Context, id string, version int64) (store.FileVersion, error) {
	v, err := m.d.Store.FileVersion(ctx, id, version)
	if errors.Is(err, store.ErrNotFound) {
		return v, ErrVersionNotFound
	}
	return v, err
}

// VersionDiff returns what a version changed compared to the one before
// it. Values that look like passwords are hidden.
func (m *Manager) VersionDiff(ctx context.Context, id string, version int64) ([]textdiff.Line, error) {
	in, err := m.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	v, err := m.FileVersion(ctx, id, version)
	if err != nil {
		return nil, err
	}
	now, err := m.d.Box.Open(v.ContentEnc, versionAAD(id, v.Path))
	if err != nil {
		return nil, err
	}
	var old []byte
	prev, err := m.d.Store.FileVersionBefore(ctx, id, v.Path, v.ID)
	switch {
	case errors.Is(err, store.ErrNotFound):
		if v.Source == store.VersionBefore {
			return []textdiff.Line{}, nil
		}
	case err != nil:
		return nil, err
	default:
		if old, err = m.d.Box.Open(prev.ContentEnc, versionAAD(id, v.Path)); err != nil {
			return nil, err
		}
	}
	lines := func(d []byte) []string {
		if isProperties(v.Path) {
			return settingLines(d)
		}
		if strings.EqualFold(path.Ext(v.Path), ".ini") {
			return unpackLines(textdiff.Lines(plainText(d)))
		}
		return textdiff.Lines(plainText(d))
	}
	sec, err := m.openSecrets(in)
	if err != nil {
		return nil, err
	}
	diff := textdiff.Diff(lines(old), lines(now), 2)
	for i := range diff {
		diff[i].Text = hideSecrets(diff[i].Text, sec)
	}
	return diff, nil
}

// unpackLines puts each value of an entry like OptionSettings=(A=1,B=2) on
// a line of its own, so a diff shows which one changed and every password
// in it is hidden.
func unpackLines(lines []string) []string {
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		key, fields, ok := ini.Unpack(l)
		if !ok {
			out = append(out, l)
			continue
		}
		out = append(out, key+"=(")
		for _, f := range fields {
			out = append(out, "  "+strings.TrimSpace(f))
		}
		out = append(out, ")")
	}
	return out
}

const hidden = "••••••"

var secretLineRe = regexp.MustCompile(`(?i)^(.*?(?:passw|passphrase|secret|token|api[_-]?key|auth[_-]?key|private[_-]?key|webhook)[^=:]*[=:]\s*)(.*)$`)

// hideSecrets hides the value of a line whose key looks like a password,
// and any of the panel's own secrets.
func hideSecrets(line string, secrets map[string]string) string {
	if g := secretLineRe.FindStringSubmatch(line); g != nil && strings.Trim(g[2], `"', `) != "" {
		return g[1] + hidden
	}
	for _, s := range secrets {
		if s != "" {
			line = strings.ReplaceAll(line, s, hidden)
		}
	}
	return line
}

// RestoreVersion puts a file back to an earlier version. The current
// content stays in the history, so this can be undone too.
func (m *Manager) RestoreVersion(ctx context.Context, id string, version int64) (store.FileVersion, error) {
	v, err := m.FileVersion(ctx, id, version)
	if err != nil {
		return v, err
	}
	if err := m.checkInstance(ctx, id); err != nil {
		return v, err
	}
	if err := m.notInstalling(id); err != nil {
		return v, err
	}
	data, err := m.d.Box.Open(v.ContentEnc, versionAAD(id, v.Path))
	if err != nil {
		return v, err
	}
	if err := m.checkLocked(ctx, id, v.Path); err != nil {
		return v, err
	}
	cur, _, err := m.readFile(ctx, id, v.Path)
	if err != nil {
		return v, fileErr(err)
	}
	if bytes.Equal(cur, data) {
		return v, nil
	}
	return v, m.writeVersioned(editing(ctx, store.VersionUndo), id, v.Path, cur, data)
}

// writeVersioned writes a text file and keeps the version it replaces.
func (m *Manager) writeVersioned(ctx context.Context, id, p string, old, data []byte) error {
	m.noticeOutside(ctx, id, p, old, true)
	if err := m.writeFile(ctx, id, p, data); err != nil {
		return fileErr(err)
	}
	m.recordEdit(ctx, id, p, data)
	return nil
}

// IsConfigFile reports whether the instance's settings form uses the file.
func (m *Manager) IsConfigFile(ctx context.Context, id, p string) bool {
	in, err := m.Get(ctx, id)
	if err != nil {
		return false
	}
	t, err := m.Template(in)
	return err == nil && isConfigFile(t, p)
}

func isConfigFile(t *templates.Template, p string) bool { return t.ConfigFile(cleanPath(p)) != nil }
