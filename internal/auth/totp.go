package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1" //nolint:gosec // RFC 6238 authenticator apps use HMAC-SHA1
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// Time-based one-time passwords (RFC 6238): six digits, thirty-second steps, the
// parameters every authenticator app supports.
const (
	totpDigits = 6
	totpPeriod = 30
	// totpSkew is how many steps either side of now are accepted, for clock drift.
	totpSkew = 1
)

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

// NewTOTPSecret makes a fresh 160-bit secret, base32 encoded as authenticator apps expect.
func NewTOTPSecret() string {
	b := make([]byte, 20)
	rand.Read(b)
	return b32.EncodeToString(b)
}

func totpAt(secret []byte, step int64) string {
	mac := hmac.New(sha1.New, secret)
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(step))
	mac.Write(msg[:])
	sum := mac.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	code := (binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff) % 1_000_000
	return fmt.Sprintf("%0*d", totpDigits, code)
}

// NormalizeCode strips the spaces and dashes people type between groups and ignores case,
// so "K3F9-X2MQ" and "k3f9x2mq" are the same recovery code.
func NormalizeCode(s string) string {
	return strings.ToLower(strings.Map(func(r rune) rune {
		if r == ' ' || r == '-' {
			return -1
		}
		return r
	}, s))
}

// VerifyTOTP checks a code against the secret near now. It returns the time step that
// matched, so the caller can refuse to accept the same step twice (a code someone
// shoulder-surfed is useless once it has been used), and false when nothing matches.
// afterStep is the last step already used; only later steps are accepted.
func VerifyTOTP(secret, code string, now time.Time, afterStep int64) (int64, bool) {
	key, err := b32.DecodeString(strings.ToUpper(strings.TrimSpace(secret)))
	code = NormalizeCode(code)
	if err != nil || len(code) != totpDigits {
		return 0, false
	}
	cur := now.Unix() / totpPeriod
	matched := int64(-1)
	for d := int64(-totpSkew); d <= totpSkew; d++ {
		step := cur + d
		// Compare every step in constant time, so timing does not say which one matched.
		if subtle.ConstantTimeCompare([]byte(totpAt(key, step)), []byte(code)) == 1 && step > afterStep {
			matched = step
		}
	}
	return matched, matched >= 0
}

// TOTPURI is the otpauth:// link a QR code carries.
func TOTPURI(issuer, account, secret string) string {
	label := url.PathEscape(issuer) + ":" + url.PathEscape(account)
	q := url.Values{"secret": {secret}, "issuer": {issuer}, "algorithm": {"SHA1"}, "digits": {"6"}, "period": {"30"}}
	return "otpauth://totp/" + label + "?" + q.Encode()
}

// NewRecoveryCodes makes n single-use codes like "k3f9-x2mq", easy to read out and type.
func NewRecoveryCodes(n int) []string {
	const alphabet = "abcdefghjkmnpqrstuvwxyz23456789" // no look-alikes (i l o 0 1)
	out := make([]string, n)
	for i := range out {
		b := make([]byte, 8)
		rand.Read(b)
		c := make([]byte, 8)
		for j := range c {
			c[j] = alphabet[int(b[j])%len(alphabet)]
		}
		out[i] = string(c[:4]) + "-" + string(c[4:])
	}
	return out
}

// TOTPCode is the code an authenticator app shows at the given time (used by tests and tools).
func TOTPCode(secret string, at time.Time) string {
	key, err := b32.DecodeString(strings.ToUpper(strings.TrimSpace(secret)))
	if err != nil {
		return ""
	}
	return totpAt(key, at.Unix()/totpPeriod)
}
