package server

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/TRC-Loop/krondns/internal/auth"
	"github.com/TRC-Loop/krondns/internal/ipdetect"
	"github.com/TRC-Loop/krondns/internal/scheduler"
	"github.com/TRC-Loop/krondns/internal/store/db"
)

// detectThrottle keeps repeated trigger calls from hammering the public echo
// services: within this window the last detection result is reused.
const detectThrottle = 15 * time.Second

type detectCache struct {
	mu   sync.Mutex
	at   time.Time
	res  ipdetect.Result
	err  error
	have bool
}

// detect runs (or reuses) a detection and reports it for the given hosts. force skips the
// throttle, for a person who just pressed a button and expects a fresh answer.
func (s *Server) detect(ctx context.Context, hosts []db.Host, force bool) (ipdetect.Result, error) {
	s.dc.mu.Lock()
	defer s.dc.mu.Unlock()
	if !force && s.dc.have && time.Since(s.dc.at) < detectThrottle {
		// Reuse the result, but still make sure these hosts have it.
		if s.dc.err == nil {
			for _, h := range hosts {
				for _, ip := range []string{s.dc.res.V4.String(), s.dc.res.V6.String()} {
					if addr, ok := parseAddr(ip); ok {
						s.Engine.ReportIP(ctx, h.ID, addr, "detect")
					}
				}
			}
		}
		return s.dc.res, s.dc.err
	}
	fn := s.Detect
	if fn == nil {
		fn = func(ctx context.Context, hosts []db.Host) (ipdetect.Result, error) {
			return scheduler.DetectAndReport(ctx, s.Q, s.Engine, hosts)
		}
	}
	res, err := fn(ctx, hosts)
	s.dc.at, s.dc.res, s.dc.err, s.dc.have = time.Now(), res, err, true
	return res, err
}

// ---- token management (signed-in user) -------------------------------------

type apiTokenJSON struct {
	ID         int64  `json:"id"`
	Prefix     string `json:"prefix"`
	Label      string `json:"label"`
	CreatedAt  string `json:"createdAt"`
	LastUsedAt string `json:"lastUsedAt,omitempty"`
	Revoked    bool   `json:"revoked"`
}

func (s *Server) handleListAPITokens(w http.ResponseWriter, r *http.Request, u db.User) {
	rows, err := s.Q.ListAPITokens(r.Context(), u.ID)
	if err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	out := make([]apiTokenJSON, 0, len(rows))
	for _, t := range rows {
		out = append(out, apiTokenJSON{t.ID, t.Prefix, t.Label, t.CreatedAt, t.LastUsedAt.String, t.RevokedAt.Valid})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleCreateAPIToken(w http.ResponseWriter, r *http.Request, u db.User) {
	var req struct{ Label string }
	if !decode(w, r, &req) {
		return
	}
	label := strings.TrimSpace(req.Label)
	if len([]rune(label)) > 64 {
		fieldError(w, "label", "at most 64 characters")
		return
	}
	prefix, secret, hash := auth.NewHostToken()
	t, err := s.Q.CreateAPIToken(r.Context(), db.CreateAPITokenParams{UserID: u.ID, Prefix: prefix, TokenHash: hash, Label: label})
	if err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": t.ID, "prefix": prefix, "token": prefix + "." + secret})
}

func (s *Server) handleRevokeAPIToken(w http.ResponseWriter, r *http.Request, u db.User) {
	id, ok := idParam(r)
	if !ok {
		writeError(w, r, http.StatusNotFound)
		return
	}
	if n, _ := s.Q.RevokeAPIToken(r.Context(), db.RevokeAPITokenParams{ID: id, UserID: u.ID}); n == 0 {
		apiError(w, http.StatusNotFound, "not found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- the webhook -------------------------------------------------------------

func (s *Server) authAPIToken(ctx context.Context, token string) (db.User, bool) {
	prefix, secret, _ := strings.Cut(token, ".")
	t, err := s.Q.GetAPITokenByPrefix(ctx, prefix)
	if err != nil {
		subtle.ConstantTimeCompare(auth.HashToken(secret), auth.HashToken("x"))
		return db.User{}, false
	}
	h := sha256.Sum256([]byte(secret))
	if subtle.ConstantTimeCompare(h[:], t.TokenHash) != 1 {
		return db.User{}, false
	}
	u, err := s.Q.GetUser(ctx, t.UserID)
	if err != nil {
		return db.User{}, false
	}
	s.Q.TouchAPIToken(ctx, t.ID)
	return u, true
}

type triggeredHost struct {
	Name    string `json:"name"`
	Mode    string `json:"mode"`
	IPv4    string `json:"ipv4,omitempty"`
	IPv6    string `json:"ipv6,omitempty"`
	Records int    `json:"recordsQueued"`
}

// handleTrigger re-detects (for auto-detect hosts) and force-syncs the caller's
// domains: all of them, or only those named with ?host=a&host=b or ?hosts=a,b.
func (s *Server) handleTrigger(w http.ResponseWriter, r *http.Request) {
	if s.pushLimited(r) {
		apiError(w, http.StatusTooManyRequests, "too many attempts")
		return
	}
	token := r.PathValue("token")
	if token == "" {
		token = strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	}
	user, ok := s.authAPIToken(r.Context(), token)
	if !ok {
		s.pushIP.Fail(clientIP(r))
		apiError(w, http.StatusUnauthorized, "invalid token")
		return
	}
	// One call per user every few seconds is plenty for a "sync now" button.
	key := "trigger|" + strconv.FormatInt(user.ID, 10)
	if s.triggerRL.Blocked(key) {
		w.Header().Set("Retry-After", "5")
		apiError(w, http.StatusTooManyRequests, "triggered a moment ago, try again in a few seconds")
		return
	}
	s.triggerRL.Fail(key)

	q := r.URL.Query()
	want := map[string]bool{}
	for _, n := range q["host"] {
		want[strings.ToLower(strings.TrimSpace(n))] = true
	}
	for _, n := range strings.Split(q.Get("hosts"), ",") {
		if n = strings.ToLower(strings.TrimSpace(n)); n != "" {
			want[n] = true
		}
	}
	all, err := s.Q.ListHosts(r.Context(), user.ID)
	if err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	var targets []db.Host
	for _, h := range all {
		if len(want) == 0 || want[strings.ToLower(h.Name)] {
			targets = append(targets, h)
			delete(want, strings.ToLower(h.Name))
		}
	}
	unknown := make([]string, 0, len(want))
	for n := range want {
		unknown = append(unknown, n)
	}
	if len(targets) == 0 {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "no matching domains", "unknown": unknown, "status": 404})
		return
	}

	resp := s.syncHosts(r.Context(), targets, false)
	resp["unknown"] = unknown
	writeJSON(w, http.StatusOK, resp)
}

// syncHosts re-detects the public address (when any target is in auto-detect mode) and
// force-syncs every target to its provider. The result is what the webhook and the
// "Update now" button both report.
func (s *Server) syncHosts(ctx context.Context, targets []db.Host, force bool) map[string]any {
	resp := map[string]any{}
	var detectHosts []db.Host
	for _, h := range targets {
		if h.Mode == "detect" {
			detectHosts = append(detectHosts, h)
		}
	}
	if len(detectHosts) > 0 {
		dctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		res, err := s.detect(dctx, detectHosts, force)
		cancel()
		if err != nil {
			resp["detectError"] = err.Error()
		} else {
			resp["detected"] = map[string]string{"ipv4": addrString(res.V4.String()), "ipv6": addrString(res.V6.String())}
		}
	}
	out := make([]triggeredHost, 0, len(targets))
	for _, h := range targets {
		n, _ := s.Engine.ForceSync(ctx, h.ID)
		cur, err := s.Q.GetHost(ctx, h.ID) // re-read: detection may have just changed it
		if err != nil {
			cur = h
		}
		out = append(out, triggeredHost{cur.Name, cur.Mode, cur.Ipv4.String, cur.Ipv6.String, n})
	}
	resp["hosts"] = out
	return resp
}

func addrString(s string) string {
	if s == "invalid IP" {
		return ""
	}
	return s
}
