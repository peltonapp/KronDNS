package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/TRC-Loop/krondns/internal/auth"
	"github.com/TRC-Loop/krondns/internal/engine"
	"github.com/TRC-Loop/krondns/internal/secrets"
	"github.com/TRC-Loop/krondns/internal/store"
	"github.com/TRC-Loop/krondns/internal/store/db"
)

func testKey() string {
	k := make([]byte, 32)
	rand.Read(k)
	return base64.StdEncoding.EncodeToString(k)
}

func newTestServer(t *testing.T) (http.Handler, *auth.SetupGate) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	k := make([]byte, 32)
	rand.Read(k)
	box, err := secrets.NewBox(base64.StdEncoding.EncodeToString(k))
	if err != nil {
		t.Fatal(err)
	}
	gate := auth.NewSetupGate()
	spa := fstest.MapFS{"index.html": {Data: []byte("spa")}}
	return New(spa, Deps{DB: st.DB, Q: st.Q, Box: box, Gate: gate, Engine: engine.New(st.DB, st.Q, box)}), gate
}

func do(t *testing.T, h http.Handler, method, path string, body any, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	req.RemoteAddr = "192.0.2.1:1234"
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func cookie(rec *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, c := range rec.Result().Cookies() {
		if c.Name == name && c.Value != "" {
			return c
		}
	}
	return nil
}

func validSetup() map[string]any {
	return map[string]any{
		"username": "arne", "email": "arne@example.com", "displayName": "Arne",
		"password": "correct horse battery", "gravatar": false,
		"instanceName": "Home", "publicUrl": "https://dns.example.com/",
		"updateCheck": false,
	}
}

func TestSetupAndLoginFlow(t *testing.T) {
	h, gate := newTestServer(t)

	var st struct{ NeedsSetup bool }
	json.Unmarshal(do(t, h, "GET", "/api/setup/status", nil).Body.Bytes(), &st)
	if !st.NeedsSetup {
		t.Fatal("fresh instance should need setup")
	}

	if rec := do(t, h, "POST", "/api/setup/complete", validSetup()); rec.Code != 401 {
		t.Fatalf("complete without code = %d", rec.Code)
	}
	if rec := do(t, h, "POST", "/api/setup/verify", map[string]string{"code": "NOPE-NOPE"}); rec.Code != 401 {
		t.Fatalf("wrong code = %d", rec.Code)
	}
	rec := do(t, h, "POST", "/api/setup/verify", map[string]string{"code": gate.Code()})
	setup := cookie(rec, setupCookie)
	if rec.Code != 200 || setup == nil {
		t.Fatalf("verify = %d", rec.Code)
	}

	weak := validSetup()
	weak["password"] = "short"
	if rec := do(t, h, "POST", "/api/setup/complete", weak, setup); rec.Code != 422 {
		t.Fatalf("weak password = %d %s", rec.Code, rec.Body)
	}
	noMail := validSetup()
	noMail["gravatar"] = true
	noMail["email"] = ""
	if rec := do(t, h, "POST", "/api/setup/complete", noMail, setup); rec.Code != 422 {
		t.Fatalf("gravatar without email = %d", rec.Code)
	}

	rec = do(t, h, "POST", "/api/setup/complete", validSetup(), setup)
	sess := cookie(rec, sessionCookie)
	if rec.Code != 201 || sess == nil || !sess.HttpOnly {
		t.Fatalf("complete = %d %s", rec.Code, rec.Body)
	}
	if rec := do(t, h, "GET", "/api/auth/me", nil, sess); rec.Code != 200 {
		t.Fatalf("me = %d", rec.Code)
	}
	if rec := do(t, h, "GET", "/api/avatar/1", nil, sess); rec.Code != 200 || rec.Header().Get("Content-Type") != "image/svg+xml" {
		t.Fatalf("avatar = %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}

	// Setup is closed for good once an admin exists.
	if rec := do(t, h, "POST", "/api/setup/complete", validSetup(), setup); rec.Code == 201 {
		t.Fatal("second setup succeeded")
	}
	if rec := do(t, h, "POST", "/api/setup/verify", map[string]string{"code": ""}); rec.Code != 409 {
		t.Fatalf("verify after setup = %d", rec.Code)
	}
	json.Unmarshal(do(t, h, "GET", "/api/setup/status", nil).Body.Bytes(), &st)
	if st.NeedsSetup {
		t.Fatal("still needs setup")
	}

	// Login by username and by email, wrong password rejected.
	if rec := do(t, h, "POST", "/api/auth/login", map[string]string{"login": "ARNE", "password": "correct horse battery"}); rec.Code != 200 {
		t.Fatalf("login = %d", rec.Code)
	}
	if rec := do(t, h, "POST", "/api/auth/login", map[string]string{"login": "arne@example.com", "password": "correct horse battery"}); rec.Code != 200 {
		t.Fatalf("login by email = %d", rec.Code)
	}
	if rec := do(t, h, "POST", "/api/auth/login", map[string]string{"login": "arne", "password": "wrong"}); rec.Code != 401 {
		t.Fatalf("bad login = %d", rec.Code)
	}

	do(t, h, "POST", "/api/auth/logout", nil, sess)
	if rec := do(t, h, "GET", "/api/auth/me", nil, sess); rec.Code != 401 {
		t.Fatalf("session survived logout: %d", rec.Code)
	}
}

func TestLoginRateLimit(t *testing.T) {
	h, _ := newTestServer(t)
	var last int
	for i := 0; i < 7; i++ {
		last = do(t, h, "POST", "/api/auth/login", map[string]string{"login": "ghost", "password": "x"}).Code
	}
	if last != http.StatusTooManyRequests {
		t.Fatalf("expected 429 after repeated failures, got %d", last)
	}
}

func TestCrossOriginPostRejected(t *testing.T) {
	h, _ := newTestServer(t)
	req := httptest.NewRequest("POST", "/api/auth/login", bytes.NewBufferString(`{}`))
	req.Header.Set("Origin", "https://evil.example")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-origin POST = %d", rec.Code)
	}
}

func setupAdmin(t *testing.T, h http.Handler, gate *auth.SetupGate) *http.Cookie {
	t.Helper()
	rec := do(t, h, "POST", "/api/setup/verify", map[string]string{"code": gate.Code()})
	rec = do(t, h, "POST", "/api/setup/complete", validSetup(), cookie(rec, setupCookie))
	sess := cookie(rec, sessionCookie)
	if rec.Code != 201 || sess == nil {
		t.Fatalf("setup = %d %s", rec.Code, rec.Body)
	}
	return sess
}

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

func TestSessionManagement(t *testing.T) {
	h, gate := newTestServer(t)
	here := setupAdmin(t, h, gate)
	login := func() *http.Cookie {
		rec := do(t, h, "POST", "/api/auth/login", map[string]string{"login": "arne", "password": "correct horse battery"})
		return cookie(rec, sessionCookie)
	}
	phone, laptop := login(), login()

	var list []sessionJSON
	decodeInto(t, do(t, h, "GET", "/api/sessions", nil, here), &list)
	if len(list) != 3 {
		t.Fatalf("sessions = %d, want 3", len(list))
	}
	cur := 0
	var phoneID string
	for _, s := range list {
		if s.Current {
			cur++
		}
	}
	if cur != 1 {
		t.Fatalf("exactly one session must be flagged current, got %d", cur)
	}
	// Find the id of the phone session by revoking candidates until phone stops working.
	for _, s := range list {
		if !s.Current {
			if rec := do(t, h, "DELETE", "/api/sessions/"+s.ID, nil, here); rec.Code != 204 {
				t.Fatalf("revoke = %d", rec.Code)
			}
			if do(t, h, "GET", "/api/auth/me", nil, phone).Code == 401 {
				phoneID = s.ID
				break
			}
		}
	}
	if phoneID == "" {
		t.Fatal("revoking a specific session did not sign that device out")
	}
	if rec := do(t, h, "DELETE", "/api/sessions/"+phoneID, nil, here); rec.Code != 404 {
		t.Fatalf("revoking twice = %d", rec.Code)
	}

	// Revoke others keeps the current session only.
	laptop = login()
	if rec := do(t, h, "POST", "/api/sessions/revoke-others", nil, here); rec.Code != 204 {
		t.Fatalf("revoke-others = %d", rec.Code)
	}
	if do(t, h, "GET", "/api/auth/me", nil, laptop).Code != 401 || do(t, h, "GET", "/api/auth/me", nil, here).Code != 200 {
		t.Fatal("revoke-others must sign out others and keep this session")
	}

	// Revoke all signs out this one too.
	if rec := do(t, h, "POST", "/api/sessions/revoke-all", nil, here); rec.Code != 204 {
		t.Fatalf("revoke-all = %d", rec.Code)
	}
	if do(t, h, "GET", "/api/auth/me", nil, here).Code != 401 {
		t.Fatal("revoke-all left this session alive")
	}
}

func TestCannotRevokeAnotherUsersSession(t *testing.T) {
	v := newDNSEnv(t)
	hash, _ := secrets.HashPassword("another long passphrase")
	if _, err := v.q.CreateUser(context.Background(), db.CreateUserParams{Username: "bob", DisplayName: "Bob", PasswordHash: hash, Role: "user", AvatarSource: "initials"}); err != nil {
		t.Fatal(err)
	}
	bob := cookie(do(t, v.h, "POST", "/api/auth/login", map[string]string{"login": "bob", "password": "another long passphrase"}), sessionCookie)
	var list []sessionJSON
	decodeInto(t, do(t, v.h, "GET", "/api/sessions", nil, v.admin), &list)
	if rec := do(t, v.h, "DELETE", "/api/sessions/"+list[0].ID, nil, bob); rec.Code != 404 {
		t.Fatalf("bob revoked the admin's session: %d", rec.Code)
	}
	if do(t, v.h, "GET", "/api/auth/me", nil, v.admin).Code != 200 {
		t.Fatal("admin session was affected")
	}
}

// Regression: the wizard's setup cookie must be sent to every endpoint the wizard
// calls, including the Gravatar preview outside /api/setup.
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
