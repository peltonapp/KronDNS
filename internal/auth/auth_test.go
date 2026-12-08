package auth

import (
	"strings"
	"testing"
	"time"
)

func TestSetupGateRotatesAfterFailures(t *testing.T) {
	g := NewSetupGate()
	first := g.Code()
	for i := 0; i < maxCodeAttempts; i++ {
		if _, ok := g.Verify("WRONG-CODE"); ok {
			t.Fatal("wrong code accepted")
		}
	}
	if g.Code() == first {
		t.Fatal("code was not rotated after repeated failures")
	}
	if _, ok := g.Verify(first); ok {
		t.Fatal("rotated-out code still works")
	}
}

func TestSetupGateAcceptsLooseInput(t *testing.T) {
	g := NewSetupGate()
	c := g.Code()
	typed := " " + string([]byte{c[0] + 32*b2i(c[0] >= 'A' && c[0] <= 'Z')}) + c[1:4] + c[5:] + " " // lowercase first char, no dash
	tok, ok := g.Verify(typed)
	if !ok || !g.Valid(tok) {
		t.Fatalf("loose input rejected: %q", typed)
	}
	g.Close()
	if g.Valid(tok) {
		t.Fatal("token valid after Close")
	}
}

func b2i(b bool) byte {
	if b {
		return 1
	}
	return 0
}

func TestLimiter(t *testing.T) {
	l := NewLimiter(3, time.Minute)
	for i := 0; i < 3; i++ {
		l.Fail("k")
	}
	if !l.Blocked("k") {
		t.Fatal("not blocked")
	}
	l.Reset("k")
	if l.Blocked("k") {
		t.Fatal("still blocked after reset")
	}
}

func TestClosedGateRejectsEverything(t *testing.T) {
	g := NewSetupGate()
	g.Close()
	if _, ok := g.Verify(""); ok {
		t.Fatal("empty code accepted after Close")
	}
	if _, ok := g.Verify("AAAA-AAAA"); ok {
		t.Fatal("code accepted after Close")
	}
}

func TestAnnounceBannerIsProminent(t *testing.T) {
	var buf strings.Builder
	g := NewSetupGate()
	g.out = &buf
	g.Announce("http://localhost:8080")
	out := buf.String()
	for _, want := range []string{"SETUP CODE: " + g.Code(), ">>>", "http://localhost:8080", "====="} {
		if !strings.Contains(out, want) {
			t.Errorf("banner missing %q:\n%s", want, out)
		}
	}
	if strings.Count(out, "\n") < 10 {
		t.Error("banner should have breathing room around it")
	}
	g.Close()
	buf.Reset()
	g.Announce("x")
	if buf.Len() != 0 {
		t.Error("a closed gate must not print a code")
	}
}

func TestTOTPMatchesRFC6238Vectors(t *testing.T) {
	// RFC 6238 appendix B, SHA-1, secret "12345678901234567890", 8 digits there; we use the
	// last six digits of each value, which is how the 6-digit code is derived.
	secret := b32.EncodeToString([]byte("12345678901234567890"))
	for _, c := range []struct {
		at   int64
		want string
	}{{59, "287082"}, {1111111109, "081804"}, {1111111111, "050471"}, {1234567890, "005924"}, {2000000000, "279037"}} {
		step, ok := VerifyTOTP(secret, c.want, time.Unix(c.at, 0), 0)
		if !ok || step != c.at/30 {
			t.Errorf("t=%d: %s was not accepted (step %d, ok %v)", c.at, c.want, step, ok)
		}
	}
}

func TestTOTPSkewReplayAndJunk(t *testing.T) {
	secret := NewTOTPSecret()
	key, _ := b32.DecodeString(secret)
	now := time.Unix(1_700_000_000, 0)
	cur := now.Unix() / 30
	if _, ok := VerifyTOTP(secret, totpAt(key, cur-1), now, 0); !ok {
		t.Error("the previous step should still work (clock drift)")
	}
	if _, ok := VerifyTOTP(secret, totpAt(key, cur+1), now, 0); !ok {
		t.Error("the next step should work (clock drift)")
	}
	if _, ok := VerifyTOTP(secret, totpAt(key, cur-2), now, 0); ok {
		t.Error("two steps back must not work")
	}
	step, ok := VerifyTOTP(secret, totpAt(key, cur), now, 0)
	if !ok {
		t.Fatal("the current code was refused")
	}
	if _, ok := VerifyTOTP(secret, totpAt(key, cur), now, step); ok {
		t.Error("a code that was already used must not work again")
	}
	if _, ok := VerifyTOTP(secret, " "+totpAt(key, cur)[:3]+" "+totpAt(key, cur)[3:], now, 0); !ok {
		t.Error("spaces between digit groups are fine")
	}
	for _, bad := range []string{"", "12345", "1234567", "abcdef", "000000"} {
		if _, ok := VerifyTOTP(secret, bad, now, 0); ok && bad != totpAt(key, cur) {
			t.Errorf("%q accepted", bad)
		}
	}
	if _, ok := VerifyTOTP("not base32!", "123456", now, 0); ok {
		t.Error("a broken secret must never verify")
	}
}

func TestRecoveryCodesAndURI(t *testing.T) {
	codes := NewRecoveryCodes(10)
	seen := map[string]bool{}
	for _, c := range codes {
		if len(c) != 9 || c[4] != '-' || seen[c] {
			t.Fatalf("bad or repeated code %q", c)
		}
		seen[c] = true
	}
	u := TOTPURI("My KronDNS", "arne@example.com", "ABC")
	if !strings.HasPrefix(u, "otpauth://totp/My%20KronDNS:arne@example.com?") || !strings.Contains(u, "secret=ABC") || !strings.Contains(u, "issuer=My+KronDNS") {
		t.Fatalf("uri = %s", u)
	}
}
