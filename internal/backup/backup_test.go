package backup

import (
	"bytes"
	"context"
	"github.com/peltonapp/krondns/internal/store"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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
