package server

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestNotificationPreferencesArePerUser(t *testing.T) {
	v := newDNSEnv(t)
	v.createUser(t, "sam", "user")
	sam := v.login(t, "sam", "a long passphrase")

	type resp struct {
		Prefs struct {
			OnFailed   bool `json:"onFailed"`
			OnIPChange bool `json:"onIpChange"`
			OnFlap     bool `json:"onFlap"`
			FlapCount  int  `json:"flapCount"`
			FlapHours  int  `json:"flapHours"`
			Email      bool `json:"email"`
		}
		Email struct {
			Address    string
			HasAddress bool
			SMTPReady  bool
		}
	}
	var got resp
	decodeInto(t, do(t, v.h, "GET", "/api/notifications", nil, v.admin), &got)
	if !got.Prefs.OnFailed || got.Prefs.OnIPChange || got.Prefs.OnFlap || got.Prefs.FlapCount != 3 || got.Prefs.FlapHours != 24 || !got.Prefs.Email {
		t.Fatalf("defaults = %+v", got.Prefs)
	}
	if got.Email.Address != "arne@example.com" || !got.Email.HasAddress || got.Email.SMTPReady {
		t.Errorf("email info = %+v", got.Email)
	}
	if do(t, v.h, "GET", "/api/notifications", nil).Code != 401 {
		t.Error("anonymous read")
	}

	mine := map[string]any{"onFailed": false, "onIpChange": true, "onFlap": true, "flapCount": 5, "flapHours": 6, "email": true}
	if rec := do(t, v.h, "PUT", "/api/notifications", mine, v.admin); rec.Code != 200 {
		t.Fatalf("put = %d %s", rec.Code, rec.Body)
	}
	decodeInto(t, do(t, v.h, "GET", "/api/notifications", nil, v.admin), &got)
	if got.Prefs.OnFailed || !got.Prefs.OnIPChange || !got.Prefs.OnFlap || got.Prefs.FlapCount != 5 || got.Prefs.FlapHours != 6 {
		t.Errorf("saved = %+v", got.Prefs)
	}
	// Sam is unaffected and has no email address of their own.
	var theirs resp
	decodeInto(t, do(t, v.h, "GET", "/api/notifications", nil, sam), &theirs)
	if !theirs.Prefs.OnFailed || theirs.Prefs.OnIPChange || theirs.Email.HasAddress {
		t.Errorf("another user's preferences leaked or changed: %+v", theirs)
	}

	for name, body := range map[string]map[string]any{
		"count too low":  {"onFailed": true, "onIpChange": false, "onFlap": true, "flapCount": 1, "flapHours": 24, "email": true},
		"hours too high": {"onFailed": true, "onIpChange": false, "onFlap": true, "flapCount": 3, "flapHours": 9999, "email": true},
		"unknown field":  {"onFailed": true, "flapCount": 3, "flapHours": 24, "email": true, "pushover": "x"},
	} {
		if rec := do(t, v.h, "PUT", "/api/notifications", body, v.admin); rec.Code < 400 {
			t.Errorf("%s accepted: %d", name, rec.Code)
		}
	}
}

func TestTestNotification(t *testing.T) {
	h, gate := newTestServer(t)
	port, got := smtpSink(t)
	rec := do(t, h, "POST", "/api/setup/verify", map[string]string{"code": gate.Code()})
	noMail := do(t, h, "POST", "/api/setup/complete", validSetup(), cookie(rec, setupCookie))
	admin := cookie(noMail, sessionCookie)
	if admin == nil {
		t.Fatalf("setup = %d", noMail.Code)
	}
	// SMTP is not set up yet.
	if rec := do(t, h, "POST", "/api/notifications/test", nil, admin); rec.Code != 409 || !strings.Contains(rec.Body.String(), "not set up") {
		t.Fatalf("without SMTP = %d %s", rec.Code, rec.Body)
	}
	if rec := do(t, h, "PUT", "/api/settings/email", map[string]any{"host": "127.0.0.1", "port": port, "security": "none", "from": "noreply@example.com", "username": "", "password": ""}, admin); rec.Code != 204 {
		t.Fatalf("smtp put = %d %s", rec.Code, rec.Body)
	}
	var st struct{ Email struct{ SMTPReady bool } }
	json.Unmarshal(do(t, h, "GET", "/api/notifications", nil, admin).Body.Bytes(), &st)
	if !st.Email.SMTPReady {
		t.Error("smtpReady should be true once email is set up")
	}
	if rec := do(t, h, "POST", "/api/notifications/test", nil, admin); rec.Code != 200 {
		t.Fatalf("test = %d %s", rec.Code, rec.Body)
	}
	msg := <-got
	if !strings.Contains(msg, "To: arne@example.com") || !strings.Contains(msg, "Test alert") {
		t.Errorf("message = %s", msg)
	}
	// Pressing it again at once is refused.
	if rec := do(t, h, "POST", "/api/notifications/test", nil, admin); rec.Code != 429 {
		t.Errorf("second test = %d", rec.Code)
	}
}

func TestTestNotificationNeedsAnEmailAddress(t *testing.T) {
	v := newDNSEnv(t)
	v.createUser(t, "sam", "user")
	sam := v.login(t, "sam", "a long passphrase")
	if rec := do(t, v.h, "POST", "/api/notifications/test", nil, sam); rec.Code != 422 || !strings.Contains(rec.Body.String(), "email address") {
		t.Errorf("no address = %d %s", rec.Code, rec.Body)
	}
}
