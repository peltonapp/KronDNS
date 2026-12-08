package server

import (
	"github.com/peltonapp/krondns/internal/store/db"
	"net/http"
	"strings"
)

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
	host, _, ok := s.needHost(w, r, u, req.HostID, roleOwner)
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
	case !recordNameRe.MatchString(req.Name) || (req.Name != req.Zone && !strings.HasSuffix(req.Name, "."+req.Zone)):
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
		s.audit(r, u, "record.create", "host", host.Name, host.ID, map[string]any{"name": rec.Name, "type": rec.Type})
		writeJSON(w, http.StatusCreated, toRecordJSON(rec))
	}
}

func (s *Server) handleDeleteRecord(w http.ResponseWriter, r *http.Request, u db.User) {
	id, ok := idParam(r)
	if !ok {
		writeError(w, r, http.StatusNotFound)
		return
	}
	rec, _ := s.Q.GetRecord(r.Context(), id)
	if n, _ := s.Q.DeleteRecord(r.Context(), db.DeleteRecordParams{ID: id, UserID: u.ID}); n == 0 {
		apiError(w, http.StatusNotFound, "not found")
		return
	}
	s.audit(r, u, "record.delete", "host", rec.Name, rec.HostID, map[string]any{"type": rec.Type})
	w.WriteHeader(http.StatusNoContent)
}
