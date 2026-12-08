package scheduler

import (
	"context"
	"encoding/json"
	"time"

	"github.com/peltonapp/krondns/internal/store/db"
)

// How often the public address is looked up is up to the person running the instance: from
// every 10 seconds (already a lot for the echo services, which are asked every time) up to
// once a year, or never ("manual"), when only Update now, the webhook and devices that
// report their address cause an update.
const (
	MinInterval = 10 * time.Second
	MaxInterval = 365 * 24 * time.Hour
)

// SettingKey is where the choice is stored: {"seconds": N}, 0 meaning manual.
const SettingKey = "detect_interval"

// ValidSeconds reports whether n is an interval that can be saved (0 is manual).
func ValidSeconds(n int) bool {
	return n == 0 || (n >= int(MinInterval/time.Second) && n <= int(MaxInterval/time.Second))
}

// LoadInterval is the saved period, def when none was saved, and 0 for manual.
func LoadInterval(ctx context.Context, q *db.Queries, def time.Duration) time.Duration {
	raw, err := q.GetSetting(ctx, SettingKey)
	if err != nil {
		return def
	}
	var v struct {
		Seconds *int `json:"seconds"`
	}
	if json.Unmarshal([]byte(raw), &v) != nil || v.Seconds == nil || !ValidSeconds(*v.Seconds) {
		return def
	}
	return time.Duration(*v.Seconds) * time.Second
}
