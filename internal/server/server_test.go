package server

import (
	"bytes"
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
