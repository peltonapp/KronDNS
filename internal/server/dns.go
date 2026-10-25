package server

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"net/http"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/TRC-Loop/krondns/internal/auth"
	"github.com/TRC-Loop/krondns/internal/engine"
	"github.com/TRC-Loop/krondns/internal/provider"
	"github.com/TRC-Loop/krondns/internal/store/db"
)

var hostnameRe = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)

func idParam(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id, err == nil
}

// ---- providers ------------------------------------------------------------

func (s *Server) handleProviderKinds(w http.ResponseWriter, _ *http.Request, _ db.User) {
	writeJSON(w, http.StatusOK, provider.Kinds())
}

type providerJSON struct {
	ID        int64  `json:"id"`
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	CreatedAt string `json:"createdAt"`
}

func (s *Server) handleListProviders(w http.ResponseWriter, r *http.Request, u db.User) {
	rows, err := s.Q.ListProviders(r.Context(), u.ID)
	if err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	out := make([]providerJSON, 0, len(rows))
	for _, p := range rows { // credentials are never returned
		out = append(out, providerJSON{p.ID, p.Kind, p.Name, p.CreatedAt})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleCreateProvider(w http.ResponseWriter, r *http.Request, u db.User) {
	var req struct {
		Kind        string            `json:"kind"`
		Name        string            `json:"name"`
		Credentials map[string]string `json:"credentials"`
	}
	if !decode(w, r, &req) {
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	kind, ok := provider.KindInfo(req.Kind)
	if !ok {
		fieldError(w, "kind", "unknown provider")
		return
	}
	if n := len([]rune(req.Name)); n < 1 || n > 64 {
		fieldError(w, "name", "1-64 characters")
		return
	}
	for _, f := range kind.Fields {
		if strings.TrimSpace(req.Credentials[f.Key]) == "" {
			fieldError(w, "credentials", f.Label+" is required")
			return
		}
	}
	creds, _ := json.Marshal(req.Credentials)
	// Prove the credentials work before storing them.
	up, err := s.NewProvider(req.Kind, creds)
	if err != nil {
		fieldError(w, "credentials", err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if err := up.Verify(ctx); err != nil {
		fieldError(w, "credentials", err.Error())
		return
	}
	sealed, err := s.Box.Seal(creds, "provider:"+req.Kind)
	if err != nil {
		apiError(w, http.StatusInternalServerError, "could not encrypt credentials")
		return
	}
	p, err := s.Q.CreateProvider(r.Context(), db.CreateProviderParams{
		UserID: u.ID, Kind: req.Kind, Name: req.Name, CredentialsEnc: sealed, KeyID: "1",
	})
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			fieldError(w, "name", "you already have a provider with that name")
			return
		}
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	writeJSON(w, http.StatusCreated, providerJSON{p.ID, p.Kind, p.Name, p.CreatedAt})
}

func (s *Server) handleDeleteProvider(w http.ResponseWriter, r *http.Request, u db.User) {
	id, ok := idParam(r)
	if !ok {
		writeError(w, r, http.StatusNotFound)
		return
	}
	if p, err := s.Q.GetProvider(r.Context(), id); err != nil || p.UserID != u.ID {
		apiError(w, http.StatusNotFound, "not found")
		return
	}
	if n, _ := s.Q.CountRecordsForProvider(r.Context(), id); n > 0 {
		apiError(w, http.StatusConflict, "this provider still has records; delete them first")
		return
	}
	s.Q.DeleteProvider(r.Context(), db.DeleteProviderParams{ID: id, UserID: u.ID})
	w.WriteHeader(http.StatusNoContent)
}

// ---- hosts ----------------------------------------------------------------

type hostJSON struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Mode      string `json:"mode"`
	IPv4      string `json:"ipv4,omitempty"`
	IPv6      string `json:"ipv6,omitempty"`
	UpdatedAt string `json:"updatedAt,omitempty"`
}

func toHostJSON(h db.Host) hostJSON {
	return hostJSON{h.ID, h.Name, h.Mode, h.Ipv4.String, h.Ipv6.String, h.UpdatedAt.String}
}

// ownHost loads a host and enforces ownership; a miss is a 404 either way so
// ids of other users' hosts are not revealed.
func (s *Server) ownHost(w http.ResponseWriter, r *http.Request, u db.User, id int64) (db.Host, bool) {
	h, err := s.Q.GetHost(r.Context(), id)
	if err != nil || h.UserID != u.ID {
		apiError(w, http.StatusNotFound, "not found")
		return db.Host{}, false
	}
	return h, true
}

func (s *Server) handleListHosts(w http.ResponseWriter, r *http.Request, u db.User) {
	rows, err := s.Q.ListHosts(r.Context(), u.ID)
	if err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	out := make([]hostJSON, 0, len(rows))
	for _, h := range rows {
		out = append(out, toHostJSON(h))
	}
	writeJSON(w, http.StatusOK, out)
}

// providerAdapter decrypts a stored credential and builds its adapter.
func (s *Server) providerAdapter(p db.Provider) (provider.Updater, error) {
	plain, err := s.Box.Open(p.CredentialsEnc, "provider:"+p.Kind)
	if err != nil {
		return nil, fmt.Errorf("cannot decrypt the stored credential (was KRONDNS_SECRET_KEY changed?)")
	}
	return s.NewProvider(p.Kind, plain)
}

type createHostRequest struct {
	// Simple form: just a name and who reports the address.
	Name string `json:"name"`
	Mode string `json:"mode"`
	// Domain form: also creates the records at a provider in one step.
	Domain     string   `json:"domain"`
	ProviderID int64    `json:"providerId"`
	Zone       string   `json:"zone"`
	Types      []string `json:"types"`
	TTL        int64    `json:"ttl"`
}

func (s *Server) handleCreateHost(w http.ResponseWriter, r *http.Request, u db.User) {
	var req createHostRequest
	if !decode(w, r, &req) {
		return
	}
	req.Mode = strings.TrimSpace(req.Mode)
	if req.Mode != "detect" && req.Mode != "push" {
		fieldError(w, "mode", "choose detect or push")
		return
	}
	if req.Domain == "" {
		req.Name = strings.TrimSpace(req.Name)
		if n := len([]rune(req.Name)); n < 1 || n > 64 {
			fieldError(w, "name", "1-64 characters")
			return
		}
		h, err := s.Q.CreateHost(r.Context(), db.CreateHostParams{UserID: u.ID, Name: req.Name, Mode: req.Mode})
		if err != nil {
			if uniqueViolation(err) {
				fieldError(w, "name", "you already have a host with that name")
				return
			}
			apiError(w, http.StatusInternalServerError, "database error")
			return
		}
		writeJSON(w, http.StatusCreated, toHostJSON(h))
		return
	}

	domain := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(req.Domain), "."))
	if !hostnameRe.MatchString(domain) {
		fieldError(w, "domain", "enter a full domain name, e.g. home.example.com")
		return
	}
	prov, err := s.Q.GetProvider(r.Context(), req.ProviderID)
	if err != nil || prov.UserID != u.ID {
		fieldError(w, "providerId", "choose one of your credentials")
		return
	}
	types := req.Types
	if len(types) == 0 {
		types = []string{"A"}
	}
	seen := map[string]bool{}
	for _, t := range types {
		if (t != "A" && t != "AAAA") || seen[t] {
			fieldError(w, "types", "choose IPv4 (A), IPv6 (AAAA) or both")
			return
		}
		seen[t] = true
	}
	if req.TTL == 0 {
		req.TTL = 120
	}
	if req.TTL < 60 || req.TTL > 86400 {
		fieldError(w, "ttl", "between 60 and 86400 seconds")
		return
	}

	zone := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(req.Zone), "."))
	if zone == "" {
		ad, err := s.providerAdapter(prov)
		if err != nil {
			fieldError(w, "providerId", err.Error())
			return
		}
		res, ok := ad.(provider.ZoneResolver)
		if !ok {
			fieldError(w, "zone", "this provider cannot find the zone automatically; enter it")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		if zone, err = res.ResolveZone(ctx, domain); err != nil {
			fieldError(w, "zone", err.Error()+". You can enter the zone yourself.")
			return
		}
	}
	if !hostnameRe.MatchString(zone) || (domain != zone && !strings.HasSuffix(domain, "."+zone)) {
		fieldError(w, "zone", "the domain must be the zone itself or a name inside it")
		return
	}

	tx, err := s.DB.BeginTx(r.Context(), nil)
	if err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	defer tx.Rollback()
	q := s.Q.WithTx(tx)
	host, err := q.CreateHost(r.Context(), db.CreateHostParams{UserID: u.ID, Name: domain, Mode: req.Mode})
	if err != nil {
		if uniqueViolation(err) {
			fieldError(w, "domain", "you already added this domain")
			return
		}
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	recs := make([]recordJSON, 0, len(types))
	for _, t := range types {
		rec, err := q.CreateRecord(r.Context(), db.CreateRecordParams{
			HostID: host.ID, ProviderID: prov.ID, Zone: zone, Name: domain, Type: t, Ttl: req.TTL,
		})
		if err != nil {
			if uniqueViolation(err) {
				fieldError(w, "domain", "this name is already managed with that credential")
				return
			}
			apiError(w, http.StatusInternalServerError, "database error")
			return
		}
		recs = append(recs, toRecordJSON(rec))
	}
	if err := tx.Commit(); err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"host": toHostJSON(host), "records": recs, "zone": zone})
}

func (s *Server) handleDeleteHost(w http.ResponseWriter, r *http.Request, u db.User) {
	id, ok := idParam(r)
	if !ok {
		writeError(w, r, http.StatusNotFound)
		return
	}
	if n, _ := s.Q.DeleteHost(r.Context(), db.DeleteHostParams{ID: id, UserID: u.ID}); n == 0 {
		apiError(w, http.StatusNotFound, "not found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- push tokens ----------------------------------------------------------

type tokenJSON struct {
	ID         int64  `json:"id"`
	Prefix     string `json:"prefix"`
	Label      string `json:"label"`
	LastUsedAt string `json:"lastUsedAt,omitempty"`
	Revoked    bool   `json:"revoked"`
}

func (s *Server) handleListTokens(w http.ResponseWriter, r *http.Request, u db.User) {
	hid, ok := idParam(r)
	if !ok {
		writeError(w, r, http.StatusNotFound)
		return
	}
	if _, ok := s.ownHost(w, r, u, hid); !ok {
		return
	}
	rows, _ := s.Q.ListHostTokens(r.Context(), hid)
	out := make([]tokenJSON, 0, len(rows))
	for _, t := range rows {
		out = append(out, tokenJSON{t.ID, t.Prefix, t.Label, t.LastUsedAt.String, t.RevokedAt.Valid})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleCreateToken(w http.ResponseWriter, r *http.Request, u db.User) {
	hid, ok := idParam(r)
	if !ok {
		writeError(w, r, http.StatusNotFound)
		return
	}
	if _, ok := s.ownHost(w, r, u, hid); !ok {
		return
	}
	var req struct{ Label string }
	if !decode(w, r, &req) {
		return
	}
	prefix, secret, hash := auth.NewHostToken()
	t, err := s.Q.CreateHostToken(r.Context(), db.CreateHostTokenParams{
		HostID: hid, Prefix: prefix, TokenHash: hash, Label: strings.TrimSpace(req.Label),
	})
	if err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	// The secret is only ever shown here.
	writeJSON(w, http.StatusCreated, map[string]any{"id": t.ID, "prefix": prefix, "token": prefix + "." + secret})
}

func (s *Server) handleRevokeToken(w http.ResponseWriter, r *http.Request, u db.User) {
	id, ok := idParam(r)
	if !ok {
		writeError(w, r, http.StatusNotFound)
		return
	}
	if n, _ := s.Q.RevokeHostToken(r.Context(), db.RevokeHostTokenParams{ID: id, UserID: u.ID}); n == 0 {
		apiError(w, http.StatusNotFound, "not found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- records --------------------------------------------------------------

type recordJSON struct {
	ID           int64  `json:"id"`
	HostID       int64  `json:"hostId"`
	ProviderID   int64  `json:"providerId"`
	Zone         string `json:"zone"`
	Name         string `json:"name"`
	Type         string `json:"type"`
	TTL          int64  `json:"ttl"`
	Enabled      bool   `json:"enabled"`
	AppliedValue string `json:"appliedValue,omitempty"`
	AppliedAt    string `json:"appliedAt,omitempty"`
	Status       string `json:"status"`
	LastError    string `json:"lastError,omitempty"`
}

func toRecordJSON(r db.Record) recordJSON {
	return recordJSON{r.ID, r.HostID, r.ProviderID, r.Zone, r.Name, r.Type, r.Ttl, r.Enabled == 1,
		r.AppliedValue.String, r.AppliedAt.String, r.Status, r.LastError.String}
}

func (s *Server) handleListRecords(w http.ResponseWriter, r *http.Request, u db.User) {
	rows, err := s.Q.ListRecordsForUser(r.Context(), u.ID)
	if err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	out := make([]recordJSON, 0, len(rows))
	for _, rec := range rows {
		out = append(out, toRecordJSON(rec))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleCreateRecord(w http.ResponseWriter, r *http.Request, u db.User) {
	var req struct {
		HostID     int64  `json:"hostId"`
		ProviderID int64  `json:"providerId"`
		Zone       string `json:"zone"`
		Name       string `json:"name"`
		Type       string `json:"type"`
		TTL        int64  `json:"ttl"`
	}
	if !decode(w, r, &req) {
		return
	}
	req.Zone = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(req.Zone), "."))
	req.Name = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(req.Name), "."))
	if req.TTL == 0 {
		req.TTL = 120
	}
	host, ok := s.ownHost(w, r, u, req.HostID)
	if !ok {
		return
	}
	if p, err := s.Q.GetProvider(r.Context(), req.ProviderID); err != nil || p.UserID != u.ID {
		fieldError(w, "providerId", "choose one of your providers")
		return
	}
	switch {
	case !hostnameRe.MatchString(req.Zone):
		fieldError(w, "zone", "enter the zone, e.g. example.com")
	case !hostnameRe.MatchString(req.Name) || (req.Name != req.Zone && !strings.HasSuffix(req.Name, "."+req.Zone)):
		fieldError(w, "name", "must be the zone or a name inside it, e.g. home."+req.Zone)
	case req.Type != "A" && req.Type != "AAAA":
		fieldError(w, "type", "choose A or AAAA")
	case req.TTL < 60 || req.TTL > 86400:
		fieldError(w, "ttl", "between 60 and 86400 seconds")
	default:
		rec, err := s.Q.CreateRecord(r.Context(), db.CreateRecordParams{
			HostID: host.ID, ProviderID: req.ProviderID, Zone: req.Zone, Name: req.Name, Type: req.Type, Ttl: req.TTL,
		})
		if err != nil {
			if strings.Contains(err.Error(), "UNIQUE") {
				fieldError(w, "name", "that record already exists for this provider")
				return
			}
			apiError(w, http.StatusInternalServerError, "database error")
			return
		}
		// If the host already has an address, publish it right away.
		cur := host.Ipv4.String
		if req.Type == "AAAA" {
			cur = host.Ipv6.String
		}
		if cur != "" {
			s.Engine.EnqueueRecord(r.Context(), rec, cur)
		}
		writeJSON(w, http.StatusCreated, toRecordJSON(rec))
	}
}

func (s *Server) handleDeleteRecord(w http.ResponseWriter, r *http.Request, u db.User) {
	id, ok := idParam(r)
	if !ok {
		writeError(w, r, http.StatusNotFound)
		return
	}
	if n, _ := s.Q.DeleteRecord(r.Context(), db.DeleteRecordParams{ID: id, UserID: u.ID}); n == 0 {
		apiError(w, http.StatusNotFound, "not found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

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
