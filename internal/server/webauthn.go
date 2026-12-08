package server

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/peltonapp/krondns/internal/auth"
	"github.com/peltonapp/krondns/internal/store/db"
)

// relyingParty builds the WebAuthn relying party from the instance's public URL. A passkey
// is bound to that host name: change the public URL to another host and existing passkeys
// stop working (the settings page says so). The origin is never taken from the request, so
// a look-alike site proxying to this server cannot be accepted.
func (s *Server) relyingParty(r *http.Request) (*webauthn.WebAuthn, error) {
	info := s.instanceInfo(r.Context(), r)
	u, err := url.Parse(info.PublicURL)
	if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, errors.New("set a public URL in Settings, Instance first")
	}
	return webauthn.New(&webauthn.Config{
		RPDisplayName: info.Name,
		RPID:          u.Hostname(),
		RPOrigins:     []string{u.Scheme + "://" + u.Host},
	})
}

// wUser is an account as the WebAuthn library sees it.
type wUser struct {
	handle []byte
	user   db.User
	creds  []webauthn.Credential
}

func (u wUser) WebAuthnID() []byte                         { return u.handle }
func (u wUser) WebAuthnName() string                       { return u.user.Username }
func (u wUser) WebAuthnDisplayName() string                { return u.user.DisplayName }
func (u wUser) WebAuthnCredentials() []webauthn.Credential { return u.creds }

// handle is the opaque id passkeys keep for the account: random, never the user id.
func (s *Server) webauthnHandle(ctx context.Context, userID int64) ([]byte, error) {
	if h, err := s.Q.GetWebAuthnHandle(ctx, userID); err == nil {
		return h, nil
	}
	h := make([]byte, 32)
	rand.Read(h)
	if err := s.Q.SetWebAuthnHandle(ctx, db.SetWebAuthnHandleParams{UserID: userID, Handle: h}); err != nil {
		return nil, err
	}
	return s.Q.GetWebAuthnHandle(ctx, userID)
}

var errHandleMismatch = errors.New("passkey does not belong to that account")

func decodeCredential(raw string) (webauthn.Credential, error) {
	var c webauthn.Credential
	err := json.Unmarshal([]byte(raw), &c)
	return c, err
}

// loadWUser reads an account with all its passkeys.
func (s *Server) loadWUser(ctx context.Context, u db.User) (wUser, error) {
	h, err := s.webauthnHandle(ctx, u.ID)
	if err != nil {
		return wUser{}, err
	}
	rows, err := s.Q.ListPasskeys(ctx, u.ID)
	if err != nil {
		return wUser{}, err
	}
	out := wUser{handle: h, user: u}
	for _, p := range rows {
		if c, err := decodeCredential(p.CredentialJson); err == nil {
			out.creds = append(out.creds, c)
		}
	}
	return out, nil
}

// ceremonies keeps the challenge of a registration or sign-in between its two requests.
// In memory and single-use: a restart just means starting the ceremony again.
type ceremonies struct {
	mu sync.Mutex
	m  map[string]ceremony
}

type ceremony struct {
	data    webauthn.SessionData
	userID  int64 // 0 for a sign-in, where the passkey says who it is
	expires time.Time
}

func newCeremonies() *ceremonies { return &ceremonies{m: map[string]ceremony{}} }

func (c *ceremonies) start(data webauthn.SessionData, userID int64) string {
	token, hash := auth.NewToken()
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	for k, v := range c.m {
		if now.After(v.expires) {
			delete(c.m, k)
		}
	}
	c.m[string(hash)] = ceremony{data: data, userID: userID, expires: now.Add(5 * time.Minute)}
	return token
}

// take returns and removes a ceremony; it works once.
func (c *ceremonies) take(token string) (ceremony, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	k := string(auth.HashToken(token))
	v, ok := c.m[k]
	delete(c.m, k)
	return v, ok && time.Now().Before(v.expires)
}

func exclusions(creds []webauthn.Credential) []protocol.CredentialDescriptor {
	out := make([]protocol.CredentialDescriptor, len(creds))
	for i, c := range creds {
		out[i] = c.Descriptor()
	}
	return out
}
