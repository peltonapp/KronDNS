package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/peltonapp/krondns/internal/store/db"
)

type passkeyJSON struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	CreatedAt  string `json:"createdAt"`
	LastUsedAt string `json:"lastUsedAt,omitempty"`
}

func (s *Server) handleListPasskeys(w http.ResponseWriter, r *http.Request, u db.User) {
	rows, err := s.Q.ListPasskeys(r.Context(), u.ID)
	if err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	out := make([]passkeyJSON, 0, len(rows))
	for _, p := range rows {
		out = append(out, passkeyJSON{p.ID, p.Name, p.CreatedAt, p.LastUsedAt.String})
	}
	writeJSON(w, http.StatusOK, out)
}

// handlePasskeyBegin starts adding a passkey. The password is asked for again first.
func (s *Server) handlePasskeyBegin(w http.ResponseWriter, r *http.Request, u db.User) {
	var req struct{ Password string }
	if !decode(w, r, &req) || !s.recheckPassword(w, u, req.Password) {
		return
	}
	rp, err := s.relyingParty(r)
	if err != nil {
		apiError(w, http.StatusConflict, err.Error())
		return
	}
	wu, err := s.loadWUser(r.Context(), u)
	if err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	// A discoverable credential with user verification: the passkey itself carries the
	// account, so signing in needs neither a username nor a password.
	opts, data, err := rp.BeginRegistration(wu,
		webauthn.WithAuthenticatorSelection(protocol.AuthenticatorSelection{
			ResidentKey:      protocol.ResidentKeyRequirementRequired,
			UserVerification: protocol.VerificationRequired,
		}),
		webauthn.WithExclusions(exclusions(wu.creds)),
	)
	if err != nil {
		apiError(w, http.StatusInternalServerError, "could not start the registration")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"options": opts, "token": s.ceremonies.start(*data, u.ID)})
}

// handlePasskeyFinish stores the new passkey. The browser's answer is the request body.
func (s *Server) handlePasskeyFinish(w http.ResponseWriter, r *http.Request, u db.User) {
	c, ok := s.ceremonies.take(r.URL.Query().Get("token"))
	if !ok || c.userID != u.ID {
		apiError(w, http.StatusBadRequest, "that took too long, start again")
		return
	}
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	if name == "" {
		name = "Passkey"
	}
	if utf8.RuneCountInString(name) > 64 {
		name = string([]rune(name)[:64])
	}
	rp, err := s.relyingParty(r)
	if err != nil {
		apiError(w, http.StatusConflict, err.Error())
		return
	}
	wu, err := s.loadWUser(r.Context(), u)
	if err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	cred, err := rp.FinishRegistration(wu, c.data, r)
	if err != nil {
		apiError(w, http.StatusBadRequest, "the device's answer was not accepted: "+err.Error())
		return
	}
	raw, _ := json.Marshal(cred)
	p, err := s.Q.CreatePasskey(r.Context(), db.CreatePasskeyParams{UserID: u.ID, CredentialID: cred.ID, Name: name, CredentialJson: string(raw)})
	if err != nil {
		apiError(w, http.StatusConflict, "that passkey is already registered")
		return
	}
	s.audit(r, u, "auth.passkey_added", "user", u.Username, 0, map[string]any{"name": p.Name})
	writeJSON(w, http.StatusCreated, passkeyJSON{ID: p.ID, Name: p.Name, CreatedAt: p.CreatedAt})
}

func (s *Server) handleRemovePasskey(w http.ResponseWriter, r *http.Request, u db.User) {
	id, ok := idParam(r)
	if !ok {
		writeError(w, r, http.StatusNotFound)
		return
	}
	var req struct{ Password string }
	if !decode(w, r, &req) || !s.recheckPassword(w, u, req.Password) {
		return
	}
	if n, _ := s.Q.DeletePasskey(r.Context(), db.DeletePasskeyParams{ID: id, UserID: u.ID}); n == 0 {
		apiError(w, http.StatusNotFound, "not found")
		return
	}
	s.audit(r, u, "auth.passkey_removed", "user", u.Username, 0, nil)
	w.WriteHeader(http.StatusNoContent)
}

// handlePasskeyLoginBegin starts a sign-in with a passkey; no username is needed.
func (s *Server) handlePasskeyLoginBegin(w http.ResponseWriter, r *http.Request) {
	rp, err := s.relyingParty(r)
	if err != nil {
		apiError(w, http.StatusConflict, err.Error())
		return
	}
	opts, data, err := rp.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		apiError(w, http.StatusInternalServerError, "could not start the sign-in")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"options": opts, "token": s.ceremonies.start(*data, 0)})
}

// handlePasskeyLoginFinish checks the passkey's signature and starts a session. A passkey
// is two factors in one (the device and its unlock), so no code is asked for.
func (s *Server) handlePasskeyLoginFinish(w http.ResponseWriter, r *http.Request) {
	ipKey := "passkey|" + clientIP(r)
	if s.loginIP.Blocked(ipKey) {
		w.Header().Set("Retry-After", "900")
		apiError(w, http.StatusTooManyRequests, "too many attempts, try again later")
		return
	}
	fail := func() {
		s.loginIP.Fail(ipKey)
		s.audit(r, db.User{}, "auth.login_failed", "user", "passkey", 0, nil)
		apiError(w, http.StatusUnauthorized, "that passkey was not accepted")
	}
	c, ok := s.ceremonies.take(r.URL.Query().Get("token"))
	if !ok {
		apiError(w, http.StatusUnauthorized, "that took too long, try again")
		return
	}
	rp, err := s.relyingParty(r)
	if err != nil {
		apiError(w, http.StatusConflict, err.Error())
		return
	}
	var row db.Passkey
	handler := func(rawID, userHandle []byte) (webauthn.User, error) {
		p, err := s.Q.GetPasskeyByCredential(r.Context(), rawID)
		if err != nil {
			return nil, err
		}
		u, err := s.Q.GetUser(r.Context(), p.UserID)
		if err != nil {
			return nil, err
		}
		wu, err := s.loadWUser(r.Context(), u)
		if err != nil {
			return nil, err
		}
		if string(wu.handle) != string(userHandle) {
			return nil, errHandleMismatch
		}
		row = p
		return wu, nil
	}
	user, cred, err := rp.FinishPasskeyLogin(handler, c.data, r)
	if err != nil {
		fail()
		return
	}
	raw, _ := json.Marshal(cred)
	s.Q.TouchPasskey(r.Context(), db.TouchPasskeyParams{CredentialJson: string(raw), ID: row.ID})
	u := user.(wUser).user
	if err := s.startSession(w, r, s.Q, u.ID); err != nil {
		apiError(w, http.StatusInternalServerError, "could not start session")
		return
	}
	s.audit(r, u, "auth.login", "user", u.Username, 0, map[string]any{"method": "passkey"})
	writeJSON(w, http.StatusOK, toUserJSON(u))
}
