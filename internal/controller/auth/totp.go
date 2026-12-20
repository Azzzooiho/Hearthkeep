// SPDX-License-Identifier: AGPL-3.0-or-later

package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1" //nolint:gosec // RFC 6238 TOTP uses HMAC-SHA1, which authenticator apps expect
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/controller/store"
)

// Two-step login uses time-based one-time passwords (RFC 6238) with the
// defaults every authenticator app supports: HMAC-SHA1, 6 digits, 30-second
// steps.
const (
	totpPeriod = 30
	totpDigits = 6
	// totpSkew accepts the code from one step before and after, for clocks
	// that are a little off.
	totpSkew = 1
)

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

// NewTOTPSecret returns a random 160-bit secret.
func NewTOTPSecret() []byte {
	b := make([]byte, 20)
	_, _ = rand.Read(b)
	return b
}

// TOTPSecretText is the secret as people type it into an app: base32 in
// groups of four.
func TOTPSecretText(secret []byte) string {
	s := b32.EncodeToString(secret)
	var parts []string
	for len(s) > 4 {
		parts = append(parts, s[:4])
		s = s[4:]
	}
	return strings.Join(append(parts, s), " ")
}

// TOTPURI is the otpauth:// link that QR codes carry.
func TOTPURI(issuer, account string, secret []byte) string {
	label := url.PathEscape(issuer + ":" + account)
	q := url.Values{
		"secret": {b32.EncodeToString(secret)}, "issuer": {issuer},
		"algorithm": {"SHA1"}, "digits": {fmt.Sprint(totpDigits)}, "period": {fmt.Sprint(totpPeriod)},
	}
	return "otpauth://totp/" + label + "?" + q.Encode()
}

// TOTPCode is the code for one time step.
func TOTPCode(secret []byte, step int64) string {
	mac := hmac.New(sha1.New, secret)
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(step)) //nolint:gosec // steps are positive
	mac.Write(msg[:])
	sum := mac.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	n := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	return fmt.Sprintf("%0*d", totpDigits, n%1_000_000)
}

// TOTPStep is the time step a moment falls in.
func TOTPStep(t time.Time) int64 { return t.Unix() / totpPeriod }

// VerifyTOTP checks a code against the steps around now and returns the
// step it matched. Steps at or before lastStep are refused, so a code
// cannot be used twice.
func VerifyTOTP(secret []byte, code string, now time.Time, lastStep int64) (int64, bool) {
	code = strings.ReplaceAll(strings.TrimSpace(code), " ", "")
	if len(code) != totpDigits {
		return 0, false
	}
	cur := TOTPStep(now)
	for s := cur - totpSkew; s <= cur+totpSkew; s++ {
		if s <= lastStep {
			continue
		}
		if subtle.ConstantTimeCompare([]byte(TOTPCode(secret, s)), []byte(code)) == 1 {
			return s, true
		}
	}
	return 0, false
}

// NewRecoveryCodes returns n one-time codes like "k7q2m-x9fpa".
func NewRecoveryCodes(n int) []string {
	const alphabet = "abcdefghjkmnpqrstuvwxyz23456789"
	out := make([]string, n)
	for i := range out {
		b := make([]byte, 10)
		_, _ = rand.Read(b)
		for j := range b {
			b[j] = alphabet[int(b[j])%len(alphabet)]
		}
		out[i] = string(b[:5]) + "-" + string(b[5:])
	}
	return out
}

// HashRecoveryCode hashes a recovery code for storage. Codes have about 49
// bits of randomness and are used once, so a plain hash is enough; the
// login throttle limits guessing.
func HashRecoveryCode(code string) []byte {
	c := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(code), " ", ""))
	if len(c) == 10 && !strings.Contains(c, "-") {
		c = c[:5] + "-" + c[5:]
	}
	h := sha256.Sum256([]byte("hearthkeep-recovery:" + c))
	return h[:]
}

// Who must use two-step login (the panel setting security.require_two_factor).
const (
	TwoFactorOff      = "off"
	TwoFactorAdmins   = "admins"
	TwoFactorEveryone = "everyone"
	// TwoFactorPolicyKey is the panel setting that holds the policy.
	TwoFactorPolicyKey = "security.require_two_factor"
)

// TwoFactorRequired says whether policy makes u use two-step login.
func TwoFactorRequired(policy string, u store.User) bool {
	switch policy {
	case TwoFactorEveryone:
		return true
	case TwoFactorAdmins:
		return u.IsAdmin
	}
	return false
}

// TwoFactorPolicy reads the policy from the panel settings.
func TwoFactorPolicy(ctx context.Context, st *store.Store) string {
	v, err := st.GetSetting(ctx, TwoFactorPolicyKey)
	if err != nil {
		return TwoFactorOff
	}
	return v
}

var sixDigits = regexp.MustCompile(`^[0-9]{6}$`)

// CheckSecondFactor checks a code from the user's authenticator app, or one
// of their recovery codes. Either works once. recovery says a recovery code
// was used.
func CheckSecondFactor(ctx context.Context, st *store.Store, box store.Sealer, userID int64, code string, now time.Time) (ok, recovery bool, err error) {
	code = strings.TrimSpace(code)
	if sixDigits.MatchString(strings.ReplaceAll(code, " ", "")) {
		secret, last, err := st.TOTPSecret(ctx, box, userID)
		if err != nil {
			return false, false, err
		}
		step, ok := VerifyTOTP(secret, code, now, last)
		if !ok {
			return false, false, nil
		}
		ok, err = st.UseTOTPStep(ctx, userID, step)
		return ok, false, err
	}
	ok, err = st.UseRecoveryCode(ctx, userID, HashRecoveryCode(code))
	return ok, ok, err
}
