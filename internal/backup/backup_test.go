package backup

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/TRC-Loop/krondns/internal/store"
)

var ctx = context.Background()

func newStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "k.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func newManager(t *testing.T, st *store.Store, key string) *Manager {
	t.Helper()
	m, err := New(st, filepath.Join(t.TempDir(), "backups"), "1.2.3", key)
	if err != nil {
		t.Fatal(err)
	}
	clock := time.Date(2026, 11, 1, 3, 0, 0, 0, time.UTC)
	m.now = func() time.Time { clock = clock.Add(time.Minute); return clock }
	return m
}

func exec(t *testing.T, st *store.Store, q string, args ...any) {
	t.Helper()
	if _, err := st.DB.Exec(q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

func count(t *testing.T, st *store.Store, table string) (n int) {
	t.Helper()
	if err := st.DB.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return
}

func addUser(t *testing.T, st *store.Store, name string) {
	exec(t, st, `INSERT INTO users (username, display_name, password_hash) VALUES (?, ?, 'x')`, name, name)
}

func TestNames(t *testing.T) {
	for n, want := range map[string]bool{
		"krondns-20261101-030000-auto.db.gz":        true,
		"krondns-20261101-030000-manual.db.gz":      true,
		"krondns-20261101-030000-pre-restore.db.gz": true,
		"../krondns-20261101-030000-auto.db.gz":     false,
		"krondns-20261101-030000-auto.db.gz/..":     false,
		"/etc/passwd":                               false,
		"krondns-20261101-030000-evil.db.gz":        false,
		"krondns-20261101-030000-auto.db":           false,
		"krondns-20261101-030000-auto.db.gz.json":   false,
		"":   false,
		"..": false,
	} {
		if ValidName(n) != want {
			t.Errorf("ValidName(%q) = %v, want %v", n, !want, want)
		}
	}
}

func TestCreateAndList(t *testing.T) {
	st := newStore(t)
	m := newManager(t, st, "abcd")
	addUser(t, st, "arne")
	a, err := m.Create(ctx, KindAuto)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := m.Create(ctx, KindManual)
	if a.Kind != KindAuto || b.Kind != KindManual || a.Size == 0 || a.Version != "1.2.3" || len(a.SHA256) != 64 {
		t.Errorf("infos: %+v %+v", a, b)
	}
	if a.KeyMatch == nil || !*a.KeyMatch {
		t.Errorf("key match = %v", a.KeyMatch)
	}
	list, err := m.List()
	if err != nil || len(list) != 2 || list[0].Name != b.Name {
		t.Fatalf("list = %+v, %v (newest first expected)", list, err)
	}
	if fi, _ := os.Stat(m.path(a.Name)); fi.Mode().Perm() != 0o600 {
		t.Errorf("backup file mode = %v", fi.Mode().Perm())
	}
	if _, err := m.Create(ctx, "bogus"); err == nil {
		t.Error("unknown kind accepted")
	}
	entries, _ := os.ReadDir(m.Dir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") || strings.HasSuffix(e.Name(), ".part") {
			t.Errorf("temp file left behind: %s", e.Name())
		}
	}
}

func TestRestoreRoundTrip(t *testing.T) {
	st := newStore(t)
	m := newManager(t, st, "k")
	addUser(t, st, "arne")
	addUser(t, st, "sam")
	exec(t, st, `INSERT INTO settings (key, value) VALUES ('instance', '{"name":"Home"}')`)
	bk, err := m.Create(ctx, KindManual)
	if err != nil {
		t.Fatal(err)
	}

	// Life goes on: a user is deleted, one is added, a setting changes.
	exec(t, st, `DELETE FROM users WHERE username = 'sam'`)
	addUser(t, st, "later")
	exec(t, st, `UPDATE settings SET value = '{"name":"Changed"}' WHERE key = 'instance'`)

	if _, err := m.Restore(ctx, bk.Name); err != nil {
		t.Fatal(err)
	}
	var names []string
	rows, _ := st.DB.Query(`SELECT username FROM users ORDER BY id`)
	for rows.Next() {
		var n string
		rows.Scan(&n)
		names = append(names, n)
	}
	rows.Close()
	if strings.Join(names, ",") != "arne,sam" {
		t.Errorf("users after restore = %v", names)
	}
	var v string
	st.DB.QueryRow(`SELECT value FROM settings WHERE key='instance'`).Scan(&v)
	if v != `{"name":"Home"}` {
		t.Errorf("setting = %s", v)
	}
	// Ids continue after the backup's highest, not after the discarded 'later' user.
	exec(t, st, `INSERT INTO users (username, display_name, password_hash) VALUES ('next', 'n', 'x')`)
	var id int
	st.DB.QueryRow(`SELECT id FROM users WHERE username='next'`).Scan(&id)
	if id != 3 {
		t.Errorf("next id = %d, want 3", id)
	}

	// The safety backup holds the state from just before the restore.
	var pre *Info
	list, _ := m.List()
	for i := range list {
		if list[i].Kind == KindPreRestore {
			pre = &list[i]
		}
	}
	if pre == nil {
		t.Fatal("no pre-restore backup")
	}
	if _, err := m.Restore(ctx, pre.Name); err != nil {
		t.Fatal(err)
	}
	var later int
	st.DB.QueryRow(`SELECT COUNT(*) FROM users WHERE username='later'`).Scan(&later)
	if later != 1 {
		t.Error("the restore could not be undone through its safety backup")
	}
}

func TestRestoreFromOlderSchema(t *testing.T) {
	old := newStore(t)
	exec(t, old, `ALTER TABLE users DROP COLUMN theme`)
	exec(t, old, `DELETE FROM schema_migrations WHERE version = '0006_user_theme'`)
	addUser(t, old, "veteran")
	om := newManager(t, old, "k")
	bk, err := om.Create(ctx, KindManual)
	if err != nil {
		t.Fatal(err)
	}

	cur := newStore(t)
	cm := newManager(t, cur, "k")
	addUser(t, cur, "newcomer")
	if err := os.Rename(om.path(bk.Name), cm.path(bk.Name)); err != nil {
		t.Fatal(err)
	}
	os.Remove(om.path(bk.Name) + ".json")
	// Without a manifest the file is still accepted if it is a sound KronDNS database.
	if _, err := cm.Restore(ctx, bk.Name); err != nil {
		t.Fatalf("restore of an older schema: %v", err)
	}
	var theme string
	if err := cur.DB.QueryRow(`SELECT theme FROM users WHERE username='veteran'`).Scan(&theme); err != nil || theme != "auto" {
		t.Errorf("theme = %q, %v (the new column should take its default)", theme, err)
	}
	if count(t, cur, "users") != 1 {
		t.Errorf("users = %d, want only the backup's user", count(t, cur, "users"))
	}
}

func TestRestoreRefusesBadBackups(t *testing.T) {
	st := newStore(t)
	m := newManager(t, st, "k")
	addUser(t, st, "arne")
	bk, _ := m.Create(ctx, KindManual)

	tamper := func(name string, f func(path string)) string {
		cp := "krondns-20270101-000000-manual.db.gz"
		b, _ := os.ReadFile(m.path(bk.Name))
		os.WriteFile(m.path(cp), b, 0o600)
		os.Remove(m.path(cp) + ".json")
		f(m.path(cp))
		return cp
	}
	gz := func(data []byte) []byte {
		var buf bytes.Buffer
		w := gzip.NewWriter(&buf)
		w.Write(data)
		w.Close()
		return buf.Bytes()
	}
	cases := map[string]func(string){
		"not gzip": func(p string) { os.WriteFile(p, []byte("hello"), 0o600) },
		"not sqlite": func(p string) {
			os.WriteFile(p, gz([]byte("this is not a database, just text padded to look big enough")), 0o600)
		},
		"truncated": func(p string) { b, _ := os.ReadFile(p); os.WriteFile(p, b[:len(b)/2], 0o600) },
	}
	for name, f := range cases {
		cp := tamper(name, f)
		if _, err := m.Restore(ctx, cp); err == nil {
			t.Errorf("%s: restore succeeded", name)
		}
		os.Remove(m.path(cp))
	}
	if count(t, st, "users") != 1 {
		t.Fatal("a refused restore changed the database")
	}

	// Checksum mismatch against the manifest.
	b, _ := os.ReadFile(m.path(bk.Name))
	b[len(b)-12] ^= 0xff
	os.WriteFile(m.path(bk.Name), b, 0o600)
	if _, err := m.Restore(ctx, bk.Name); err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Errorf("flipped byte: %v", err)
	}

	// A backup that lists a migration this build has never heard of.
	bk2, _ := m.Create(ctx, KindManual)
	var mf manifest
	raw, _ := os.ReadFile(m.path(bk2.Name) + ".json")
	json.Unmarshal(raw, &mf)
	mf.Migrations = append(mf.Migrations, "9999_from_the_future")
	raw, _ = json.Marshal(mf)
	os.WriteFile(m.path(bk2.Name)+".json", raw, 0o600)
	info, _ := m.info(bk2.Name)
	if info.Problem == "" {
		t.Error("newer backup not flagged in the list")
	}
	if _, err := m.Restore(ctx, bk2.Name); err == nil || !strings.Contains(err.Error(), "newer") {
		t.Errorf("newer backup: %v", err)
	}

	for _, bad := range []string{"../etc/passwd", "krondns-x.db.gz", ""} {
		if _, err := m.Restore(ctx, bad); err != ErrNotFound {
			t.Errorf("Restore(%q) = %v", bad, err)
		}
		if _, err := m.Path(bad); err != ErrNotFound {
			t.Errorf("Path(%q) = %v", bad, err)
		}
		if err := m.Delete(bad); err != ErrNotFound {
			t.Errorf("Delete(%q) = %v", bad, err)
		}
	}
}

func TestFailedRestoreLeavesDatabaseUntouched(t *testing.T) {
	bad := newStore(t)
	exec(t, bad, `PRAGMA foreign_keys=OFF`)
	exec(t, bad, `INSERT INTO providers (user_id, kind, name, credentials_enc, key_id) VALUES (999, 'cloudflare', 'orphan', x'00', 'k1')`)
	bm := newManager(t, bad, "k")
	bk, err := bm.Create(ctx, KindManual)
	if err != nil {
		t.Fatal(err)
	}
	st := newStore(t)
	m := newManager(t, st, "k")
	addUser(t, st, "arne")
	b, _ := os.ReadFile(bm.path(bk.Name))
	os.WriteFile(m.path(bk.Name), b, 0o600)
	if _, err := m.Restore(ctx, bk.Name); err == nil || !strings.Contains(err.Error(), "nothing was changed") {
		t.Fatalf("restore of a backup with dangling rows: %v", err)
	}
	if count(t, st, "users") != 1 || count(t, st, "providers") != 0 {
		t.Errorf("database changed by a failed restore: users=%d providers=%d", count(t, st, "users"), count(t, st, "providers"))
	}
	// And the live connection still works afterwards (foreign keys back on, no stuck attach).
	addUser(t, st, "still-works")
	var fk int
	st.DB.QueryRow(`PRAGMA foreign_keys`).Scan(&fk)
	if fk != 1 {
		t.Error("foreign keys left off after a failed restore")
	}
}

func TestPruneOnlyTouchesAutomaticBackups(t *testing.T) {
	st := newStore(t)
	m := newManager(t, st, "k")
	for i := 0; i < 5; i++ {
		m.Create(ctx, KindAuto)
	}
	man, _ := m.Create(ctx, KindManual)
	pre, _ := m.Create(ctx, KindPreRestore)
	n, err := m.Prune(2)
	if err != nil || n != 3 {
		t.Fatalf("pruned %d, %v", n, err)
	}
	list, _ := m.List()
	kinds := map[string]int{}
	for _, b := range list {
		kinds[b.Kind]++
	}
	if kinds[KindAuto] != 2 || kinds[KindManual] != 1 || kinds[KindPreRestore] != 1 {
		t.Errorf("after prune: %v", kinds)
	}
	if _, err := os.Stat(m.path(man.Name) + ".json"); err != nil {
		t.Error("manual backup manifest removed")
	}
	if _, err := os.Stat(m.path(pre.Name)); err != nil {
		t.Error("pre-restore backup removed")
	}
	// The newest automatic ones survive.
	newest := []string{}
	for _, b := range list {
		if b.Kind == KindAuto {
			newest = append(newest, b.Name)
		}
	}
	if len(newest) != 2 {
		t.Fatal(newest)
	}
	if n, _ := m.Prune(0); n != 1 {
		t.Errorf("Prune(0) must still keep one, removed %d", n)
	}
}

func TestKeyMismatchIsReported(t *testing.T) {
	st := newStore(t)
	m := newManager(t, st, "key-one")
	bk, _ := m.Create(ctx, KindManual)
	m.KeyFingerprint = "key-two"
	info, _ := m.info(bk.Name)
	if info.KeyMatch == nil || *info.KeyMatch {
		t.Errorf("key mismatch not reported: %v", info.KeyMatch)
	}
}

func TestSaveUpload(t *testing.T) {
	src := newStore(t)
	addUser(t, src, "arne")
	sm := newManager(t, src, "k")
	bk, _ := sm.Create(ctx, KindManual)
	data, _ := os.ReadFile(sm.path(bk.Name))

	dst := newStore(t)
	m := newManager(t, dst, "k")
	info, err := m.Save(ctx, bytes.NewReader(data))
	if err != nil || info.Kind != KindUploaded {
		t.Fatalf("Save: %+v, %v", info, err)
	}
	if _, err := m.Restore(ctx, info.Name); err != nil {
		t.Fatalf("restore of an upload: %v", err)
	}
	if count(t, dst, "users") != 1 {
		t.Error("uploaded backup did not restore")
	}
	for name, junk := range map[string][]byte{"text": []byte("not a backup"), "empty": nil} {
		if _, err := m.Save(ctx, bytes.NewReader(junk)); err == nil {
			t.Errorf("%s upload accepted", name)
		}
	}
	entries, _ := os.ReadDir(m.Dir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			t.Errorf("temp file left behind: %s", e.Name())
		}
	}
}

func TestNextRun(t *testing.T) {
	loc := time.FixedZone("x", 2*3600)
	at := func(h, m int) time.Time { return time.Date(2026, 11, 1, h, m, 0, 0, loc) }
	for _, c := range []struct{ now, want time.Time }{
		{at(1, 0), at(3, 0)},
		{at(2, 59), at(3, 0)},
		{at(3, 0), at(3, 0).AddDate(0, 0, 1)},
		{at(15, 0), at(3, 0).AddDate(0, 0, 1)},
	} {
		if got := NextRun(c.now); !got.Equal(c.want) {
			t.Errorf("NextRun(%v) = %v, want %v", c.now, got, c.want)
		}
	}
}
