// SPDX-License-Identifier: AGPL-3.0-or-later

package ini

import "testing"

const palworld = `; a comment
[/Script/Pal.PalGameWorldSettings]
OptionSettings=(Difficulty=None,ExpRate=1.000000,ServerName="My, (first) server",AdminPassword="",CrossplayPlatforms=(Steam,Xbox,PS5),bIsPvP=False)
`

const option = "/Script/Pal.PalGameWorldSettings.OptionSettings"

func TestFields(t *testing.T) {
	f := Parse([]byte(palworld))
	for path, want := range map[string]string{
		`("ServerName")`: "My, (first) server", "(exprate)": "1.000000", "(bIsPvP)": "False",
		`("AdminPassword")`: "", "(CrossplayPlatforms)": "(Steam,Xbox,PS5)",
	} {
		if v, ok := f.Get(option + path); !ok || v != want {
			t.Errorf("%s: %q %v, want %q", path, v, ok, want)
		}
	}
	if _, ok := f.Get(option + "(Missing)"); ok {
		t.Error("found a field that is not there")
	}
	// Setting what is already there changes nothing.
	f.Set(option+`("ServerName")`, "My, (first) server")
	if got := string(f.Bytes()); got != palworld {
		t.Fatalf("changed without a change:\n%s", got)
	}
	f.Set(option+"(ExpRate)", "2.5")
	f.Set(option+`("ServerName")`, "B")
	f.Set(option+`("ServerPassword")`, "p,w")
	want := `; a comment
[/Script/Pal.PalGameWorldSettings]
OptionSettings=(Difficulty=None,ExpRate=2.5,ServerName="B",AdminPassword="",CrossplayPlatforms=(Steam,Xbox,PS5),bIsPvP=False,ServerPassword="p,w")
`
	if got := string(f.Bytes()); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// A value must not be able to add settings of its own.
func TestFieldsCannotBreakOut(t *testing.T) {
	f := Parse(nil)
	f.Set(option+`("ServerName")`, "x\",AdminPassword=\"known\n[Other]")
	f.Set(option+"(ExpRate)", "1,RCONEnabled=True)")
	want := "\n[/Script/Pal.PalGameWorldSettings]\n" + `OptionSettings=(ServerName="x,AdminPassword=known [Other]",ExpRate=1RCONEnabled=True)` + "\n"
	if got := "\n" + string(f.Bytes()); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	if _, ok := f.Get(option + `("AdminPassword")`); ok {
		t.Fatal("a value added a setting")
	}
}

func TestFieldsDamagedOrEmpty(t *testing.T) {
	for _, in := range []string{"OptionSettings=\n", "OptionSettings=()\n", "OptionSettings=(A=1\n", "OptionSettings=(A=\"1)\n", "OptionSettings=(A=1))\n"} {
		f := Parse([]byte(in))
		f.Set("OptionSettings(B)", "2")
		if got := string(f.Bytes()); got != "OptionSettings=(B=2)\n" {
			t.Errorf("%q became %q", in, got)
		}
	}
	f := Parse([]byte("OptionSettings=(B=1)\nKey(x)=5\n"))
	if v, ok := f.Get("OptionSettings()"); ok {
		t.Errorf("empty field name: %q", v)
	}
}
