// SPDX-License-Identifier: AGPL-3.0-or-later

package ini

import (
	"testing"
)

const serverCfg = "\xEF\xBB\xBF[SERVER]\r\nNAME=My server\r\n; a comment\r\nTCP_PORT=9600\r\n\r\n[WEATHER_0]\r\nGRAPHICS=3_clear\r\n"

func TestRoundTripKeepsEverything(t *testing.T) {
	for _, in := range []string{serverCfg, "a=1\n[S]\nb=2", "", "\n\n", "[S]\n# x\n  k = v with = sign  \n"} {
		if got := string(Parse([]byte(in)).Bytes()); got != in {
			t.Errorf("round trip changed %q to %q", in, got)
		}
	}
}

func TestGetSet(t *testing.T) {
	f := Parse([]byte(serverCfg))
	if v, ok := f.Get("server.name"); !ok || v != "My server" {
		t.Fatalf("get: %q %v", v, ok)
	}
	f.Set("SERVER.TCP_PORT", "9700")
	f.Set("SERVER.UDP_PORT", "9701")
	f.Set("PRACTICE.INFINITE", "1")
	want := "\xEF\xBB\xBF[SERVER]\r\nNAME=My server\r\n; a comment\r\nTCP_PORT=9700\r\nUDP_PORT=9701\r\n\r\n[WEATHER_0]\r\nGRAPHICS=3_clear\r\n\r\n[PRACTICE]\r\nINFINITE=1\r\n"
	if got := string(f.Bytes()); got != want {
		t.Fatalf("got\n%q\nwant\n%q", got, want)
	}
}

func TestDuplicatesAndTopLevel(t *testing.T) {
	f := Parse([]byte("x=1\n[S]\nk=a\nk=b\n"))
	if v, _ := f.Get("S.k"); v != "b" {
		t.Fatalf("last value wins: %q", v)
	}
	f.Set("S.K", "c")
	f.Set("y", "2")
	if got := string(f.Bytes()); got != "x=1\ny=2\n[S]\nk=c\n" {
		t.Fatalf("got %q", got)
	}
	f = Parse([]byte("[S]\nk=1\n"))
	f.Set("top", "1")
	if got := string(f.Bytes()); got != "top=1\n[S]\nk=1\n" {
		t.Fatalf("got %q", got)
	}
}

func TestSections(t *testing.T) {
	f := Parse([]byte("[CAR_0]\nMODEL=a\n\n[CAR_1]\nMODEL=b\n"))
	if s := f.Sections(); len(s) != 2 || s[1] != "CAR_1" {
		t.Fatalf("sections %v", s)
	}
	f.DeleteSection("car_0")
	f.AppendSection("CAR_2", []Entry{{"MODEL", "c"}, {"SKIN", ""}})
	if got := string(f.Bytes()); got != "[CAR_1]\nMODEL=b\n\n[CAR_2]\nMODEL=c\nSKIN=\n" {
		t.Fatalf("got %q", got)
	}
	if e := f.Entries("CAR_2"); len(e) != 2 || e[0].Value != "c" {
		t.Fatalf("entries %v", e)
	}
}

func FuzzParse(f *testing.F) {
	f.Add(serverCfg)
	f.Fuzz(func(t *testing.T, s string) {
		if got := string(Parse([]byte(s)).Bytes()); got != s {
			// Lone \r without \n and mixed endings are normalised only when
			// the file has CRLF; otherwise the output must be identical.
			if !containsCR(s) {
				t.Fatalf("round trip changed %q to %q", s, got)
			}
		}
	})
}

func containsCR(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] == '\r' {
			return true
		}
	}
	return false
}
