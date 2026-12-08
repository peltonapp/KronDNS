package server

import (
	"context"
	"github.com/peltonapp/krondns/internal/secrets"
	"github.com/peltonapp/krondns/internal/store/db"
	"net/http"
	"testing"
)

func TestSessionManagement(t *testing.T) {
	h, gate := newTestServer(t)
	here := setupAdmin(t, h, gate)
	login := func() *http.Cookie {
		rec := do(t, h, "POST", "/api/auth/login", map[string]string{"login": "arne", "password": "correct horse battery"})
		return cookie(rec, sessionCookie)
	}
	phone, laptop := login(), login()

	var list []sessionJSON
	decodeList(t, do(t, h, "GET", "/api/sessions", nil, here), &list)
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
	decodeList(t, do(t, v.h, "GET", "/api/sessions", nil, v.admin), &list)
	if rec := do(t, v.h, "DELETE", "/api/sessions/"+list[0].ID, nil, bob); rec.Code != 404 {
		t.Fatalf("bob revoked the admin's session: %d", rec.Code)
	}
	if do(t, v.h, "GET", "/api/auth/me", nil, v.admin).Code != 200 {
		t.Fatal("admin session was affected")
	}
}

// Regression: the wizard's setup cookie must be sent to every endpoint the wizard
// calls, including the Gravatar preview outside /api/setup.
