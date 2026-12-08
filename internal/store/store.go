// Package store owns database access and schema migrations.
package store

import (
	"database/sql"
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/peltonapp/krondns/internal/store/db"
	_ "modernc.org/sqlite"
)

//go:embed migrations/*.sql
var migrations embed.FS

type Store struct {
	DB *sql.DB
	Q  *db.Queries
}

// Open opens the SQLite database in WAL mode and applies pending migrations.
func Open(path string) (*Store, error) {
	if err := checkWritable(filepath.Dir(path)); err != nil {
		return nil, fmt.Errorf("database %s: %w", path, err)
	}
	sqlDB, err := sql.Open("sqlite", dsn(path))
	if err != nil {
		return nil, err
	}
	// SQLite allows one writer; a single connection avoids SQLITE_BUSY surprises.
	sqlDB.SetMaxOpenConns(1)
	s := &Store{DB: sqlDB, Q: db.New(sqlDB)}
	if err := s.migrate(); err != nil {
		sqlDB.Close()
		return nil, fmt.Errorf("database %s: %w", path, err)
	}
	return s, nil
}

// checkWritable says why the database cannot be created in dir, instead of SQLite's bare
// "unable to open database file (14)". SQLite also needs to create its -wal and -shm files there.
func checkWritable(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("cannot create the directory: %w", err)
	}
	f, err := os.CreateTemp(dir, ".krondns-write-test-*")
	if err != nil {
		return fmt.Errorf("the directory is not writable by this process (%w). In Docker the server runs as uid 65532: "+
			"mount a Docker volume at /data, or chown 65532:65532 the directory you mounted", err)
	}
	name := f.Name()
	f.Close()
	return os.Remove(name)
}

// dsn builds a SQLite URI that survives Windows drive letters, backslashes and
// characters that are special in URIs (file:C:\x\y.db would be misparsed).
func dsn(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	p := strings.NewReplacer("%", "%25", "?", "%3f", "#", "%23", " ", "%20").Replace(filepath.ToSlash(abs))
	if !strings.HasPrefix(p, "/") {
		p = "/" + p // C:/dir/x.db -> /C:/dir/x.db
	}
	return "file://" + p + "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)"
}

// OpenReadOnly opens an existing SQLite file for reading only, without migrating it.
// Used to inspect a backup before it is trusted.
func OpenReadOnly(path string) (*sql.DB, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	p := strings.NewReplacer("%", "%25", "?", "%3f", "#", "%23", " ", "%20").Replace(filepath.ToSlash(abs))
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	db, err := sql.Open("sqlite", "file://"+p+"?mode=ro")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return db, nil
}

func (s *Store) Close() error { return s.DB.Close() }

// Migrate applies any migrations the database is missing. Open already does this; a
// restore from an older backup calls it again to bring the restored data up to date.
func (s *Store) Migrate() error { return s.migrate() }

// MigrationVersions lists every migration this build knows, in order.
func MigrationVersions() []string {
	entries, _ := migrations.ReadDir("migrations")
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		out = append(out, strings.TrimSuffix(e.Name(), ".sql"))
	}
	sort.Strings(out)
	return out
}

func (s *Store) migrate() error {
	if _, err := s.DB.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (
		version TEXT PRIMARY KEY,
		applied_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')))`); err != nil {
		return err
	}
	entries, err := migrations.ReadDir("migrations")
	if err != nil {
		return err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	for _, name := range names {
		version := strings.TrimSuffix(name, ".sql")
		var seen int
		if err := s.DB.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE version = ?`, version).Scan(&seen); err != nil {
			return err
		}
		if seen > 0 {
			continue
		}
		body, err := migrations.ReadFile("migrations/" + name)
		if err != nil {
			return err
		}
		tx, err := s.DB.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(string(body)); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %s: %w", name, err)
		}
		if _, err := tx.Exec(`INSERT INTO schema_migrations(version) VALUES (?)`, version); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}
