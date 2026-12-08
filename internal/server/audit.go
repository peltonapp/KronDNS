package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/peltonapp/krondns/internal/store/db"
)

// audit records who did what. It never fails the request it belongs to: if the entry cannot
// be written, that is logged and the action stands. Details must never hold secrets.
// A zero user is an unknown account (a failed sign-in); hostID 0 means "not about a host".
func (s *Server) audit(r *http.Request, u db.User, action, targetType, target string, hostID int64, detail map[string]any) {
	s.auditWith(r.Context(), clientIP(r), u, action, targetType, target, hostID, detail)
}

func (s *Server) auditWith(ctx context.Context, ip string, u db.User, action, targetType, target string, hostID int64, detail map[string]any) {
	if _, ok := ctx.Value(localUser{}).(db.User); ok {
		ip = "cli" // the command line calls the API in-process
	}
	raw := []byte("{}")
	if len(detail) > 0 {
		if b, err := json.Marshal(detail); err == nil {
			raw = b
		}
	}
	p := db.InsertAuditParams{
		Actor: u.Username, Action: action, TargetType: targetType, Target: target, Detail: string(raw), Ip: ip,
	}
	if u.ID != 0 {
		p.ActorID = sql.NullInt64{Int64: u.ID, Valid: true}
	}
	if hostID != 0 {
		p.HostID = sql.NullInt64{Int64: hostID, Valid: true}
	}
	// The request may be cancelled right after answering; the entry must still be written.
	if err := s.Q.InsertAudit(context.WithoutCancel(ctx), p); err != nil {
		slog.Error("audit log", "action", action, "err", err)
	}
}

// PruneAudit deletes entries older than keepDays (0 keeps everything) and says how many went.
func PruneAudit(ctx context.Context, q *db.Queries, keepDays int) (int64, error) {
	if keepDays <= 0 {
		return 0, nil
	}
	cut := time.Now().UTC().AddDate(0, 0, -keepDays).Format(timeFmt)
	return q.PruneAudit(ctx, cut)
}

// statusWriter remembers the status a handler answered with, and passes streaming through.
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}

func (w *statusWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// audited records an action when the handler it wraps succeeded. It is for actions whose
// entry is the same every time (a setting changed, a backup made); handlers whose entry
// names something specific call audit themselves.
func (s *Server) audited(action, targetType string, target func(*http.Request) string, h func(http.ResponseWriter, *http.Request, db.User)) func(http.ResponseWriter, *http.Request, db.User) {
	return func(w http.ResponseWriter, r *http.Request, u db.User) {
		sw := &statusWriter{ResponseWriter: w}
		h(sw, r, u)
		if sw.status == 0 {
			sw.status = http.StatusOK
		}
		if sw.status < 400 {
			s.audit(r, u, action, targetType, target(r), 0, nil)
		}
	}
}

func fixed(name string) func(*http.Request) string { return func(*http.Request) string { return name } }
func pathName(key string) func(*http.Request) string {
	return func(r *http.Request) string { return r.PathValue(key) }
}
