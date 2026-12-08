package notify

import (
	"context"
	"database/sql"
	"errors"
	"github.com/peltonapp/krondns/internal/store/db"
)

// Prefs are one user's choices.
type Prefs struct {
	OnFailed   bool `json:"onFailed"`
	OnIPChange bool `json:"onIpChange"`
	OnFlap     bool `json:"onFlap"`
	FlapCount  int  `json:"flapCount"`
	FlapHours  int  `json:"flapHours"`
	Email      bool `json:"email"`
}

// Defaults apply to a user who never opened the settings. A failed update is the one thing
// worth hearing about by default; the rest is opt-in.
var Defaults = Prefs{OnFailed: true, FlapCount: 3, FlapHours: 24, Email: true}

// Valid reports whether the numbers are within what the database accepts.
func (p Prefs) Valid() error {
	if p.FlapCount < 2 || p.FlapCount > 100 {
		return errors.New("choose between 2 and 100 changes")
	}
	if p.FlapHours < 1 || p.FlapHours > 720 {
		return errors.New("choose a period between 1 and 720 hours")
	}
	return nil
}

func prefsFromRow(r db.NotificationPref) Prefs {
	return Prefs{r.OnFailed == 1, r.OnIpChange == 1, r.OnFlap == 1, int(r.FlapCount), int(r.FlapHours), r.Email == 1}
}

// Load returns a user's preferences, or the defaults.
func Load(ctx context.Context, q *db.Queries, userID int64) (Prefs, error) {
	row, err := q.GetNotificationPrefs(ctx, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return Defaults, nil
	}
	if err != nil {
		return Prefs{}, err
	}
	return prefsFromRow(row), nil
}

// Save stores a user's preferences.
func Save(ctx context.Context, q *db.Queries, userID int64, p Prefs) error {
	b := func(v bool) int64 {
		if v {
			return 1
		}
		return 0
	}
	return q.UpsertNotificationPrefs(ctx, db.UpsertNotificationPrefsParams{
		UserID: userID, OnFailed: b(p.OnFailed), OnIpChange: b(p.OnIPChange), OnFlap: b(p.OnFlap),
		FlapCount: int64(p.FlapCount), FlapHours: int64(p.FlapHours), Email: b(p.Email),
	})
}
