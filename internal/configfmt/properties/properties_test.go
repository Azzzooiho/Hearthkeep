// SPDX-License-Identifier: AGPL-3.0-or-later

package properties

import (
	"strings"
	"testing"
)

// A trimmed server.properties as Minecraft writes it.
const serverProps = `#Minecraft server properties
#Sat Dec 12 10:00:00 UTC 2026
allow-flight=false
level-type=minecraft\:normal
motd=A Minecraft Server
server-port=25565
generator-settings={}
rcon.password=
`

func TestRoundTripUnchanged(t *testing.T) {
	f := Parse([]byte(serverProps))
	if got := string(f.Bytes()); got != serverProps {
		t.Fatalf("round trip changed the file:\n%s", got)
	}
}

func TestGetUnescapes(t *testing.T) {
	f := Parse([]byte(serverProps))
	cases := map[string]string{
		"level-type":         "minecraft:normal",
		"motd":               "A Minecraft Server",
		"generator-settings": "{}",
		"rcon.password":      "",
	}
	for k, want := range cases {
		if got, ok := f.Get(k); !ok || got != want {
			t.Errorf("Get(%q) = %q, %v; want %q", k, got, ok, want)
		}
	}
	if _, ok := f.Get("missing"); ok {
		t.Error("Get(missing) reported found")
	}
}

func TestSetRewritesOnlyChangedLines(t *testing.T) {
	f := Parse([]byte(serverProps))
	f.Set("server-port", "25570")
	f.Set("motd", "A Minecraft Server") // unchanged: kept as is
	f.Set("enable-rcon", "true")        // new: appended
	got := string(f.Bytes())
	want := strings.Replace(serverProps, "server-port=25565", "server-port=25570", 1) + "enable-rcon=true\n"
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestEscapingRoundTrip(t *testing.T) {
	values := []string{
		"  leading spaces",
		"colon: and = equals # hash ! bang",
		`back\slash`,
		"tab\tnewline\nend",
		"§6Gold §lbold ünïcödé ✓",
		"\x01control",
	}
	for _, v := range values {
		f := Parse(nil)
		f.Set("motd", v)
		g := Parse(f.Bytes())
		if got, _ := g.Get("motd"); got != v {
			t.Errorf("value %q came back as %q (file %q)", v, got, f.Bytes())
		}
	}
}

func TestSeparatorsContinuationsAndDuplicates(t *testing.T) {
	in := "a = 1\nb:2\nc 3\nlong=one \\\n    two\n! bang comment\nd=\\u0041\\u00e9\na=last\n"
	f := Parse([]byte(in))
	want := map[string]string{"a": "last", "b": "2", "c": "3", "long": "one two", "d": "Aé"}
	for k, v := range want {
		if got, _ := f.Get(k); got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
	if got := strings.Join(f.Keys(), ","); got != "a,b,c,long,d" {
		t.Errorf("Keys = %s", got)
	}
	if string(f.Bytes()) != in {
		t.Errorf("round trip changed the file: %q", f.Bytes())
	}
	f.Set("a", "new")
	if got := string(f.Bytes()); strings.Count(got, "a=") != 1 || !strings.HasPrefix(got, "a=new\n") {
		t.Errorf("duplicate keys not collapsed into the first: %q", got)
	}
	f.Delete("b")
	if _, ok := f.Get("b"); ok {
		t.Error("Delete left the key")
	}
}

func TestCRLFAndBOM(t *testing.T) {
	in := "\xef\xbb\xbf#c\r\nk=v\r\n"
	f := Parse([]byte(in))
	if got, _ := f.Get("k"); got != "v" {
		t.Fatalf("k = %q", got)
	}
	f.Set("x", "y")
	if got := string(f.Bytes()); got != "#c\r\nk=v\r\nx=y\r\n" {
		t.Fatalf("got %q", got)
	}
}

func FuzzParse(f *testing.F) {
	f.Add([]byte(serverProps))
	f.Add([]byte("a\\\n"))
	f.Add([]byte("\\u12"))
	f.Fuzz(func(t *testing.T, data []byte) {
		p := Parse(data)
		// Parsing what we write must give the same entries.
		q := Parse(p.Bytes())
		pm, qm := p.Map(), q.Map()
		if len(pm) != len(qm) {
			t.Fatalf("entry count changed: %d vs %d", len(pm), len(qm))
		}
		for k, v := range pm {
			if qm[k] != v {
				t.Fatalf("key %q: %q vs %q", k, v, qm[k])
			}
		}
		// Setting a value always reads back.
		p.Set("hk-test", "v=1:2")
		if got, _ := Parse(p.Bytes()).Get("hk-test"); got != "v=1:2" {
			t.Fatalf("Set did not read back: %q", got)
		}
	})
}
