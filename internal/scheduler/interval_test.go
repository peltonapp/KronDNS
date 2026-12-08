package scheduler

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/peltonapp/krondns/internal/store"
	"github.com/peltonapp/krondns/internal/store/db"
)

func TestIntervalDefaultsSavedManualAndJunk(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	def := 60 * time.Second
	set := func(v string) {
		if err := st.Q.SetSetting(ctx, db.SetSettingParams{Key: SettingKey, Value: v}); err != nil {
			t.Fatal(err)
		}
	}
	if got := LoadInterval(ctx, st.Q, def); got != def {
		t.Fatalf("nothing saved = %v", got)
	}
	for v, want := range map[string]time.Duration{
		`{"seconds":10}`:       10 * time.Second,
		`{"seconds":900}`:      15 * time.Minute,
		`{"seconds":31536000}`: 365 * 24 * time.Hour,
		`{"seconds":0}`:        0,   // manual
		`{"seconds":5}`:        def, // too fast: ignored rather than hammering the echo services
		`{"seconds":99999999}`: def,
		`{"seconds":-3}`:       def,
		`{}`:                   def,
		`not json`:             def,
	} {
		set(v)
		if got := LoadInterval(ctx, st.Q, def); got != want {
			t.Errorf("%s -> %v, want %v", v, got, want)
		}
	}
	for n, ok := range map[int]bool{0: true, 9: false, 10: true, 31536000: true, 31536001: false, -1: false} {
		if ValidSeconds(n) != ok {
			t.Errorf("ValidSeconds(%d) = %v", n, !ok)
		}
	}
}
