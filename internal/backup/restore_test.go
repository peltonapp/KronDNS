package backup

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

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
