package store

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/peltonapp/krondns/internal/store/db"
)

func TestOpenWorksWithSpacesAndSpecialCharsInPath(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "my data #1 (test)")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "krondns.db")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	st.Close()
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("database was not created at the requested path: %v", err)
	}
}

func TestOpenAcceptsRelativePath(t *testing.T) {
	t.Chdir(t.TempDir())
	st, err := Open("krondns.db")
	if err != nil {
		t.Fatal(err)
	}
	st.Close()
	if _, err := os.Stat("krondns.db"); err != nil {
		t.Fatal(err)
	}
}

// An instance created before a migration existed must upgrade in place.
func TestMigrationUpgradesExistingDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	raw, err := sql.Open("sqlite", dsn(path))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := migrations.ReadFile("migrations/0001_init.sql")
	for _, stmt := range []string{
		`CREATE TABLE schema_migrations (version TEXT PRIMARY KEY, applied_at TEXT NOT NULL DEFAULT '')`,
		string(body),
		`INSERT INTO schema_migrations(version) VALUES ('0001_init')`,
		`INSERT INTO users(username, display_name, password_hash) VALUES ('a','a','x')`,
		`INSERT INTO sessions(id_hash, user_id, expires_at) VALUES (x'01', 1, '2999-01-01T00:00:00.000Z')`,
		`INSERT INTO sessions(id_hash, user_id, expires_at) VALUES (x'02', 1, '2999-01-01T00:00:00.000Z')`,
	} {
		if _, err := raw.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	raw.Close()

	st, err := Open(path)
	if err != nil {
		t.Fatalf("upgrade failed: %v", err)
	}
	defer st.Close()
	rows, err := st.Q.ListSessions(context.Background(), db.ListSessionsParams{UserID: 1, ExpiresAt: "2000-01-01T00:00:00.000Z"})
	if err != nil || len(rows) != 2 {
		t.Fatalf("sessions after upgrade: %v %v", rows, err)
	}
	if rows[0].PublicID.String == "" || rows[0].PublicID.String == rows[1].PublicID.String {
		t.Fatalf("existing sessions were not given distinct public ids: %+v", rows)
	}
}
