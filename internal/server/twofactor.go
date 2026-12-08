package server

import (
	"net/http"
	"sync"
	"time"

	"github.com/peltonapp/krondns/internal/auth"
	"github.com/peltonapp/krondns/internal/store/db"
)

// After the password is right, an account with two-factor sign-in gets a short-lived
// ticket instead of a session. The ticket plus a code (or a recovery code) is what
// finishes the sign-in. Tickets live in memory: a restart simply asks for the password again.
const (
	ticketTTL      = 5 * time.Minute
	ticketAttempts = 5
)

type ticket struct {
	userID   int64
	expires  time.Time
	attempts int
}

type ticketStore struct {
	mu sync.Mutex
	m  map[string]*ticket
}

func newTicketStore() *ticketStore { return &ticketStore{m: map[string]*ticket{}} }

func (ts *ticketStore) issue(userID int64) string {
	value, hash := auth.NewToken()
	ts.mu.Lock()
	defer ts.mu.Unlock()
	now := time.Now()
	for k, t := range ts.m { // forget old ones as we go
		if now.After(t.expires) {
			delete(ts.m, k)
		}
	}
	ts.m[string(hash)] = &ticket{userID: userID, expires: now.Add(ticketTTL)}
	return value
}

// attempt counts one try on the ticket and returns its user, or false when it is unknown, expired or used up.
func (ts *ticketStore) attempt(value string) (int64, bool) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	k := string(auth.HashToken(value))
	t, ok := ts.m[k]
	if !ok || time.Now().After(t.expires) {
		delete(ts.m, k)
		return 0, false
	}
	t.attempts++
	if t.attempts > ticketAttempts {
		delete(ts.m, k)
		return 0, false
	}
	return t.userID, true
}

func (ts *ticketStore) finish(value string) {
	ts.mu.Lock()
	delete(ts.m, string(auth.HashToken(value)))
	ts.mu.Unlock()
}

// secondFactor reports whether the user must give a code to sign in.
func (s *Server) secondFactor(r *http.Request, userID int64) bool {
	t, err := s.Q.GetTOTP(r.Context(), userID)
	return err == nil && t.EnabledAt.Valid
}

// handleLogin2FA completes a sign-in with a code from the app, or a recovery code.
func (s *Server) handleLogin2FA(w http.ResponseWriter, r *http.Request) {
	var req struct{ Ticket, Code string }
	if !decode(w, r, &req) {
		return
	}
	ipKey := "2fa|" + clientIP(r)
	if s.loginIP.Blocked(ipKey) {
		w.Header().Set("Retry-After", "900")
		apiError(w, http.StatusTooManyRequests, "too many attempts, try again later")
		return
	}
	userID, ok := s.tickets.attempt(req.Ticket)
	if !ok {
		apiError(w, http.StatusUnauthorized, "that sign-in expired, enter your password again")
		return
	}
	u, err := s.Q.GetUser(r.Context(), userID)
	if err != nil {
		apiError(w, http.StatusUnauthorized, "that sign-in expired, enter your password again")
		return
	}
	method := s.acceptSecondFactor(r, userID, req.Code)
	if method == "" {
		s.loginIP.Fail(ipKey)
		s.audit(r, u, "auth.login_failed", "user", u.Username, 0, map[string]any{"step": "second factor"})
		apiError(w, http.StatusUnauthorized, "that code is not right")
		return
	}
	s.tickets.finish(req.Ticket)
	if err := s.startSession(w, r, s.Q, u.ID); err != nil {
		apiError(w, http.StatusInternalServerError, "could not start session")
		return
	}
	s.audit(r, u, "auth.login", "user", u.Username, 0, map[string]any{"method": method})
	writeJSON(w, http.StatusOK, toUserJSON(u))
}

// acceptSecondFactor checks an app code (once per time step) or burns a recovery code. It
// says which one worked ("totp" or "recovery code"), or "" when neither did.
func (s *Server) acceptSecondFactor(r *http.Request, userID int64, code string) string {
	t, err := s.Q.GetTOTP(r.Context(), userID)
	if err != nil || !t.EnabledAt.Valid {
		return ""
	}
	if secret, err := s.Box.Open(t.SecretEnc, "totp"); err == nil {
		if step, ok := auth.VerifyTOTP(string(secret), code, time.Now(), t.LastStep); ok {
			// The step is stored only if it is newer: two requests with one code cannot both pass.
			if n, _ := s.Q.UseTOTPStep(r.Context(), db.UseTOTPStepParams{Step: step, UserID: userID}); n == 1 {
				return "totp"
			}
			return ""
		}
	}
	if n, _ := s.Q.UseRecoveryCode(r.Context(), db.UseRecoveryCodeParams{UserID: userID, CodeHash: auth.HashToken(auth.NormalizeCode(code))}); n == 1 {
		return "recovery code"
	}
	return ""
}
