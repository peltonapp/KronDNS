package server

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"testing"
	"time"
)

const adminPass = "correct horse battery"

// solved fetches a puzzle the way the sign-in page does and works it out.
func (v *dnsEnv) solved(t *testing.T) string {
	t.Helper()
	rec := do(t, v.h, "GET", "/api/auth/captcha?login=arne", nil)
	if rec.Code != 200 {
		t.Fatalf("captcha = %d %s", rec.Code, rec.Body)
	}
	var p struct {
		Algorithm, Challenge, Salt, Signature string
		Maxnumber                             int
	}
	decodeInto(t, rec, &p)
	for n := 0; n <= p.Maxnumber; n++ {
		sum := sha256.Sum256([]byte(p.Salt + strconv.Itoa(n)))
		if hex.EncodeToString(sum[:]) == p.Challenge {
			b, _ := json.Marshal(map[string]any{"algorithm": p.Algorithm, "challenge": p.Challenge, "number": n, "salt": p.Salt, "signature": p.Signature})
			return base64.StdEncoding.EncodeToString(b)
		}
	}
	t.Fatal("puzzle has no answer")
	return ""
}

func (v *dnsEnv) setCaptcha(t *testing.T, mode string) {
	t.Helper()
	if rec := do(t, v.h, "PUT", "/api/settings/signin", map[string]string{"captcha": mode}, v.admin); rec.Code != 200 {
		t.Fatalf("set %s = %d %s", mode, rec.Code, rec.Body)
	}
}

func (v *dnsEnv) attempt(t *testing.T, pass, captcha string) int {
	t.Helper()
	return do(t, v.h, "POST", "/api/auth/login", map[string]string{"login": "arne", "password": pass, "captcha": captcha}).Code
}

func TestCaptchaIsOffByDefault(t *testing.T) {
	v := newDNSEnv(t)
	var o struct{ Captcha string }
	decodeInto(t, do(t, v.h, "GET", "/api/auth/options", nil), &o)
	if o.Captcha != "off" {
		t.Fatalf("default = %q", o.Captcha)
	}
	if code := v.attempt(t, adminPass, ""); code != 200 {
		t.Fatalf("sign-in without a check = %d", code)
	}
}

func TestCaptchaAlways(t *testing.T) {
	v := newDNSEnv(t)
	v.setCaptcha(t, "always")
	rec := do(t, v.h, "POST", "/api/auth/login", map[string]string{"login": "arne", "password": adminPass})
	var e struct{ Field string }
	decodeInto(t, rec, &e)
	if rec.Code != 403 || e.Field != "captcha" {
		t.Fatalf("without the check = %d %s", rec.Code, rec.Body)
	}
	if code := v.attempt(t, adminPass, "garbage"); code != 403 {
		t.Fatalf("garbage answer = %d", code)
	}
	answer := v.solved(t)
	if code := v.attempt(t, adminPass, answer); code != 200 {
		t.Fatalf("with the check = %d", code)
	}
	if code := v.attempt(t, adminPass, answer); code != 403 {
		t.Fatalf("an answer was accepted twice: %d", code)
	}
	// The check comes before the password: a wrong password with a good answer is a plain 401.
	if code := v.attempt(t, "wrong wrong wrong", v.solved(t)); code != 401 {
		t.Fatalf("wrong password with the check = %d", code)
	}
}

func TestCaptchaAfterFailures(t *testing.T) {
	v := newDNSEnv(t)
	v.setCaptcha(t, "suspicious")
	for i := 0; i < 2; i++ {
		if code := v.attempt(t, "wrong wrong wrong", ""); code != 401 {
			t.Fatalf("failure %d = %d", i, code)
		}
	}
	if code := v.attempt(t, adminPass, ""); code != 403 {
		t.Fatalf("right password after failures, no check = %d", code)
	}
	if code := v.attempt(t, adminPass, v.solved(t)); code != 200 {
		t.Fatalf("right password with the check = %d", code)
	}
}

func TestSigninSettingsAreAdminOnlyAndValidated(t *testing.T) {
	v := newDNSEnv(t)
	if rec := do(t, v.h, "PUT", "/api/settings/signin", map[string]string{"captcha": "sometimes"}, v.admin); rec.Code != 422 {
		t.Fatalf("bad mode = %d", rec.Code)
	}
	v.createUser(t, "bob", "user")
	bob := v.login(t, "bob", "a long passphrase")
	for _, path := range []string{"/api/settings/signin", "/api/settings/connection"} {
		if rec := do(t, v.h, "GET", path, nil, bob); rec.Code != 403 {
			t.Errorf("non-admin GET %s = %d", path, rec.Code)
		}
	}
	if rec := do(t, v.h, "PUT", "/api/settings/signin", map[string]string{"captcha": "always"}, bob); rec.Code != 403 {
		t.Fatalf("non-admin changed it: %d", rec.Code)
	}
}

func TestConnectionInfo(t *testing.T) {
	v := newDNSEnv(t)
	var c connectionInfo
	decodeInto(t, do(t, v.h, "GET", "/api/settings/connection", nil, v.admin), &c)
	if c.Peer != "192.0.2.1" || c.SeenAs != "192.0.2.1" || c.Forwarded || c.Trusted {
		t.Fatalf("%+v", c)
	}
}

func TestCaptchaSize(t *testing.T) {
	if captchaMax(signinState{}) >= captchaMax(signinState{ip: 10}) || captchaMax(signinState{}) >= captchaMax(signinState{acct: 20}) {
		t.Fatal("puzzles should get larger while guessing is going on")
	}
	for mode, tc := range map[string]struct {
		st   signinState
		want bool
	}{
		"off":        {signinState{pair: 99}, false},
		"always":     {signinState{}, true},
		"suspicious": {signinState{}, false},
	} {
		if got := captchaNeeded(mode, tc.st); got != tc.want {
			t.Errorf("%s %+v = %v", mode, tc.st, got)
		}
	}
	for _, st := range []signinState{{pair: 2}, {ip: 5}, {acct: 5}} {
		if !captchaNeeded("suspicious", st) {
			t.Errorf("suspicious mode ignores %+v", st)
		}
	}
}

func TestAccountSpacing(t *testing.T) {
	if acctSpacing(9) != 0 || acctSpacing(10) <= 0 || acctSpacing(500) != 30*time.Second {
		t.Fatalf("%v %v %v", acctSpacing(9), acctSpacing(10), acctSpacing(500))
	}
	var g acctGate
	if _, ok := g.allow("a", 0); !ok {
		t.Fatal("no spacing must always allow")
	}
	if _, ok := g.allow("a", time.Minute); !ok {
		t.Fatal("the first check is allowed")
	}
	wait, ok := g.allow("a", time.Minute)
	if ok || wait <= 0 || wait > time.Minute {
		t.Fatalf("second check right after = %v %v", wait, ok)
	}
	if _, ok := g.allow("b", time.Minute); !ok {
		t.Fatal("another account is not slowed")
	}
}
