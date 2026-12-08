package backup

import (
	"context"
	"log/slog"
	"time"
)

// NextRun is the next 03:00 local time after now.
func NextRun(now time.Time) time.Time {
	t := time.Date(now.Year(), now.Month(), now.Day(), 3, 0, 0, 0, now.Location())
	if !t.After(now) {
		t = time.Date(now.Year(), now.Month(), now.Day()+1, 3, 0, 0, 0, now.Location())
	}
	return t
}

// RunDaily makes an automatic backup at 03:00 local time while enabled() says so, then
// prunes down to keep() automatic backups. It returns when ctx ends.
func (m *Manager) RunDaily(ctx context.Context, enabled func(context.Context) (bool, int)) {
	for {
		wait := time.Until(NextRun(m.now()))
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		on, keep := enabled(ctx)
		if !on {
			continue
		}
		if _, err := m.Create(ctx, KindAuto); err != nil {
			slog.Error("automatic backup failed", "err", err)
			continue
		}
		if n, err := m.Prune(keep); err != nil {
			slog.Warn("pruning old backups failed", "err", err)
		} else if n > 0 {
			slog.Info("old backups removed", "count", n)
		}
	}
}
