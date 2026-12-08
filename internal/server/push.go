package server

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"github.com/peltonapp/krondns/internal/auth"
	"github.com/peltonapp/krondns/internal/engine"
	"github.com/peltonapp/krondns/internal/store/db"
	"net/http"
	"net/netip"
	"strings"
)

// ---- push endpoints (dyndns2 and webhook) ---------------------------------

// authHost resolves "prefix.secret" to its host, in constant time for the secret.
func (s *Server) authHost(ctx context.Context, prefix, secret string) (db.Host, bool) {
	t, err := s.Q.GetHostTokenByPrefix(ctx, prefix)
	if err != nil {
		subtle.ConstantTimeCompare(auth.HashToken(secret), auth.HashToken("x")) // keep timing similar
		return db.Host{}, false
	}
	h := sha256.Sum256([]byte(secret))
	if subtle.ConstantTimeCompare(h[:], t.TokenHash) != 1 {
		return db.Host{}, false
	}
	host, err := s.Q.GetHost(ctx, t.HostID)
	if err != nil {
		return db.Host{}, false
	}
	s.Q.TouchHostToken(ctx, t.ID)
	return host, true
}

func (s *Server) pushLimited(r *http.Request) bool { return s.pushIP.Blocked(clientIP(r)) }

// parseIPs reads explicit addresses, falling back to the caller's address.
func parseIPs(r *http.Request, raw ...string) []netip.Addr {
	var out []netip.Addr
	for _, v := range raw {
		for _, p := range strings.Split(v, ",") {
			if a, err := netip.ParseAddr(strings.TrimSpace(p)); err == nil {
				out = append(out, a.Unmap())
			}
		}
	}
	if len(out) == 0 {
		if a, err := netip.ParseAddr(clientIP(r)); err == nil {
			out = append(out, a.Unmap())
		}
	}
	return out
}

func (s *Server) report(ctx context.Context, hostID int64, ips []netip.Addr, source string) (changed bool, err error) {
	for _, ip := range ips {
		c, e := s.Engine.ReportIP(ctx, hostID, ip, source)
		if e != nil {
			return changed, e
		}
		changed = changed || c
	}
	return changed, nil
}

// handleDyndns2 implements the de-facto dyndns2 protocol used by routers and
// update clients: Basic auth with the token prefix as user and the secret as password.
func (s *Server) handleDyndns2(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	reply := func(code int, body string) { w.WriteHeader(code); w.Write([]byte(body + "\n")) }
	if s.pushLimited(r) {
		reply(http.StatusTooManyRequests, "abuse")
		return
	}
	user, pass, ok := r.BasicAuth()
	host, valid := db.Host{}, false
	if ok {
		host, valid = s.authHost(r.Context(), user, pass)
	}
	if !valid {
		s.pushIP.Fail(clientIP(r))
		w.Header().Set("WWW-Authenticate", `Basic realm="KronDNS"`)
		reply(http.StatusUnauthorized, "badauth")
		return
	}
	q := r.URL.Query()
	if hn := strings.ToLower(strings.TrimSpace(q.Get("hostname"))); hn != "" && !s.hostOwnsName(r.Context(), host, hn) {
		reply(http.StatusOK, "nohost")
		return
	}
	ips := parseIPs(r, q.Get("myip"), q.Get("myipv6"))
	changed, err := s.report(r.Context(), host.ID, ips, "dyndns2")
	if err != nil {
		if err == engine.ErrBadIP {
			reply(http.StatusOK, "notfqdn") // closest standard "bad request" code
			return
		}
		reply(http.StatusInternalServerError, "911")
		return
	}
	word := "nochg"
	if changed {
		word = "good"
	}
	reply(http.StatusOK, word+" "+ips[0].String())
}

func (s *Server) hostOwnsName(ctx context.Context, host db.Host, name string) bool {
	if strings.EqualFold(host.Name, name) {
		return true
	}
	recs, err := s.Q.ListRecordsForUser(ctx, host.UserID)
	if err != nil {
		return false
	}
	for _, r := range recs {
		if r.HostID == host.ID && r.Name == name {
			return true
		}
	}
	return false
}

// handleWebhook accepts the token as a path segment or a Bearer header
// (the header is preferable: URLs end up in proxy logs).
func (s *Server) handleWebhook(w http.ResponseWriter, r *http.Request) {
	if s.pushLimited(r) {
		apiError(w, http.StatusTooManyRequests, "too many attempts")
		return
	}
	token := r.PathValue("token")
	if token == "" {
		token = strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	}
	prefix, secret, _ := strings.Cut(token, ".")
	host, ok := s.authHost(r.Context(), prefix, secret)
	if !ok {
		s.pushIP.Fail(clientIP(r))
		apiError(w, http.StatusUnauthorized, "invalid token")
		return
	}
	q := r.URL.Query()
	ips := parseIPs(r, q.Get("ip"), q.Get("ipv4"), q.Get("ipv6"))
	changed, err := s.report(r.Context(), host.ID, ips, "webhook")
	if err == engine.ErrBadIP {
		fieldError(w, "ip", "that address cannot be published")
		return
	}
	if err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"changed": changed, "ip": ips[0].String()})
}
