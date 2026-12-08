package server

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/peltonapp/krondns/internal/store/db"
)

func TestPasskeyRegistrationStartsOnlyWithThePassword(t *testing.T) {
	v := newDNSEnv(t)
	if rec := v.post(t, "/api/profile/passkeys/begin", map[string]string{"password": "wrong wrong wrong"}, v.admin); rec.Code != 422 {
		t.Fatalf("wrong password = %d", rec.Code)
	}
	if rec := do(t, v.h, "POST", "/api/profile/passkeys/begin", map[string]string{"password": "correct horse battery"}); rec.Code != 401 {
		t.Fatalf("not signed in = %d", rec.Code)
	}
	rec := v.post(t, "/api/profile/passkeys/begin", map[string]string{"password": "correct horse battery"}, v.admin)
	if rec.Code != 200 {
		t.Fatalf("begin = %d %s", rec.Code, rec.Body)
	}
	var out struct {
		Token   string
		Options struct {
			PublicKey struct {
				Challenge string
				RP        struct{ ID, Name string }
				User      struct{ ID, Name string }
				Selection struct {
					ResidentKey      string `json:"residentKey"`
					UserVerification string `json:"userVerification"`
				} `json:"authenticatorSelection"`
			} `json:"publicKey"`
		}
	}
	decodeInto(t, rec, &out)
	pk := out.Options.PublicKey
	if out.Token == "" || len(pk.Challenge) < 20 || pk.RP.ID != "dns.example.com" || pk.User.Name != "arne" {
		t.Fatalf("options = %+v", out)
	}
	// Discoverable and user-verified: the passkey alone identifies and unlocks the account.
	if pk.Selection.ResidentKey != "required" || pk.Selection.UserVerification != "required" {
		t.Fatalf("selection = %+v", pk.Selection)
	}
	// The user handle is opaque, not the account id.
	if pk.User.ID == "" || pk.User.ID == "MQ" {
		t.Fatalf("user handle = %q", pk.User.ID)
	}
}

func TestPasskeyFinishRejectsBadCeremonies(t *testing.T) {
	v := newDNSEnv(t)
	// No ceremony, or a made-up token.
	if rec := do(t, v.h, "POST", "/api/profile/passkeys/finish?token=nope", map[string]string{}, v.admin); rec.Code != 400 {
		t.Fatalf("unknown token = %d", rec.Code)
	}
	rec := v.post(t, "/api/profile/passkeys/begin", map[string]string{"password": "correct horse battery"}, v.admin)
	var out struct{ Token string }
	decodeInto(t, rec, &out)
	// A garbage answer from the "device" is refused, and the token is used up either way.
	if rec := do(t, v.h, "POST", "/api/profile/passkeys/finish?token="+out.Token, map[string]any{"id": "x", "rawId": "eA", "type": "public-key", "response": map[string]string{"clientDataJSON": "e30", "attestationObject": "e30"}}, v.admin); rec.Code != 400 {
		t.Fatalf("garbage answer = %d %s", rec.Code, rec.Body)
	}
	if rec := do(t, v.h, "POST", "/api/profile/passkeys/finish?token="+out.Token, map[string]string{}, v.admin); rec.Code != 400 || !strings.Contains(rec.Body.String(), "start again") {
		t.Fatalf("a ceremony works once: %d %s", rec.Code, rec.Body)
	}
	// Another account cannot finish this one's ceremony.
	v.createUser(t, "bob", "user")
	bob := v.login(t, "bob", "a long passphrase")
	rec = v.post(t, "/api/profile/passkeys/begin", map[string]string{"password": "correct horse battery"}, v.admin)
	decodeInto(t, rec, &out)
	if rec := do(t, v.h, "POST", "/api/profile/passkeys/finish?token="+out.Token, map[string]string{}, bob); rec.Code != 400 {
		t.Fatalf("someone else's ceremony = %d", rec.Code)
	}
}

func TestPasskeySignInRefusesWhatIsNotAPasskey(t *testing.T) {
	v := newDNSEnv(t)
	rec := do(t, v.h, "POST", "/api/auth/passkey/begin", map[string]string{})
	if rec.Code != 200 {
		t.Fatalf("login begin = %d %s", rec.Code, rec.Body)
	}
	var out struct {
		Token   string
		Options struct {
			PublicKey struct {
				Challenge        string
				UserVerification string `json:"userVerification"`
				AllowCredentials []any  `json:"allowCredentials"`
			} `json:"publicKey"`
		}
	}
	decodeInto(t, rec, &out)
	if out.Options.PublicKey.UserVerification != "required" || len(out.Options.PublicKey.AllowCredentials) != 0 {
		t.Fatalf("options = %+v", out.Options.PublicKey)
	}
	bad := map[string]any{"id": "eA", "rawId": "eA", "type": "public-key", "response": map[string]string{"authenticatorData": "e30", "clientDataJSON": "e30", "signature": "e30"}}
	if rec := do(t, v.h, "POST", "/api/auth/passkey/finish?token="+out.Token, bad); rec.Code != 401 {
		t.Fatalf("a forged assertion = %d %s", rec.Code, rec.Body)
	}
	if rec := do(t, v.h, "POST", "/api/auth/passkey/finish?token="+out.Token, bad); rec.Code != 401 {
		t.Fatalf("a used ceremony = %d", rec.Code)
	}
	if rec := do(t, v.h, "GET", "/api/auth/me", nil); rec.Code != 401 {
		t.Fatal("nothing signed in")
	}
}

func TestPasskeyListAndRemoveAreScopedAndNeedThePassword(t *testing.T) {
	v := newDNSEnv(t)
	ctx := t.Context()
	admin, _ := v.q.GetUserByLogin(ctx, "arne")
	cred, _ := json.Marshal(webauthn.Credential{ID: []byte("cred-1")})
	pk, err := v.q.CreatePasskey(ctx, dbPasskey(admin.ID, "cred-1", "Laptop", string(cred)))
	if err != nil {
		t.Fatal(err)
	}
	var list []passkeyJSON
	decodeInto(t, do(t, v.h, "GET", "/api/profile/passkeys", nil, v.admin), &list)
	if len(list) != 1 || list[0].Name != "Laptop" {
		t.Fatalf("list = %+v", list)
	}
	v.createUser(t, "bob", "user")
	bob := v.login(t, "bob", "a long passphrase")
	decodeInto(t, do(t, v.h, "GET", "/api/profile/passkeys", nil, bob), &list)
	if len(list) != 0 {
		t.Fatalf("bob sees %d of the admin's passkeys", len(list))
	}
	path := "/api/profile/passkeys/" + itoa(pk.ID) + "/remove"
	if rec := v.post(t, path, map[string]string{"password": "a long passphrase"}, bob); rec.Code != 404 && rec.Code != 422 {
		t.Fatalf("bob removing it = %d", rec.Code)
	}
	if rec := v.post(t, path, map[string]string{"password": "nope nope nope"}, v.admin); rec.Code != 422 {
		t.Fatalf("wrong password = %d", rec.Code)
	}
	if rec := v.post(t, path, map[string]string{"password": "correct horse battery"}, v.admin); rec.Code != 204 {
		t.Fatalf("remove = %d", rec.Code)
	}
	if n, _ := v.q.CountPasskeys(ctx, admin.ID); n != 0 {
		t.Fatal("still there")
	}
}

func TestCeremoniesWorkOnceAndExpire(t *testing.T) {
	c := newCeremonies()
	tok := c.start(webauthn.SessionData{Challenge: "abc"}, 7)
	got, ok := c.take(tok)
	if !ok || got.data.Challenge != "abc" || got.userID != 7 {
		t.Fatalf("take = %+v %v", got, ok)
	}
	if _, ok := c.take(tok); ok {
		t.Fatal("a ceremony must work once")
	}
	tok = c.start(webauthn.SessionData{}, 1)
	c.mu.Lock()
	for k, v := range c.m {
		v.expires = time.Now().Add(-time.Second)
		c.m[k] = v
	}
	c.mu.Unlock()
	if _, ok := c.take(tok); ok {
		t.Fatal("an expired ceremony must not work")
	}
}

func dbPasskey(userID int64, id, name, cred string) db.CreatePasskeyParams {
	return db.CreatePasskeyParams{UserID: userID, CredentialID: []byte(id), Name: name, CredentialJson: cred}
}
