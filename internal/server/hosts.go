package server

import (
	"context"
	"fmt"
	"github.com/peltonapp/krondns/internal/provider"
	"github.com/peltonapp/krondns/internal/store/db"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var hostnameRe = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)

// recordNameRe is a name a record can have: a host name, optionally with a wildcard label in front
// (*.example.com answers for every name under example.com that has no record of its own).
var recordNameRe = regexp.MustCompile(`^(\*\.)?([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)

func idParam(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id, err == nil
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
		s.audit(r, u, "host.create", "host", h.Name, h.ID, map[string]any{"mode": h.Mode})
		writeJSON(w, http.StatusCreated, toHostJSON(h))
		return
	}

	domain := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(req.Domain), "."))
	if !recordNameRe.MatchString(domain) {
		fieldError(w, "domain", "enter a full domain name, e.g. home.example.com, or *.example.com for every subdomain")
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
		if zone, err = res.ResolveZone(ctx, strings.TrimPrefix(domain, "*.")); err != nil { // a wildcard lives in its parent's zone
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
	s.audit(r, u, "host.create", "host", host.Name, host.ID, map[string]any{"mode": host.Mode, "types": types, "zone": zone, "provider": prov.Name})
	writeJSON(w, http.StatusCreated, map[string]any{"host": toHostJSON(host), "records": recs, "zone": zone})
}

func (s *Server) handleDeleteHost(w http.ResponseWriter, r *http.Request, u db.User) {
	id, ok := idParam(r)
	if !ok {
		writeError(w, r, http.StatusNotFound)
		return
	}
	h, _, ok := s.needHost(w, r, u, id, roleOwner)
	if !ok {
		return
	}
	if n, _ := s.Q.DeleteHost(r.Context(), db.DeleteHostParams{ID: h.ID, UserID: h.UserID}); n == 0 {
		apiError(w, http.StatusNotFound, "not found")
		return
	}
	s.audit(r, u, "host.delete", "host", h.Name, h.ID, nil)
	w.WriteHeader(http.StatusNoContent)
}
