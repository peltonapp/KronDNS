package server

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestProfileAndPassword(t *testing.T) {
	h, gate := newTestServer(t)
	sess := setupAdmin(t, h, gate)

	// A second device signed in with the same account.
	rec := do(t, h, "POST", "/api/auth/login", map[string]string{"login": "arne", "password": "correct horse battery"})
	other := cookie(rec, sessionCookie)

	rec = do(t, h, "PATCH", "/api/profile", map[string]any{"displayName": "A", "email": "", "gravatar": true}, sess)
	if rec.Code != 422 {
		t.Fatalf("gravatar without email = %d", rec.Code)
	}
	rec = do(t, h, "PATCH", "/api/profile", map[string]any{"displayName": "Arne R", "email": "new@example.com", "gravatar": false}, sess)
	if rec.Code != 200 {
		t.Fatalf("profile = %d %s", rec.Code, rec.Body)
	}

	if rec := do(t, h, "POST", "/api/profile/password", map[string]string{"current": "nope", "new": "another long passphrase"}, sess); rec.Code != 422 {
		t.Fatalf("wrong current = %d", rec.Code)
	}
	if rec := do(t, h, "POST", "/api/profile/password", map[string]string{"current": "correct horse battery", "new": "short"}, sess); rec.Code != 422 {
		t.Fatalf("weak new = %d", rec.Code)
	}
	if rec := do(t, h, "POST", "/api/profile/password", map[string]string{"current": "correct horse battery", "new": "another long passphrase"}, sess); rec.Code != 204 {
		t.Fatalf("change = %d", rec.Code)
	}
	if rec := do(t, h, "GET", "/api/auth/me", nil, sess); rec.Code != 200 {
		t.Fatal("current session must survive a password change")
	}
	if rec := do(t, h, "GET", "/api/auth/me", nil, other); rec.Code != 401 {
		t.Fatal("other sessions must be revoked on password change")
	}
	if rec := do(t, h, "POST", "/api/auth/login", map[string]string{"login": "arne", "password": "another long passphrase"}); rec.Code != 200 {
		t.Fatal("new password does not work")
	}
}

func TestInstanceSettingsAdminOnly(t *testing.T) {
	h, gate := newTestServer(t)
	sess := setupAdmin(t, h, gate)

	rec := do(t, h, "GET", "/api/settings/instance", nil, sess)
	var got instanceSettings
	json.Unmarshal(rec.Body.Bytes(), &got)
	if rec.Code != 200 || got.Name != "Home" {
		t.Fatalf("get = %d %+v", rec.Code, got)
	}
	got.Name, got.UpdateCheck = "Lab", true
	if rec := do(t, h, "PUT", "/api/settings/instance", got, sess); rec.Code != 200 {
		t.Fatalf("put = %d %s", rec.Code, rec.Body)
	}
	got.PublicURL = "not a url"
	if rec := do(t, h, "PUT", "/api/settings/instance", got, sess); rec.Code != 422 {
		t.Fatalf("bad URL accepted: %d", rec.Code)
	}
	if rec := do(t, h, "GET", "/api/settings/instance", nil); rec.Code != 401 {
		t.Fatalf("anonymous = %d", rec.Code)
	}
}

func TestUsernameRulesAreStrict(t *testing.T) {
	for _, bad := range []string{"Arne", "arne-smith", "arne.smith", "ar", "arne smith", "arnë", strings.Repeat("a", 33)} {
		h, gate := newTestServer(t)
		rec := do(t, h, "POST", "/api/setup/verify", map[string]string{"code": gate.Code()})
		body := validSetup()
		body["username"] = bad
		if rec := do(t, h, "POST", "/api/setup/complete", body, cookie(rec, setupCookie)); rec.Code != 422 {
			t.Errorf("username %q accepted: %d", bad, rec.Code)
		}
	}
	h, gate := newTestServer(t)
	rec := do(t, h, "POST", "/api/setup/verify", map[string]string{"code": gate.Code()})
	body := validSetup()
	body["username"] = "arne_99"
	if rec := do(t, h, "POST", "/api/setup/complete", body, cookie(rec, setupCookie)); rec.Code != 201 {
		t.Errorf("valid username rejected: %d %s", rec.Code, rec.Body)
	}
}

func TestGravatarPreviewNeedsAuthAndValidEmail(t *testing.T) {
	h, gate := newTestServer(t)
	if rec := do(t, h, "GET", "/api/gravatar?email=a@example.com", nil); rec.Code != 401 {
		t.Fatalf("anonymous preview = %d", rec.Code)
	}
	// A setup token (wizard) is enough; a bad address is rejected before any lookup.
	rec := do(t, h, "POST", "/api/setup/verify", map[string]string{"code": gate.Code()})
	setup := cookie(rec, setupCookie)
	if rec := do(t, h, "GET", "/api/gravatar?email=not-an-email", nil, setup); rec.Code != 422 {
		t.Fatalf("bad email = %d", rec.Code)
	}
}

func TestSetupCookieCoversGravatarPreview(t *testing.T) {
	h, gate := newTestServer(t)
	rec := do(t, h, "POST", "/api/setup/verify", map[string]string{"code": gate.Code()})
	c := cookie(rec, setupCookie)
	if c == nil {
		t.Fatal("no setup cookie")
	}
	for _, path := range []string{"/api/gravatar", "/api/setup/complete"} {
		if !strings.HasPrefix(path, c.Path) {
			t.Errorf("setup cookie Path %q is not sent to %s", c.Path, path)
		}
	}
}

func TestWelcomePlaysOncePerAccount(t *testing.T) {
	h, gate := newTestServer(t)
	sess := setupAdmin(t, h, gate)
	var me userJSON
	decodeInto(t, do(t, h, "GET", "/api/auth/me", nil, sess), &me)
	if !me.Welcome {
		t.Fatal("a new account must be welcomed")
	}
	if rec := do(t, h, "POST", "/api/welcome/seen", nil, sess); rec.Code != 204 {
		t.Fatalf("seen = %d", rec.Code)
	}
	decodeInto(t, do(t, h, "GET", "/api/auth/me", nil, sess), &me)
	if me.Welcome {
		t.Fatal("welcome would play again")
	}
	// A fresh sign-in does not bring it back.
	again := cookie(do(t, h, "POST", "/api/auth/login", map[string]string{"login": "arne", "password": "correct horse battery"}), sessionCookie)
	decodeInto(t, do(t, h, "GET", "/api/auth/me", nil, again), &me)
	if me.Welcome {
		t.Fatal("welcome came back after signing in again")
	}
}
