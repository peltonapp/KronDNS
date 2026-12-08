package notify

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/peltonapp/krondns/internal/store/db"
)

const stateFormat = "2006-01-02T15:04:05.000Z"

func stamp(t time.Time) string { return t.UTC().Format(stateFormat) }

// SenderFor opens a stored channel and builds its Sender. Administrators may use
// addresses on the local network (a self-hosted ntfy), other users may not.
func (n *Notifier) SenderFor(ch db.NotificationChannel, owner db.User) (Sender, error) {
	kind, ok := KindByID(ch.Kind)
	if !ok {
		return nil, fmt.Errorf("unknown channel kind %q", ch.Kind)
	}
	plain, err := n.Box.Open(ch.ConfigEnc, "notify:"+ch.Kind)
	if err != nil {
		return nil, fmt.Errorf("the settings cannot be read (was the secret key changed?)")
	}
	cfg := map[string]string{}
	if err := json.Unmarshal(plain, &cfg); err != nil {
		return nil, err
	}
	return kind.Build(cfg, owner.Role == "admin")
}

// deliverPush sends the message through each of the user's push channels. One that fails
// is logged and does not stop the others.
func (n *Notifier) deliverPush(ctx context.Context, u db.User, msg Message) {
	if n.Box == nil {
		return
	}
	rows, err := n.Q.ListChannels(ctx, u.ID)
	if err != nil {
		slog.Warn("alerts: list channels", "user", u.ID, "err", err)
		return
	}
	for _, row := range rows {
		s, err := n.SenderFor(row, u)
		if err == nil {
			cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
			err = s.Send(cctx, msg)
			cancel()
		}
		if err != nil {
			slog.Warn("alerts: delivery failed", "channel", row.Kind, "name", row.Name, "user", u.ID, "err", err)
		}
	}
}

// Restore reads back which failures and flapping were already alerted about, so a restart
// does not repeat an alert that went out a short while ago. Older entries are dropped.
func (n *Notifier) Restore(ctx context.Context) {
	horizon := n.now().Add(-720 * time.Hour) // the longest flapping window
	n.Q.PruneAlertState(ctx, stamp(horizon))
	rows, err := n.Q.ListAlertState(ctx, stamp(horizon))
	if err != nil {
		slog.Warn("alerts: restore state", "err", err)
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, r := range rows {
		t, err := time.Parse(stateFormat, r.SeenAt)
		if err != nil {
			continue
		}
		switch {
		case strings.HasPrefix(r.Key, "fail|"):
			n.failedSeen[strings.TrimPrefix(r.Key, "fail|")] = t
		case strings.HasPrefix(r.Key, "flap|"):
			n.flapSeen[strings.TrimPrefix(r.Key, "flap|")] = t
		}
	}
}
