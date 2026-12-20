// SPDX-License-Identifier: AGPL-3.0-or-later

package yamlkv

import "testing"

const extra = `# Enable AFK autokick
EnableAntiAfk: true
ServerDescription: ''
RconPort: 0 # 0 disables
ValidateDlcOwnership: []
AiParams:
  MaxAiTargetCount: 300
`

func TestGetSet(t *testing.T) {
	f := Parse([]byte(extra))
	for k, want := range map[string]string{"EnableAntiAfk": "true", "ServerDescription": "", "RconPort": "0"} {
		if v, ok := f.Get(k); !ok || v != want {
			t.Errorf("%s = %q %v", k, v, ok)
		}
	}
	if _, ok := f.Get("AiParams"); ok {
		t.Error("a block is not a scalar")
	}
	if _, ok := f.Get("MaxAiTargetCount"); ok {
		t.Error("nested keys are not top-level")
	}
	f.Set("RconPort", "9700")
	f.Set("ServerDescription", "Fast: laps # and fun")
	f.Set("EnableAi", "false")
	want := `# Enable AFK autokick
EnableAntiAfk: true
ServerDescription: 'Fast: laps # and fun'
RconPort: 9700
ValidateDlcOwnership: []
AiParams:
  MaxAiTargetCount: 300
EnableAi: false
`
	if got := string(f.Bytes()); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	if v, _ := Parse(f.Bytes()).Get("ServerDescription"); v != "Fast: laps # and fun" {
		t.Fatalf("round trip %q", v)
	}
}

func TestRoundTrip(t *testing.T) {
	for _, in := range []string{extra, "", "a: 1", "\n"} {
		if got := string(Parse([]byte(in)).Bytes()); got != in {
			t.Errorf("%q -> %q", in, got)
		}
	}
}
