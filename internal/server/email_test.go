package server

import (
	"strings"
	"testing"
)

func TestEmailSettings(t *testing.T) {
	v := newDNSEnv(t)
	var got struct {
		Configured  bool
		Host        string
		HasPassword bool
	}
	decodeInto(t, do(t, v.h, "GET", "/api/settings/email", nil, v.admin), &got)
	if got.Configured {
		t.Fatal("email should start unconfigured")
	}
	put := map[string]any{"host": "mail.example.com", "port": 587, "security": "starttls", "username": "me", "password": "s3cret-pw", "from": "noreply@example.com"}
	if rec := do(t, v.h, "PUT", "/api/settings/email", put, v.admin); rec.Code != 204 {
		t.Fatalf("put = %d %s", rec.Code, rec.Body)
	}
	rec := do(t, v.h, "GET", "/api/settings/email", nil, v.admin)
	if strings.Contains(rec.Body.String(), "s3cret") {
		t.Fatalf("password leaked: %s", rec.Body)
	}
	decodeInto(t, rec, &got)
	if !got.Configured || got.Host != "mail.example.com" || !got.HasPassword {
		t.Fatalf("got = %+v", got)
	}
	// Saving again without a password keeps the stored one.
	put["password"] = ""
	put["host"] = "smtp.example.com"
	do(t, v.h, "PUT", "/api/settings/email", put, v.admin)
	decodeInto(t, do(t, v.h, "GET", "/api/settings/email", nil, v.admin), &got)
	if !got.HasPassword || got.Host != "smtp.example.com" {
		t.Fatalf("password dropped on re-save: %+v", got)
	}
	for name, mutate := range map[string]func(map[string]any){
		"no host":      func(m map[string]any) { m["host"] = "" },
		"bad port":     func(m map[string]any) { m["port"] = 0 },
		"bad security": func(m map[string]any) { m["security"] = "ssl3" },
		"bad from":     func(m map[string]any) { m["from"] = "nope" },
	} {
		body := map[string]any{"host": "mail.example.com", "port": 587, "security": "starttls", "from": "a@example.com"}
		mutate(body)
		if rec := do(t, v.h, "PUT", "/api/settings/email", body, v.admin); rec.Code != 422 {
			t.Errorf("%s accepted: %d", name, rec.Code)
		}
	}
	v.createUser(t, "bob", "user")
	bob := v.login(t, "bob", "a long passphrase")
	if rec := do(t, v.h, "GET", "/api/settings/email", nil, bob); rec.Code != 403 {
		t.Fatalf("non-admin read email settings: %d", rec.Code)
	}
	if rec := do(t, v.h, "DELETE", "/api/settings/email", nil, v.admin); rec.Code != 204 {
		t.Fatalf("delete = %d", rec.Code)
	}
	decodeInto(t, do(t, v.h, "GET", "/api/settings/email", nil, v.admin), &got)
	if got.Configured {
		t.Fatal("still configured after delete")
	}
}

func TestEmailTestSendsThroughSMTP(t *testing.T) {
	v := newDNSEnv(t)
	port, got := smtpSink(t)
	put := map[string]any{"host": "127.0.0.1", "port": port, "security": "none", "from": "noreply@example.com"}
	if rec := do(t, v.h, "PUT", "/api/settings/email", put, v.admin); rec.Code != 204 {
		t.Fatalf("put = %d", rec.Code)
	}
	if rec := do(t, v.h, "POST", "/api/settings/email/test", map[string]string{"to": "me@example.com"}, v.admin); rec.Code != 200 {
		t.Fatalf("test send = %d %s", rec.Code, rec.Body)
	}
	if msg := <-got; !strings.Contains(msg, "To: me@example.com") {
		t.Fatalf("message = %s", msg)
	}
}
