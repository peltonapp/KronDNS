package server

import (
	"context"
	"encoding/json"
	"github.com/peltonapp/krondns/internal/store/db"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Protection of the sign-in against guessing, on top of the plain failure limits in handleLogin:
//
//   - failures are counted per address, per address and name, and per name across every address;
//   - a name that is being guessed at (many failures from anywhere) gets a growing pause between
//     password checks instead of a lockout, so nobody can lock the owner out by failing on purpose;
//   - an optional captcha: a proof-of-work puzzle (internal/auth/captcha.go), asked always or only
//     when the counters look like guessing.

const (
	captchaOff        = "off"
	captchaSuspicious = "suspicious"
	captchaAlways     = "always"

	signinKey = "signin"
)

type signinSettings struct {
	// Captcha is "off", "suspicious" (only after failed attempts) or "always".
	Captcha string `json:"captcha"`
}

func (s *Server) signinSettings(ctx context.Context) signinSettings {
	cfg := signinSettings{Captcha: captchaOff}
	if raw, err := s.Q.GetSetting(ctx, signinKey); err == nil {
		json.Unmarshal([]byte(raw), &cfg)
	}
	switch cfg.Captcha {
	case captchaOff, captchaSuspicious, captchaAlways:
	default:
		cfg.Captcha = captchaOff
	}
	return cfg
}

func (s *Server) handleGetSignin(w http.ResponseWriter, r *http.Request, _ db.User) {
	writeJSON(w, http.StatusOK, s.signinSettings(r.Context()))
}

func (s *Server) handlePutSignin(w http.ResponseWriter, r *http.Request, u db.User) {
	var req signinSettings
	if !decode(w, r, &req) {
		return
	}
	if req.Captcha != captchaOff && req.Captcha != captchaSuspicious && req.Captcha != captchaAlways {
		fieldError(w, "captcha", "choose off, after failed attempts, or always")
		return
	}
	b, _ := json.Marshal(req)
	if err := s.Q.SetSetting(r.Context(), db.SetSettingParams{Key: signinKey, Value: string(b)}); err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	writeJSON(w, http.StatusOK, req)
}

// handleAuthOptions tells the sign-in page whether to show the check up front. It is public.
func (s *Server) handleAuthOptions(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.signinSettings(r.Context()))
}

// signinState is what the counters say about one attempt.
type signinState struct{ pair, ip, acct int }

func (s *Server) signinState(pairKey, ip, acctKey string) signinState {
	return signinState{s.loginPair.Count(pairKey), s.loginIP.Count(ip), s.loginAcct.Count(acctKey)}
}

// captchaNeeded: always in "always" mode; in "suspicious" mode once the counters look like guessing.
func captchaNeeded(mode string, st signinState) bool {
	switch mode {
	case captchaAlways:
		return true
	case captchaSuspicious:
		return st.pair >= 2 || st.ip >= 5 || st.acct >= 5
	}
	return false
}

// captchaMax is the size of the puzzle: about a second of work in a browser, and several times
// that while an address or a name is being hammered.
func captchaMax(st signinState) int {
	if st.ip >= 10 || st.acct >= 20 {
		return 600_000
	}
	return 150_000
}

// acctSpacing is the pause enforced between password checks for a name that is being guessed at.
func acctSpacing(fails int) time.Duration {
	if fails < 10 {
		return 0
	}
	return min(time.Duration(fails/10)*2*time.Second, 30*time.Second)
}

type acctGate struct {
	mu   sync.Mutex
	next map[string]time.Time
}

// allow says whether a password check for key may run now; when it may not, how long to wait.
func (g *acctGate) allow(key string, spacing time.Duration) (time.Duration, bool) {
	if spacing <= 0 {
		return 0, true
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	now := time.Now()
	if g.next == nil {
		g.next = map[string]time.Time{}
	}
	if len(g.next) > 5000 {
		for k, t := range g.next {
			if now.After(t) {
				delete(g.next, k)
			}
		}
	}
	if t, ok := g.next[key]; ok && now.Before(t) {
		return t.Sub(now), false
	}
	g.next[key] = now.Add(spacing)
	return 0, true
}

// handleCaptcha hands out a puzzle. It costs the server a hash, so it is limited per address.
func (s *Server) handleCaptcha(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	if s.captchaIP.Blocked(ip) {
		w.Header().Set("Retry-After", "60")
		apiError(w, http.StatusTooManyRequests, "too many requests, wait a minute")
		return
	}
	s.captchaIP.Fail(ip) // counts every request: the limit is requests per minute
	login := strings.ToLower(clip(strings.TrimSpace(r.URL.Query().Get("login")), 128))
	st := s.signinState(ip+"|"+login, ip, login)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, s.captcha.New(captchaMax(st)))
}

// connectionInfo helps an admin see how requests reach the server, to get a reverse proxy right.
type connectionInfo struct {
	// SeenAs is the address KronDNS takes this request to come from.
	SeenAs string `json:"seenAs"`
	// Peer is the address of the TCP connection itself (the proxy, when there is one).
	Peer string `json:"peer"`
	// Forwarded is true when the request carries X-Forwarded-For or X-Real-IP.
	Forwarded bool `json:"forwarded"`
	// Trusted is true when the peer is in KRONDNS_TRUSTED_PROXIES.
	Trusted bool `json:"trusted"`
}

func (s *Server) handleConnection(w http.ResponseWriter, r *http.Request, _ db.User) {
	peer, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		peer = r.RemoteAddr
	}
	fwd := r.Header.Get("X-Forwarded-For") != "" || r.Header.Get("X-Real-IP") != ""
	writeJSON(w, http.StatusOK, connectionInfo{SeenAs: clientIP(r), Peer: peer, Forwarded: fwd, Trusted: peerTrusted(peer)})
}

func retrySeconds(d time.Duration) string {
	return strconv.Itoa(int((d + time.Second - 1) / time.Second))
}
