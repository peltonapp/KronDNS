package server

import (
	"bytes"
	"compress/gzip"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/peltonapp/krondns/internal/auth"
	"github.com/peltonapp/krondns/internal/backup"
	"github.com/peltonapp/krondns/internal/engine"
	"github.com/peltonapp/krondns/internal/secrets"
	"github.com/peltonapp/krondns/internal/store"
)

type bkEnv struct {
	h     http.Handler
	admin *http.Cookie
	st    *store.Store
	gate  *auth.SetupGate
}

func newBackupEnv(t *testing.T, key string) *bkEnv {
	t.Helper()
	e := newRawBackupEnv(t, key)
	e.admin = setupAdmin(t, e.h, e.gate)
	return e
}

// newRawBackupEnv is a server that has not been set up yet.
func newRawBackupEnv(t *testing.T, key string) *bkEnv {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	k := make([]byte, 32)
	rand.Read(k)
	if key != "" {
		k = []byte(strings.Repeat(key, 32))[:32]
	}
	box, _ := secrets.NewBox(base64.StdEncoding.EncodeToString(k))
	mgr, err := backup.New(st, filepath.Join(t.TempDir(), "backups"), "1.0.0", box.Fingerprint())
	if err != nil {
		t.Fatal(err)
	}
	gate := auth.NewSetupGate()
	h := New(fstest.MapFS{"index.html": {Data: []byte("spa")}}, Deps{
		DB: st.DB, Q: st.Q, Box: box, Gate: gate, Engine: engine.New(st.DB, st.Q, box), Version: "1.0.0", Backups: mgr,
	})
	return &bkEnv{h: h, st: st, gate: gate}
}

func (e *bkEnv) list(t *testing.T) (items []backup.Info) {
	t.Helper()
	rec := do(t, e.h, "GET", "/api/backups", nil, e.admin)
	var out struct{ Items []backup.Info }
	json.Unmarshal(rec.Body.Bytes(), &out)
	if rec.Code != 200 {
		t.Fatalf("list = %d %s", rec.Code, rec.Body)
	}
	return out.Items
}

func TestBackupsAdminOnly(t *testing.T) {
	e := newBackupEnv(t, "")
	for _, c := range [][2]string{
		{"GET", "/api/backups"}, {"POST", "/api/backups"}, {"POST", "/api/backups/upload"},
		{"GET", "/api/backups/krondns-20261101-030000-auto.db.gz/download"},
		{"DELETE", "/api/backups/krondns-20261101-030000-auto.db.gz"},
		{"POST", "/api/backups/krondns-20261101-030000-auto.db.gz/restore"}, {"PUT", "/api/settings/backups"},
	} {
		if rec := do(t, e.h, c[0], c[1], map[string]any{}); rec.Code != 401 {
			t.Errorf("anonymous %s %s = %d", c[0], c[1], rec.Code)
		}
	}
}

func TestBackupCreateDownloadRestoreDelete(t *testing.T) {
	e := newBackupEnv(t, "")
	rec := do(t, e.h, "POST", "/api/backups", nil, e.admin)
	var info backup.Info
	json.Unmarshal(rec.Body.Bytes(), &info)
	if rec.Code != 201 || info.Kind != "manual" || info.Size == 0 {
		t.Fatalf("create = %d %s", rec.Code, rec.Body)
	}
	if got := e.list(t); len(got) != 1 || got[0].Name != info.Name {
		t.Fatalf("list = %+v", got)
	}

	dl := do(t, e.h, "GET", "/api/backups/"+info.Name+"/download", nil, e.admin)
	if dl.Code != 200 || dl.Header().Get("Content-Type") != "application/gzip" || !strings.Contains(dl.Header().Get("Content-Disposition"), info.Name) {
		t.Fatalf("download = %d %v", dl.Code, dl.Header())
	}
	zr, err := gzip.NewReader(bytes.NewReader(dl.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	head := make([]byte, 15)
	io.ReadFull(zr, head)
	if string(head) != "SQLite format 3" {
		t.Errorf("downloaded file is not a SQLite database: %q", head)
	}

	// Change something, then restore: the earlier state returns.
	if _, err := e.st.DB.Exec(`INSERT INTO settings (key, value) VALUES ('marker', '"after"')`); err != nil {
		t.Fatal(err)
	}
	rr := do(t, e.h, "POST", "/api/backups/"+info.Name+"/restore", nil, e.admin)
	if rr.Code != 200 || strings.Contains(rr.Body.String(), "warning") {
		t.Fatalf("restore = %d %s", rr.Code, rr.Body)
	}
	var n int
	e.st.DB.QueryRow(`SELECT COUNT(*) FROM settings WHERE key='marker'`).Scan(&n)
	if n != 0 {
		t.Error("restore did not bring back the earlier state")
	}
	kinds := map[string]int{}
	for _, b := range e.list(t) {
		kinds[b.Kind]++
	}
	if kinds["pre-restore"] != 1 {
		t.Errorf("no safety backup after a restore: %v", kinds)
	}

	if rec := do(t, e.h, "DELETE", "/api/backups/"+info.Name, nil, e.admin); rec.Code != 204 {
		t.Fatalf("delete = %d", rec.Code)
	}
	if rec := do(t, e.h, "DELETE", "/api/backups/"+info.Name, nil, e.admin); rec.Code != 404 {
		t.Errorf("second delete = %d", rec.Code)
	}
}

func TestBackupNamesCannotEscapeTheFolder(t *testing.T) {
	e := newBackupEnv(t, "")
	for _, name := range []string{"..%2f..%2fetc%2fpasswd", "krondns-x.db.gz", "%2e%2e", "krondns-20261101-030000-evil.db.gz"} {
		for _, c := range [][2]string{{"GET", "/download"}, {"POST", "/restore"}} {
			if rec := do(t, e.h, c[0], "/api/backups/"+name+c[1], nil, e.admin); rec.Code != 404 {
				t.Errorf("%s %s = %d, want 404", c[0], name+c[1], rec.Code)
			}
		}
		if rec := do(t, e.h, "DELETE", "/api/backups/"+name, nil, e.admin); rec.Code != 404 {
			t.Errorf("DELETE %s = %d", name, rec.Code)
		}
	}
}

func TestRestoreWarnsWhenTheMasterKeyDiffers(t *testing.T) {
	a := newBackupEnv(t, "a")
	rec := do(t, a.h, "POST", "/api/backups", nil, a.admin)
	var info backup.Info
	json.Unmarshal(rec.Body.Bytes(), &info)
	dl := do(t, a.h, "GET", "/api/backups/"+info.Name+"/download", nil, a.admin).Body.Bytes()

	b := newBackupEnv(t, "b")
	up := b.upload(t, "file", dl)
	if up.Code != 201 {
		t.Fatalf("upload = %d %s", up.Code, up.Body)
	}
	var saved backup.Info
	json.Unmarshal(up.Body.Bytes(), &saved)
	if saved.Kind != "uploaded" {
		t.Errorf("kind = %q", saved.Kind)
	}
	// An upload has no manifest, so nothing is known about its key.
	rr := do(t, b.h, "POST", "/api/backups/"+saved.Name+"/restore", nil, b.admin)
	if rr.Code != 200 {
		t.Fatalf("restore = %d %s", rr.Code, rr.Body)
	}

	// Moving the file together with its manifest (as a copy of the folder would) is flagged.
	c := newBackupEnv(t, "c")
	copyBackup(t, a, c, info.Name)
	listed := c.list(t)
	if len(listed) != 1 || listed[0].KeyMatch == nil || *listed[0].KeyMatch {
		t.Fatalf("key mismatch not flagged in the list: %+v", listed)
	}
	rr = do(t, c.h, "POST", "/api/backups/"+info.Name+"/restore", nil, c.admin)
	if rr.Code != 200 || !strings.Contains(rr.Body.String(), "KRONDNS_SECRET_KEY") {
		t.Errorf("restore with another key = %d %s", rr.Code, rr.Body)
	}
}

func copyBackup(t *testing.T, from, to *bkEnv, name string) {
	t.Helper()
	// Both environments keep their folder in a temp dir; find it through the API.
	var f, g struct{ Dir string }
	json.Unmarshal(do(t, from.h, "GET", "/api/backups", nil, from.admin).Body.Bytes(), &f)
	json.Unmarshal(do(t, to.h, "GET", "/api/backups", nil, to.admin).Body.Bytes(), &g)
	for _, suffix := range []string{"", ".json"} {
		b, err := readFile(filepath.Join(f.Dir, name+suffix))
		if err != nil {
			t.Fatal(err)
		}
		if err := writeFile(filepath.Join(g.Dir, name+suffix), b); err != nil {
			t.Fatal(err)
		}
	}
}

func (e *bkEnv) upload(t *testing.T, field string, data []byte) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile(field, "backup.db.gz")
	fw.Write(data)
	mw.Close()
	req := httptest.NewRequest("POST", "/api/backups/upload", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.AddCookie(e.admin)
	req.RemoteAddr = "192.0.2.1:1234"
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return rec
}

func TestUploadRejectsNonBackups(t *testing.T) {
	e := newBackupEnv(t, "")
	if rec := e.upload(t, "file", []byte("hello")); rec.Code != 422 {
		t.Errorf("text upload = %d", rec.Code)
	}
	if rec := e.upload(t, "other", []byte("hello")); rec.Code != 400 {
		t.Errorf("wrong field = %d", rec.Code)
	}
	if rec := do(t, e.h, "POST", "/api/backups/upload", map[string]string{"a": "b"}, e.admin); rec.Code != 400 {
		t.Errorf("JSON body = %d", rec.Code)
	}
	if got := e.list(t); len(got) != 0 {
		t.Errorf("a rejected upload left a backup behind: %+v", got)
	}
}

func TestBackupSettings(t *testing.T) {
	e := newBackupEnv(t, "")
	var got struct {
		Enabled bool
		Keep    int
		NextRun string
	}
	json.Unmarshal(do(t, e.h, "GET", "/api/backups", nil, e.admin).Body.Bytes(), &got)
	if got.Enabled || got.Keep != DefaultBackupKeep || got.NextRun != "" {
		t.Errorf("defaults = %+v", got)
	}
	for _, bad := range []int{0, -1, 366} {
		if rec := do(t, e.h, "PUT", "/api/settings/backups", map[string]any{"enabled": true, "keep": bad}, e.admin); rec.Code != 422 {
			t.Errorf("keep %d = %d", bad, rec.Code)
		}
	}
	if rec := do(t, e.h, "PUT", "/api/settings/backups", map[string]any{"enabled": true, "keep": 30}, e.admin); rec.Code != 200 {
		t.Fatalf("put = %d %s", rec.Code, rec.Body)
	}
	json.Unmarshal(do(t, e.h, "GET", "/api/backups", nil, e.admin).Body.Bytes(), &got)
	if !got.Enabled || got.Keep != 30 || got.NextRun == "" {
		t.Errorf("after put = %+v", got)
	}
}

func TestSetupCanOptIntoBackups(t *testing.T) {
	for _, on := range []bool{true, false} {
		e := newRawBackupEnv(t, "")
		body := validSetup()
		body["backups"] = on
		rec := do(t, e.h, "POST", "/api/setup/verify", map[string]string{"code": e.gate.Code()})
		done := do(t, e.h, "POST", "/api/setup/complete", body, cookie(rec, setupCookie))
		if done.Code != 201 {
			t.Fatalf("setup = %d %s", done.Code, done.Body)
		}
		e.admin = cookie(done, sessionCookie)
		var got struct {
			Enabled bool
			Keep    int
		}
		json.Unmarshal(do(t, e.h, "GET", "/api/backups", nil, e.admin).Body.Bytes(), &got)
		if got.Enabled != on || got.Keep != DefaultBackupKeep {
			t.Errorf("wizard backups=%v -> %+v", on, got)
		}
	}
}

func readFile(p string) ([]byte, error)  { return os.ReadFile(p) }
func writeFile(p string, b []byte) error { return os.WriteFile(p, b, 0o600) }
