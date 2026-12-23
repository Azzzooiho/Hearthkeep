// SPDX-License-Identifier: AGPL-3.0-or-later

package jsonkv

import (
	"bytes"
	"strings"
	"testing"

	"github.com/azzzooiho/hearthkeep/internal/configfmt/textenc"
)

const settings = `{
    "serverName": "My server",
    "adminPassword": "",
    "trackMedalsRequirement": 3,
    "isRaceLocked": 1,
    "configVersion": 1
}
`

func TestUTF16RoundTripKeepsEncodingOrderAndTypes(t *testing.T) {
	in := textenc.Encode(UTF16LE, []byte(settings))
	f := Parse(in, "")
	if f.Err() != nil || f.Encoding() != UTF16LE {
		t.Fatalf("parse: %v %s", f.Err(), f.Encoding())
	}
	if v, ok := f.Get("serverName"); !ok || v != "My server" {
		t.Fatalf("serverName = %q %v", v, ok)
	}
	if !bytes.Equal(f.Bytes(), in) {
		t.Fatalf("unchanged file was rewritten:\n%q", f.Bytes())
	}
	f.Set("serverName", "Club night é")
	f.Set("trackMedalsRequirement", "2")
	f.Set("isRaceLocked", "false") // a number stays a number: 0
	f.Set("adminPassword", "1234") // a string stays a string
	out := f.Bytes()
	if !bytes.HasPrefix(out, []byte{0xFF, 0xFE}) {
		t.Fatalf("lost the BOM: % x", out[:4])
	}
	_, text, err := textenc.Detect(out)
	if err != nil {
		t.Fatal(err)
	}
	want := `{
    "serverName": "Club night é",
    "adminPassword": "1234",
    "trackMedalsRequirement": 2,
    "isRaceLocked": 0,
    "configVersion": 1
}
`
	if string(text) != want {
		t.Fatalf("got\n%s\nwant\n%s", text, want)
	}
}

func TestNestedPathsAndNewKeys(t *testing.T) {
	f := Parse([]byte(`{"track":"monza","sessions":[{"sessionType":"P","sessionDurationMinutes":20}]}`), "")
	if v, _ := f.Get("sessions.0.sessionType"); v != "P" {
		t.Fatalf("got %q", v)
	}
	if err := f.SetKind("sessions.0.sessionDurationMinutes", "30", Auto); err != nil {
		t.Fatal(err)
	}
	if err := f.SetKind("sessions.3.sessionType", "R", Auto); err == nil {
		t.Fatal("set a missing array element")
	}
	_ = f.SetKind("lanDiscovery", "0", Auto)
	_ = f.SetKind("password", "0042", String)
	if v, _ := f.Get("sessions.0.sessionDurationMinutes"); v != "30" {
		t.Fatalf("got %q", v)
	}
	out := string(f.Bytes())
	for _, s := range []string{`"lanDiscovery": 0`, `"password": "0042"`, `"sessionDurationMinutes": 30`} {
		if !bytes.Contains([]byte(out), []byte(s)) {
			t.Fatalf("missing %s in\n%s", s, out)
		}
	}
	if err := f.SetKind("track", "abc", Number); err == nil {
		t.Fatal("wrote text as a number")
	}
}

func TestEmptyFileUsesNewEncoding(t *testing.T) {
	f := Parse(nil, UTF16LE)
	f.Set("udpPort", "9231")
	_, text, _ := textenc.Detect(f.Bytes())
	if f.Encoding() != UTF16LE || string(text) != "{\n    \"udpPort\": 9231\n}\n" {
		t.Fatalf("%s %q", f.Encoding(), text)
	}
}

func TestBrokenFileIsKept(t *testing.T) {
	in := []byte(`{"a": 1,,}`)
	f := Parse(in, "")
	if f.Err() == nil {
		t.Fatal("no error")
	}
	f.Set("a", "2")
	if !bytes.Equal(f.Bytes(), in) {
		t.Fatal("broken file was changed")
	}
}

func TestUTF16WithoutBOMAndUTF8BOM(t *testing.T) {
	for _, enc := range []Encoding{UTF16LENo, UTF8BOM, UTF16BE} {
		in := textenc.Encode(enc, []byte("{\n    \"a\": \"x\"\n}\n"))
		f := Parse(in, "")
		if f.Encoding() != enc {
			t.Fatalf("%s detected as %s", enc, f.Encoding())
		}
		if v, _ := f.Get("a"); v != "x" || !bytes.Equal(f.Bytes(), in) {
			t.Fatalf("%s: %q", enc, f.Bytes())
		}
	}
}

func FuzzParse(f *testing.F) {
	f.Add([]byte(settings))
	f.Add(textenc.Encode(UTF16LE, []byte(settings)))
	f.Fuzz(func(t *testing.T, data []byte) {
		p := Parse(data, "")
		_ = p.Bytes()
		p.Set("a.b", "1")
		_ = p.Bytes()
	})
}

func TestBoolSwitchStoredAsNumber(t *testing.T) {
	f := Parse([]byte(`{"isRaceLocked": 1}`), "")
	if err := f.SetKind("isRaceLocked", "false", Bool); err != nil {
		t.Fatal(err)
	}
	if err := f.SetKind("newFlag", "true", Bool); err != nil {
		t.Fatal(err)
	}
	if got := string(f.Bytes()); !strings.Contains(got, `"isRaceLocked": 0`) || !strings.Contains(got, `"newFlag": true`) {
		t.Fatalf("got %s", got)
	}
}

func TestNamedElements(t *testing.T) {
	f := Parse([]byte(`{"sessions": [{"type": "P", "min": 5, "odd": true}, {"type": "R", "min": 20}]}`), UTF8)
	if v, ok := f.Get("sessions.type=R.min"); !ok || v != "20" {
		t.Errorf("get: %q %v", v, ok)
	}
	if _, ok := f.Get("sessions.type=Q.min"); ok {
		t.Error("found a session that is not there")
	}
	if err := f.SetKind("sessions.type=Q.min", "10", Number); err != nil {
		t.Fatal(err)
	}
	if v, _ := f.Get("sessions.1.type"); v != "Q" {
		t.Errorf("Q is not between P and R: %s", f.Bytes())
	}
	f.Remove("sessions.type=P")
	f.Remove("sessions.type=X")
	f.Remove("nothing.here")
	if v, _ := f.Get("sessions.0.type"); v != "Q" {
		t.Errorf("after removing P: %s", f.Bytes())
	}
	raw, ok := f.Raw("sessions.type=R")
	if !ok || !strings.Contains(string(raw), `"min": 20`) {
		t.Errorf("raw: %s", raw)
	}
	if err := f.SetRaw("sessions", []byte(`[]`)); err != nil {
		t.Fatal(err)
	}
	if err := f.SetRaw("more", []byte(`{"n": 1.50}`)); err != nil {
		t.Fatal(err)
	}
	if got := string(f.Bytes()); !strings.Contains(got, `"sessions": []`) || !strings.Contains(got, "1.50") {
		t.Errorf("%s", got)
	}
	if f.SetRaw("x", []byte(`{`)) == nil {
		t.Error("broken JSON was taken")
	}
}
