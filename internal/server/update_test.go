package server

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"

	"github.com/peltonapp/krondns/internal/auth"
	"github.com/peltonapp/krondns/internal/backup"
	"github.com/peltonapp/krondns/internal/engine"
	"github.com/peltonapp/krondns/internal/secrets"
	"github.com/peltonapp/krondns/internal/store"
	"github.com/peltonapp/krondns/internal/updates"
)

type updEnv struct {
	h       http.Handler
	admin   *http.Cookie
	updater *atomic.Int32 // requests the fake updater received
	gotAuth *atomic.Value
	gotTag  *atomic.Value
}

// newUpdEnv runs a server at version `current` with a fake GitHub that reports `latest`
// and, when withUpdater is set, a fake updater sidecar that streams `stream`.
func newUpdEnv(t *testing.T, current, latest string, withUpdater bool, stream string, mod ...func(*Deps)) *updEnv {
	t.Helper()
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"tag_name":"` + latest + `","html_url":"https://github.com/peltonapp/KronDNS/releases/tag/` + latest + `","body":"notes"}`))
	}))
	t.Cleanup(gh.Close)

	e := &updEnv{updater: &atomic.Int32{}, gotAuth: &atomic.Value{}, gotTag: &atomic.Value{}}
	var cfg UpdaterConfig
	if withUpdater {
		up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			e.updater.Add(1)
			e.gotAuth.Store(r.Header.Get("Authorization"))
			var req struct{ Tag string }
			json.NewDecoder(r.Body).Decode(&req)
			e.gotTag.Store(req.Tag)
			w.Header().Set("Content-Type", "application/x-ndjson")
			w.Write([]byte(stream))
		}))
		t.Cleanup(up.Close)
		cfg = UpdaterConfig{URL: up.URL, Secret: strings.Repeat("s", 32)}
	}

	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	k := make([]byte, 32)
	rand.Read(k)
	box, _ := secrets.NewBox(base64.StdEncoding.EncodeToString(k))
	gate := auth.NewSetupGate()
	deps := Deps{
		DB: st.DB, Q: st.Q, Box: box, Gate: gate, Engine: engine.New(st.DB, st.Q, box),
		Version: current, Updates: updates.New(gh.URL, current), Updater: cfg,
	}
	for _, m := range mod {
		m(&deps)
	}
	e.h = New(fstest.MapFS{"index.html": {Data: []byte("spa")}}, deps)
	e.admin = setupAdmin(t, e.h, gate)
	return e
}

func (e *updEnv) status(t *testing.T) updateStatus {
	t.Helper()
	rec := do(t, e.h, "GET", "/api/update", nil, e.admin)
	var s updateStatus
	json.Unmarshal(rec.Body.Bytes(), &s)
	if rec.Code != 200 {
		t.Fatalf("status = %d %s", rec.Code, rec.Body)
	}
	return s
}

func TestUpdateCheckFindsNewerRelease(t *testing.T) {
	e := newUpdEnv(t, "1.0.0", "v1.1.0", false, "")
	if s := e.status(t); s.Latest != nil || s.UpdateAvailable || s.CheckedAt != nil || s.CanUpdate || s.Dev {
		t.Fatalf("before any check: %+v", s)
	}
	rec := do(t, e.h, "POST", "/api/update/check", nil, e.admin)
	var s updateStatus
	json.Unmarshal(rec.Body.Bytes(), &s)
	if rec.Code != 200 || !s.UpdateAvailable || s.Latest == nil || s.Latest.Tag != "v1.1.0" || s.CheckedAt == nil || s.Error != "" {
		t.Fatalf("check = %d %+v", rec.Code, s)
	}
	if s2 := e.status(t); !s2.UpdateAvailable {
		t.Errorf("status forgot the result: %+v", s2)
	}
	// A second check right away is refused rather than hammering GitHub.
	if rec := do(t, e.h, "POST", "/api/update/check", nil, e.admin); rec.Code != 429 {
		t.Errorf("second check = %d", rec.Code)
	}
}

func TestUpdateStatusStates(t *testing.T) {
	for name, c := range map[string]struct {
		current, latest string
		avail, dev      bool
	}{
		"up to date":      {"1.1.0", "v1.1.0", false, false},
		"ahead":           {"1.2.0", "v1.1.0", false, false},
		"dev build":       {"0.0.0-indev", "v1.0.0", false, true},
		"after a tag":     {"1.0.0-3-gabc1234", "v1.0.0", false, true},
		"pre-release now": {"1.1.0-rc.1", "v1.1.0", true, false},
	} {
		e := newUpdEnv(t, c.current, c.latest, false, "")
		do(t, e.h, "POST", "/api/update/check", nil, e.admin)
		if s := e.status(t); s.UpdateAvailable != c.avail || s.Dev != c.dev {
			t.Errorf("%s: %+v", name, s)
		}
	}
}

func TestUpdateEndpointsAdminOnly(t *testing.T) {
	e := newUpdEnv(t, "1.0.0", "v1.1.0", true, "")
	for _, c := range [][2]string{{"GET", "/api/update"}, {"POST", "/api/update/check"}, {"POST", "/api/update/apply"}, {"PUT", "/api/settings/updates"}} {
		if rec := do(t, e.h, c[0], c[1], map[string]string{}); rec.Code != 401 {
			t.Errorf("anonymous %s %s = %d", c[0], c[1], rec.Code)
		}
	}
}

func TestAutoCheckSetting(t *testing.T) {
	e := newUpdEnv(t, "1.0.0", "v1.1.0", false, "")
	if e.status(t).AutoCheck {
		t.Fatal("auto check should start off (the wizard test setup opted out)")
	}
	if rec := do(t, e.h, "PUT", "/api/settings/updates", map[string]bool{"check": true}, e.admin); rec.Code != 200 {
		t.Fatalf("put = %d", rec.Code)
	}
	if !e.status(t).AutoCheck {
		t.Error("setting not saved")
	}
	// Saving the instance form must not flip it back.
	var inst instanceSettings
	json.Unmarshal(do(t, e.h, "GET", "/api/settings/instance", nil, e.admin).Body.Bytes(), &inst)
	inst.UpdateCheck = false
	if rec := do(t, e.h, "PUT", "/api/settings/instance", inst, e.admin); rec.Code != 200 {
		t.Fatalf("instance put = %d", rec.Code)
	}
	if !e.status(t).AutoCheck {
		t.Error("the instance form overwrote the update check setting")
	}
	if rec := do(t, e.h, "PUT", "/api/settings/updates", map[string]any{"check": true, "extra": 1}, e.admin); rec.Code != 400 {
		t.Errorf("unknown field accepted: %d", rec.Code)
	}
}

func TestApplyRelaysProgressAndOnlyInstallsTheCheckedRelease(t *testing.T) {
	stream := `{"stage":"pull","percent":42}` + "\n" + `{"stage":"recreate"}` + "\n" + `{"stage":"done"}` + "\n"
	e := newUpdEnv(t, "1.0.0", "v1.1.0", true, stream)

	// Nothing has been checked yet: no tag may be installed.
	if rec := do(t, e.h, "POST", "/api/update/apply", map[string]string{"tag": "v1.1.0"}, e.admin); rec.Code != 409 {
		t.Fatalf("apply before check = %d", rec.Code)
	}
	do(t, e.h, "POST", "/api/update/check", nil, e.admin)
	for _, tag := range []string{"latest", "v9.9.9", "v1.0.0", "../../etc", ""} {
		if rec := do(t, e.h, "POST", "/api/update/apply", map[string]string{"tag": tag}, e.admin); rec.Code != 409 {
			t.Errorf("tag %q = %d, want 409", tag, rec.Code)
		}
	}
	if e.updater.Load() != 0 {
		t.Fatal("a refused tag reached the updater")
	}

	rec := do(t, e.h, "POST", "/api/update/apply", map[string]string{"tag": "v1.1.0"}, e.admin)
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "application/x-ndjson" || rec.Body.String() != stream {
		t.Fatalf("apply = %d %q", rec.Code, rec.Body)
	}
	if e.gotTag.Load() != "v1.1.0" || e.gotAuth.Load() != "Bearer "+strings.Repeat("s", 32) {
		t.Errorf("updater got tag %v auth %v", e.gotTag.Load(), e.gotAuth.Load())
	}
}

func TestApplyWithoutUpdaterAndWithBrokenUpdater(t *testing.T) {
	e := newUpdEnv(t, "1.0.0", "v1.1.0", false, "")
	do(t, e.h, "POST", "/api/update/check", nil, e.admin)
	rec := do(t, e.h, "POST", "/api/update/apply", map[string]string{"tag": "v1.1.0"}, e.admin)
	if rec.Code != 409 || !strings.Contains(rec.Body.String(), "not set up") {
		t.Errorf("no updater: %d %s", rec.Code, rec.Body)
	}
	if !e.status(t).UpdateAvailable || e.status(t).CanUpdate {
		t.Errorf("status without updater: %+v", e.status(t))
	}

	// An updater URL that nobody listens on is a clear 502, not a hang.
	e2 := newUpdEnv(t, "1.0.0", "v1.1.0", true, "", func(d *Deps) { d.Updater.URL = "http://127.0.0.1:1" })
	do(t, e2.h, "POST", "/api/update/check", nil, e2.admin)
	rec = do(t, e2.h, "POST", "/api/update/apply", map[string]string{"tag": "v1.1.0"}, e2.admin)
	if !strings.Contains(rec.Body.String(), `"stage":"error"`) || !strings.Contains(rec.Body.String(), "could not be reached") {
		t.Errorf("unreachable updater = %d %s", rec.Code, rec.Body)
	}
}

func TestThemeIsPerUserAndValidated(t *testing.T) {
	h, gate := newTestServer(t)
	sess := setupAdmin(t, h, gate)
	var me userJSON
	json.Unmarshal(do(t, h, "GET", "/api/auth/me", nil, sess).Body.Bytes(), &me)
	if me.Theme != "auto" {
		t.Fatalf("default theme = %q, want auto", me.Theme)
	}
	for _, bad := range []string{"", "default", "DARK", "blue", "dark; drop"} {
		if rec := do(t, h, "PUT", "/api/profile/theme", map[string]string{"theme": bad}, sess); rec.Code != 422 {
			t.Errorf("theme %q = %d, want 422", bad, rec.Code)
		}
	}
	if rec := do(t, h, "PUT", "/api/profile/theme", map[string]string{"theme": "dark"}, sess); rec.Code != 200 {
		t.Fatalf("set dark = %d %s", rec.Code, rec.Body)
	}
	json.Unmarshal(do(t, h, "GET", "/api/auth/me", nil, sess).Body.Bytes(), &me)
	if me.Theme != "dark" {
		t.Errorf("theme after save = %q", me.Theme)
	}
	if rec := do(t, h, "PUT", "/api/profile/theme", map[string]string{"theme": "light"}); rec.Code != 401 {
		t.Errorf("anonymous = %d", rec.Code)
	}
}

func TestApplyBacksUpFirst(t *testing.T) {
	stream := `{"stage":"pull","percent":100}` + "\n" + `{"stage":"done"}` + "\n"
	var mgr *backup.Manager
	e := newUpdEnv(t, "1.0.0", "v1.1.0", true, stream, func(d *Deps) {
		m, err := backup.New(&store.Store{DB: d.DB, Q: d.Q}, filepath.Join(t.TempDir(), "b"), "1.0.0", d.Box.Fingerprint())
		if err != nil {
			t.Fatal(err)
		}
		mgr, d.Backups = m, m
	})
	do(t, e.h, "POST", "/api/update/check", nil, e.admin)
	rec := do(t, e.h, "POST", "/api/update/apply", map[string]string{"tag": "v1.1.0"}, e.admin)
	want := `{"message":"","stage":"backup"}` + "\n" + `{"message":"","stage":"backup-done"}` + "\n" + stream
	if rec.Code != 200 || rec.Body.String() != want {
		t.Fatalf("apply = %d %q", rec.Code, rec.Body)
	}
	list, _ := mgr.List()
	if len(list) != 1 || list[0].Kind != backup.KindPreUpdate {
		t.Errorf("backups after update = %+v", list)
	}

	// If the backup cannot be made, the update does not start.
	e2 := newUpdEnv(t, "1.0.0", "v1.1.0", true, stream, func(d *Deps) {
		dir := filepath.Join(t.TempDir(), "b")
		m, _ := backup.New(&store.Store{DB: d.DB, Q: d.Q}, dir, "1.0.0", "")
		os.RemoveAll(dir)
		os.WriteFile(dir, []byte("a file where the folder should be"), 0o600)
		d.Backups = m
	})
	do(t, e2.h, "POST", "/api/update/check", nil, e2.admin)
	rec = do(t, e2.h, "POST", "/api/update/apply", map[string]string{"tag": "v1.1.0"}, e2.admin)
	if !strings.Contains(rec.Body.String(), `"stage":"error"`) || e2.updater.Load() != 0 {
		t.Errorf("failed backup: updater calls %d, body %s", e2.updater.Load(), rec.Body)
	}
}
