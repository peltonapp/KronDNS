package server

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/peltonapp/krondns/internal/auth"
	"github.com/peltonapp/krondns/internal/secrets"
	"github.com/peltonapp/krondns/internal/store/db"
)

const (
	sessionCookie = "krondns_session"
	sessionTTL    = 14 * 24 * time.Hour
	timeFmt       = "2006-01-02T15:04:05.000Z"
)

func now() string { return time.Now().UTC().Format(timeFmt) }

type userJSON struct {
	ID           int64  `json:"id"`
	Username     string `json:"username"`
	DisplayName  string `json:"displayName"`
	Email        string `json:"email,omitempty"`
	Role         string `json:"role"`
	AvatarSource string `json:"avatarSource"`
	// Welcome is true until the account has seen the welcome animation once.
	Welcome bool `json:"welcome"`
	// Theme is auto (follow the device), light or dark.
	Theme string `json:"theme"`
}

func toUserJSON(u db.User) userJSON {
	return userJSON{u.ID, u.Username, u.DisplayName, u.Email.String, u.Role, u.AvatarSource, !u.WelcomedAt.Valid, u.Theme}
}

// dummyHash makes unknown-user logins cost as much as known-user ones.
var dummyHash, _ = secrets.HashPassword("krondns-dummy-password")

func (s *Server) currentUser(r *http.Request) (db.User, bool) {
	if u, ok := r.Context().Value(localUser{}).(db.User); ok {
		return u, true // the CLI calling in-process (see local.go); a context never comes from the network
	}
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return db.User{}, false
	}
	u, err := s.Q.GetSessionUser(r.Context(), db.GetSessionUserParams{
		IDHash: auth.HashToken(c.Value), ExpiresAt: now(),
	})
	if err != nil {
		return db.User{}, false
	}
	// Record activity, at most every 5 minutes per session (the UPDATE matches nothing otherwise).
	s.Q.TouchSession(r.Context(), db.TouchSessionParams{
		Now: now(), IDHash: auth.HashToken(c.Value), StaleBefore: time.Now().Add(-5 * time.Minute).UTC().Format(timeFmt),
	})
	return u, true
}

// requireUser guards API handlers.
func (s *Server) requireUser(h func(http.ResponseWriter, *http.Request, db.User)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, ok := s.currentUser(r)
		if !ok {
			apiError(w, http.StatusUnauthorized, "sign in required")
			return
		}
		h(w, r, u)
	}
}

func (s *Server) startSession(w http.ResponseWriter, r *http.Request, q *db.Queries, userID int64) error {
	value, hash := auth.NewToken()
	exp := time.Now().Add(sessionTTL)
	ua := r.UserAgent()
	if len(ua) > 300 {
		ua = ua[:300]
	}
	if err := q.CreateSession(r.Context(), db.CreateSessionParams{
		IDHash: hash, PublicID: sql.NullString{String: auth.NewPublicID(), Valid: true}, UserID: userID,
		UserAgent: ua, Ip: clientIP(r), LastSeenAt: now(), ExpiresAt: exp.UTC().Format(timeFmt),
	}); err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: value, Path: "/", Expires: exp,
		HttpOnly: true, Secure: isHTTPS(r), SameSite: http.SameSiteLaxMode,
	})
	return nil
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req struct{ Login, Password, Captcha string }
	if !decode(w, r, &req) {
		return
	}
	login := strings.TrimSpace(req.Login)
	ip := clientIP(r)
	acctKey := strings.ToLower(clip(login, 128))
	pairKey := ip + "|" + acctKey
	if s.loginPair.Blocked(pairKey) || s.loginIP.Blocked(ip) {
		w.Header().Set("Retry-After", "900")
		apiError(w, http.StatusTooManyRequests, "too many attempts, try again later")
		return
	}
	st := s.signinState(pairKey, ip, acctKey)
	// A name that is being guessed at, from anywhere, is checked at a growing pace (never locked).
	if wait, ok := s.acctGate.allow(acctKey, acctSpacing(st.acct)); !ok {
		w.Header().Set("Retry-After", retrySeconds(wait))
		apiError(w, http.StatusTooManyRequests, "too many attempts on this account, wait "+retrySeconds(wait)+" seconds and try again")
		return
	}
	// The captcha is checked before the password, which also keeps the slow hash for real attempts.
	if captchaNeeded(s.signinSettings(r.Context()).Captcha, st) && !s.captcha.Verify(req.Captcha) {
		if req.Captcha != "" {
			s.loginIP.Fail(ip) // a wrong answer is a failed attempt
		}
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "please complete the check first", "field": "captcha", "captcha": true, "status": 403})
		return
	}

	u, err := s.Q.GetUserByLogin(r.Context(), login)
	hash := dummyHash
	if err == nil {
		hash = u.PasswordHash
	}
	ok, _ := secrets.VerifyPassword(req.Password, hash)
	if err != nil || !ok {
		pair := s.loginPair.Fail(pairKey)
		s.loginIP.Fail(ip)
		s.loginAcct.Fail(acctKey)
		s.audit(r, db.User{}, "auth.login_failed", "user", clip(login, 64), 0, nil)
		if pair == s.loginPair.Max() { // once, when the block starts
			s.audit(r, db.User{}, "auth.login_blocked", "user", clip(login, 64), 0, map[string]any{"for": "15 minutes"})
		}
		apiError(w, http.StatusUnauthorized, "wrong username or password")
		return
	}
	s.loginPair.Reset(pairKey)
	if s.secondFactor(r, u.ID) {
		writeJSON(w, http.StatusOK, map[string]any{"twoFactor": true, "ticket": s.tickets.issue(u.ID)})
		return
	}
	if err := s.startSession(w, r, s.Q, u.ID); err != nil {
		apiError(w, http.StatusInternalServerError, "could not start session")
		return
	}
	s.audit(r, u, "auth.login", "user", u.Username, 0, map[string]any{"method": "password"})
	writeJSON(w, http.StatusOK, toUserJSON(u))
}

// clip shortens text that came from outside before it is stored.
func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		s.Q.DeleteSession(r.Context(), auth.HashToken(c.Value))
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteLaxMode})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleMe(w http.ResponseWriter, _ *http.Request, u db.User) {
	writeJSON(w, http.StatusOK, toUserJSON(u))
}

func (s *Server) needsSetup(r *http.Request) (bool, error) {
	n, err := s.Q.CountUsers(r.Context())
	return n == 0, err
}

var errAlreadySetUp = errors.New("already set up")

func isNoRows(err error) bool { return errors.Is(err, sql.ErrNoRows) }

func (s *Server) handleWelcomeSeen(w http.ResponseWriter, r *http.Request, u db.User) {
	s.Q.MarkWelcomed(r.Context(), db.MarkWelcomedParams{WelcomedAt: sqlNull(now()), ID: u.ID})
	w.WriteHeader(http.StatusNoContent)
}
