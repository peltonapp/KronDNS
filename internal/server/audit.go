package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/TRC-Loop/krondns/internal/store/db"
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
