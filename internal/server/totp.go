package server

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"time"

	"rsc.io/qr"

	"github.com/peltonapp/krondns/internal/auth"
	"github.com/peltonapp/krondns/internal/secrets"
	"github.com/peltonapp/krondns/internal/store/db"
)

const recoveryCodeCount = 10

// qrDataURL draws text as a QR code (an SVG, as a data URL for an <img>).
func qrDataURL(text string) (string, error) {
	code, err := qr.Encode(text, qr.M)
	if err != nil {
		return "", err
	}
	const quiet = 4
	size := code.Size + 2*quiet
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" shape-rendering="crispEdges"><rect width="%d" height="%d" fill="#fff"/><path fill="#000" d="`, size, size, size, size)
	for y := 0; y < code.Size; y++ {
		for x := 0; x < code.Size; x++ {
			if code.Black(x, y) {
				fmt.Fprintf(&b, "M%d %dh1v1h-1z", x+quiet, y+quiet)
			}
		}
	}
	b.WriteString(`"/></svg>`)
	return "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(b.String())), nil
}

// recheckPassword asks for the account password again before a security change, with its
// own limit so a hijacked session cannot be used to guess it.
func (s *Server) recheckPassword(w http.ResponseWriter, u db.User, password string) bool {
	key := fmt.Sprintf("recheck|%d", u.ID)
	if s.secRL.Blocked(key) {
		w.Header().Set("Retry-After", "900")
		apiError(w, http.StatusTooManyRequests, "too many attempts, try again later")
		return false
	}
	if ok, _ := secrets.VerifyPassword(password, u.PasswordHash); !ok {
		s.secRL.Fail(key)
		fieldError(w, "password", "that is not your current password")
		return false
	}
	s.secRL.Reset(key)
	return true
}

type totpStatus struct {
	Enabled       bool `json:"enabled"`
	RecoveryCodes int  `json:"recoveryCodes"` // unused ones left
}

func (s *Server) handleTOTPStatus(w http.ResponseWriter, r *http.Request, u db.User) {
	st := totpStatus{}
	if t, err := s.Q.GetTOTP(r.Context(), u.ID); err == nil && t.EnabledAt.Valid {
		st.Enabled = true
		n, _ := s.Q.CountRecoveryCodes(r.Context(), u.ID)
		st.RecoveryCodes = int(n)
	}
	writeJSON(w, http.StatusOK, st)
}

// handleTOTPSetup starts enrolment: a new secret, kept pending until a code from the app proves it works.
func (s *Server) handleTOTPSetup(w http.ResponseWriter, r *http.Request, u db.User) {
	var req struct{ Password string }
	if !decode(w, r, &req) || !s.recheckPassword(w, u, req.Password) {
		return
	}
	if t, err := s.Q.GetTOTP(r.Context(), u.ID); err == nil && t.EnabledAt.Valid {
		apiError(w, http.StatusConflict, "two-factor sign-in is already on")
		return
	}
	secret := auth.NewTOTPSecret()
	sealed, err := s.Box.Seal([]byte(secret), "totp")
	if err != nil {
		apiError(w, http.StatusInternalServerError, "could not encrypt the secret")
		return
	}
	if err := s.Q.StartTOTP(r.Context(), db.StartTOTPParams{UserID: u.ID, SecretEnc: sealed}); err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	uri := auth.TOTPURI(s.instanceInfo(r.Context(), r).Name, u.Username, secret)
	img, err := qrDataURL(uri)
	if err != nil {
		apiError(w, http.StatusInternalServerError, "could not draw the QR code")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"secret": secret, "uri": uri, "qr": img})
}

// newRecoveryCodes replaces the account's codes and returns the new ones (the only time they are shown).
func (s *Server) newRecoveryCodes(r *http.Request, userID int64) ([]string, error) {
	if err := s.Q.DeleteRecoveryCodes(r.Context(), userID); err != nil {
		return nil, err
	}
	codes := auth.NewRecoveryCodes(recoveryCodeCount)
	for _, c := range codes {
		if err := s.Q.AddRecoveryCode(r.Context(), db.AddRecoveryCodeParams{UserID: userID, CodeHash: auth.HashToken(auth.NormalizeCode(c))}); err != nil {
			return nil, err
		}
	}
	return codes, nil
}

// handleTOTPEnable finishes enrolment with a code from the app and hands out the recovery codes.
func (s *Server) handleTOTPEnable(w http.ResponseWriter, r *http.Request, u db.User) {
	var req struct{ Code string }
	if !decode(w, r, &req) {
		return
	}
	t, err := s.Q.GetTOTP(r.Context(), u.ID)
	if err != nil || t.EnabledAt.Valid {
		apiError(w, http.StatusConflict, "start the setup first")
		return
	}
	secret, err := s.Box.Open(t.SecretEnc, "totp")
	if err != nil {
		apiError(w, http.StatusInternalServerError, "could not read the secret")
		return
	}
	step, ok := auth.VerifyTOTP(string(secret), req.Code, time.Now(), 0)
	if !ok {
		fieldError(w, "code", "that code is not right, check the clock on your phone and try the next one")
		return
	}
	if err := s.Q.EnableTOTP(r.Context(), db.EnableTOTPParams{LastStep: step, UserID: u.ID}); err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	codes, err := s.newRecoveryCodes(r, u.ID)
	if err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	s.audit(r, u, "auth.totp_enabled", "user", u.Username, 0, nil)
	writeJSON(w, http.StatusOK, map[string]any{"recoveryCodes": codes})
}

func (s *Server) handleTOTPDisable(w http.ResponseWriter, r *http.Request, u db.User) {
	var req struct{ Password string }
	if !decode(w, r, &req) || !s.recheckPassword(w, u, req.Password) {
		return
	}
	s.Q.DeleteRecoveryCodes(r.Context(), u.ID)
	if err := s.Q.DeleteTOTP(r.Context(), u.ID); err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	s.audit(r, u, "auth.totp_disabled", "user", u.Username, 0, nil)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleTOTPRecovery(w http.ResponseWriter, r *http.Request, u db.User) {
	var req struct{ Password string }
	if !decode(w, r, &req) || !s.recheckPassword(w, u, req.Password) {
		return
	}
	if t, err := s.Q.GetTOTP(r.Context(), u.ID); err != nil || !t.EnabledAt.Valid {
		apiError(w, http.StatusConflict, "two-factor sign-in is not on")
		return
	}
	codes, err := s.newRecoveryCodes(r, u.ID)
	if err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	s.audit(r, u, "auth.recovery_codes_renewed", "user", u.Username, 0, nil)
	writeJSON(w, http.StatusOK, map[string]any{"recoveryCodes": codes})
}
