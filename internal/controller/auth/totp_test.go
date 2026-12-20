// SPDX-License-Identifier: AGPL-3.0-or-later

package auth

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

// RFC 6238 appendix B, SHA-1, truncated to 6 digits.
func TestTOTPMatchesRFC6238(t *testing.T) {
	secret := []byte("12345678901234567890")
	for unix, want := range map[int64]string{
		59: "287082", 1111111109: "081804", 1111111111: "050471",
		1234567890: "005924", 2000000000: "279037", 20000000000: "353130",
	} {
		if got := TOTPCode(secret, TOTPStep(time.Unix(unix, 0))); got != want {
			t.Errorf("t=%d: got %s, want %s", unix, got, want)
		}
	}
}

func TestVerifyTOTP(t *testing.T) {
	secret := NewTOTPSecret()
	now := time.Unix(1_800_000_000, 0)
	step := TOTPStep(now)
	code := TOTPCode(secret, step)
	got, ok := VerifyTOTP(secret, " "+code[:3]+" "+code[3:], now, 0)
	if !ok || got != step {
		t.Fatalf("current code refused: %v %d", ok, got)
	}
	if _, ok := VerifyTOTP(secret, code, now, step); ok {
		t.Fatal("a used code was accepted again")
	}
	if _, ok := VerifyTOTP(secret, TOTPCode(secret, step-1), now, 0); !ok {
		t.Fatal("the previous step's code was refused")
	}
	if _, ok := VerifyTOTP(secret, TOTPCode(secret, step-2), now, 0); ok {
		t.Fatal("a code from a minute ago was accepted")
	}
	if _, ok := VerifyTOTP(secret, "12345", now, 0); ok {
		t.Fatal("a short code was accepted")
	}
}

func TestTOTPURIAndText(t *testing.T) {
	secret := bytes.Repeat([]byte{0xff}, 20)
	uri := TOTPURI("Hearthkeep", "alex", secret)
	if !strings.HasPrefix(uri, "otpauth://totp/Hearthkeep:alex?") || !strings.Contains(uri, "secret=77777777") {
		t.Fatal(uri)
	}
	if txt := TOTPSecretText(secret); strings.ReplaceAll(txt, " ", "") != strings.Repeat("7", 32) || len(strings.Fields(txt)) != 8 {
		t.Fatal(txt)
	}
}

func TestRecoveryCodes(t *testing.T) {
	codes := NewRecoveryCodes(10)
	seen := map[string]bool{}
	for _, c := range codes {
		if len(c) != 11 || c[5] != '-' || seen[c] {
			t.Fatalf("bad or repeated code %q", c)
		}
		seen[c] = true
	}
	c := codes[0]
	if !bytes.Equal(HashRecoveryCode(c), HashRecoveryCode(" "+strings.ToUpper(strings.Replace(c, "-", "", 1)))) {
		t.Fatal("typing a code without its dash or in capitals should still match")
	}
}
