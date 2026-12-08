package server

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/peltonapp/krondns/internal/auth"
)

// enrol turns two-factor sign-in on for the admin and returns the secret and recovery codes.
func (v *dnsEnv) enrol(t *testing.T) (secret string, codes []string) {
	t.Helper()
	var setup struct{ Secret, URI, QR string }
	rec := v.post(t, "/api/profile/totp/setup", map[string]string{"password": "correct horse battery"}, v.admin)
	if rec.Code != 200 {
		t.Fatalf("setup = %d %s", rec.Code, rec.Body)
	}
	decodeInto(t, rec, &setup)
	if !strings.HasPrefix(setup.QR, "data:image/svg+xml;base64,") || !strings.HasPrefix(setup.URI, "otpauth://totp/") {
		t.Fatalf("setup = %+v", setup)
	}
	var en struct{ RecoveryCodes []string }
	rec = v.post(t, "/api/profile/totp/enable", map[string]string{"code": auth.TOTPCode(setup.Secret, time.Now())}, v.admin)
	if rec.Code != 200 {
		t.Fatalf("enable = %d %s", rec.Code, rec.Body)
	}
	decodeInto(t, rec, &en)
	return setup.Secret, en.RecoveryCodes
}

func (v *dnsEnv) loginRaw(t *testing.T, password string) (*http.Cookie, map[string]any) {
	t.Helper()
	rec := do(t, v.h, "POST", "/api/auth/login", map[string]string{"login": "arne", "password": password})
	var out map[string]any
	decodeInto(t, rec, &out)
	return cookie(rec, sessionCookie), out
}

func TestTOTPEnrolmentNeedsPasswordAndAValidCode(t *testing.T) {
	v := newDNSEnv(t)
	if rec := v.post(t, "/api/profile/totp/setup", map[string]string{"password": "wrong wrong wrong"}, v.admin); rec.Code != 422 {
		t.Fatalf("setup with a wrong password = %d", rec.Code)
	}
	if rec := v.post(t, "/api/profile/totp/enable", map[string]string{"code": "123456"}, v.admin); rec.Code != 409 {
		t.Fatalf("enable before setup = %d", rec.Code)
	}
	rec := v.post(t, "/api/profile/totp/setup", map[string]string{"password": "correct horse battery"}, v.admin)
	var setup struct{ Secret string }
	decodeInto(t, rec, &setup)
	// Pending: signing in still needs only the password.
	if c, out := v.loginRaw(t, "correct horse battery"); c == nil || out["twoFactor"] != nil {
		t.Fatalf("a pending enrolment must not change the sign-in: %v", out)
	}
	if rec := v.post(t, "/api/profile/totp/enable", map[string]string{"code": "000000"}, v.admin); rec.Code != 422 {
		t.Fatalf("a wrong code = %d", rec.Code)
	}
	var st totpStatus
	decodeInto(t, do(t, v.h, "GET", "/api/profile/totp", nil, v.admin), &st)
	if st.Enabled {
		t.Fatal("not enabled until a right code was given")
	}
	v.post(t, "/api/profile/totp/enable", map[string]string{"code": auth.TOTPCode(setup.Secret, time.Now())}, v.admin)
	decodeInto(t, do(t, v.h, "GET", "/api/profile/totp", nil, v.admin), &st)
	if !st.Enabled || st.RecoveryCodes != recoveryCodeCount {
		t.Fatalf("status = %+v", st)
	}
	if rec := v.post(t, "/api/profile/totp/setup", map[string]string{"password": "correct horse battery"}, v.admin); rec.Code != 409 {
		t.Fatalf("setup again while on = %d", rec.Code)
	}
}

func TestSignInNeedsTheSecondFactor(t *testing.T) {
	v := newDNSEnv(t)
	secret, codes := v.enrol(t)

	c, out := v.loginRaw(t, "correct horse battery")
	if c != nil || out["twoFactor"] != true || out["ticket"] == "" {
		t.Fatalf("the password alone must not open a session: cookie=%v out=%v", c, out)
	}
	ticket := out["ticket"].(string)
	if rec := do(t, v.h, "GET", "/api/auth/me", nil); rec.Code != 401 {
		t.Fatal("no session without the code")
	}

	second := func(ticket, code string) (int, *http.Cookie) {
		rec := do(t, v.h, "POST", "/api/auth/login/2fa", map[string]string{"ticket": ticket, "code": code})
		return rec.Code, cookie(rec, sessionCookie)
	}
	if code, c := second(ticket, "000000"); code != 401 || c != nil {
		t.Fatalf("wrong code = %d", code)
	}
	if code, _ := second("not-a-ticket", auth.TOTPCode(secret, time.Now().Add(30*time.Second))); code != 401 {
		t.Fatalf("unknown ticket = %d", code)
	}
	good := auth.TOTPCode(secret, time.Now().Add(30*time.Second)) // a later step than the one used to enrol
	code, c := second(ticket, good)
	if code != 200 || c == nil {
		t.Fatalf("right code = %d", code)
	}
	if rec := do(t, v.h, "GET", "/api/auth/me", nil, c); rec.Code != 200 {
		t.Fatal("the new session works")
	}
	// The same code never works twice, even with a fresh ticket.
	_, out = v.loginRaw(t, "correct horse battery")
	if code, c := second(out["ticket"].(string), good); code != 401 || c != nil {
		t.Fatalf("a replayed code = %d", code)
	}
	// A used ticket is gone.
	if code, _ := second(ticket, auth.TOTPCode(secret, time.Now().Add(60*time.Second))); code != 401 {
		t.Fatalf("a finished ticket = %d", code)
	}

	// A recovery code works exactly once.
	_, out = v.loginRaw(t, "correct horse battery")
	if code, c := second(out["ticket"].(string), strings.ToUpper(codes[0])); code != 200 || c == nil {
		t.Fatalf("recovery code = %d", code)
	}
	_, out = v.loginRaw(t, "correct horse battery")
	if code, _ := second(out["ticket"].(string), codes[0]); code != 401 {
		t.Fatalf("a used recovery code = %d", code)
	}
	var st totpStatus
	decodeInto(t, do(t, v.h, "GET", "/api/profile/totp", nil, v.admin), &st)
	if st.RecoveryCodes != recoveryCodeCount-1 {
		t.Fatalf("recovery codes left = %d", st.RecoveryCodes)
	}
}

func TestTicketsAreLimitedToFewGuesses(t *testing.T) {
	v := newDNSEnv(t)
	v.enrol(t)
	_, out := v.loginRaw(t, "correct horse battery")
	ticket := out["ticket"].(string)
	for i := 0; i < ticketAttempts; i++ {
		if rec := do(t, v.h, "POST", "/api/auth/login/2fa", map[string]string{"ticket": ticket, "code": "000000"}); rec.Code != 401 {
			t.Fatalf("guess %d = %d", i, rec.Code)
		}
	}
	if rec := do(t, v.h, "POST", "/api/auth/login/2fa", map[string]string{"ticket": ticket, "code": "000000"}); rec.Code != 401 || !strings.Contains(rec.Body.String(), "expired") {
		t.Fatalf("a ticket that used up its guesses = %d %s", rec.Code, rec.Body)
	}
}

func TestDisableAndRegenerateNeedThePassword(t *testing.T) {
	v := newDNSEnv(t)
	v.enrol(t)
	if rec := v.post(t, "/api/profile/totp/disable", map[string]string{"password": "nope nope nope"}, v.admin); rec.Code != 422 {
		t.Fatalf("disable with a wrong password = %d", rec.Code)
	}
	var fresh struct{ RecoveryCodes []string }
	rec := v.post(t, "/api/profile/totp/recovery", map[string]string{"password": "correct horse battery"}, v.admin)
	decodeInto(t, rec, &fresh)
	if rec.Code != 200 || len(fresh.RecoveryCodes) != recoveryCodeCount {
		t.Fatalf("regenerate = %d %s", rec.Code, rec.Body)
	}
	if rec := v.post(t, "/api/profile/totp/disable", map[string]string{"password": "correct horse battery"}, v.admin); rec.Code != 204 {
		t.Fatalf("disable = %d", rec.Code)
	}
	if c, out := v.loginRaw(t, "correct horse battery"); c == nil || out["twoFactor"] != nil {
		t.Fatal("after disabling, the password alone signs in again")
	}
	if rec := v.post(t, "/api/profile/totp/recovery", map[string]string{"password": "correct horse battery"}, v.admin); rec.Code != 409 {
		t.Fatalf("recovery codes without two-factor = %d", rec.Code)
	}
}

func TestPasswordRecheckIsRateLimited(t *testing.T) {
	v := newDNSEnv(t)
	for i := 0; i < 5; i++ {
		v.post(t, "/api/profile/totp/setup", map[string]string{"password": "wrong wrong wrong"}, v.admin)
	}
	if rec := v.post(t, "/api/profile/totp/setup", map[string]string{"password": "correct horse battery"}, v.admin); rec.Code != 429 {
		t.Fatalf("after five wrong tries even the right password waits: %d", rec.Code)
	}
}
