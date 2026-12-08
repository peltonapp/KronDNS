package backup

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/peltonapp/krondns/internal/store"
	"io"
	"log/slog"
	"os"
	"strings"
)

// Restore replaces the contents of the live database with a backup. It first takes a
// "pre-restore" backup of the current state, so a mistaken restore can be undone.
// Everything is copied inside one transaction: on any error the database is untouched.
// Sessions are part of the data, so people signed in before the backup may be signed out.
func (m *Manager) Restore(ctx context.Context, name string) (Info, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !ValidName(name) || !fileExists(m.path(name)) {
		return Info{}, ErrNotFound
	}
	bk, err := m.info(name)
	if err != nil {
		return Info{}, err
	}
	if bk.Problem != "" {
		return Info{}, errors.New(bk.Problem)
	}
	if bk.SHA256 != "" {
		if sum, err := fileSum(m.path(name)); err != nil || sum != bk.SHA256 {
			return Info{}, errors.New("the backup file does not match its checksum and may be damaged")
		}
	}
	db, cleanup, err := unpack(m.path(name), m.Dir)
	if err != nil {
		return Info{}, err
	}
	defer cleanup()
	if err := checkRestorable(ctx, db); err != nil {
		return Info{}, err
	}
	pre, err := m.create(ctx, KindPreRestore)
	if err != nil {
		return Info{}, fmt.Errorf("could not back up the current state first: %w", err)
	}
	slog.Warn("restoring backup", "name", name, "safety_backup", pre.Name)
	if err := m.copyInto(ctx, db); err != nil {
		return Info{}, fmt.Errorf("restore failed, nothing was changed: %w", err)
	}
	if err := m.Store.Migrate(); err != nil {
		return Info{}, fmt.Errorf("restored, but bringing it up to date failed: %w", err)
	}
	return bk, nil
}

func fileSum(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// unpack decompresses src into a private temp file in dir. The result is capped, so a
// small hostile upload cannot fill the disk.
func unpack(src, dir string) (path string, cleanup func(), err error) {
	in, err := os.Open(src)
	if err != nil {
		return "", nil, err
	}
	defer in.Close()
	zr, err := gzip.NewReader(in)
	if err != nil {
		return "", nil, errors.New("that is not a gzip file")
	}
	out, err := os.CreateTemp(dir, ".restore-*.db")
	if err != nil {
		return "", nil, err
	}
	cleanup = func() { os.Remove(out.Name()) }
	n, err := io.Copy(out, io.LimitReader(zr, maxUnpacked+1))
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil && n > maxUnpacked {
		err = errors.New("the backup is larger than 4 GiB once unpacked")
	}
	if err != nil {
		cleanup()
		return "", nil, fmt.Errorf("could not unpack the backup: %w", err)
	}
	return out.Name(), cleanup, nil
}

// checkRestorable opens an unpacked backup read-only and makes sure it is an intact
// KronDNS database that this version understands.
func checkRestorable(ctx context.Context, path string) error {
	db, err := store.OpenReadOnly(path)
	if err != nil {
		return errors.New("that is not a SQLite database")
	}
	defer db.Close()
	var res string
	if err := db.QueryRowContext(ctx, `PRAGMA integrity_check`).Scan(&res); err != nil {
		return errors.New("that is not a SQLite database")
	}
	if res != "ok" {
		return errors.New("the database inside is damaged: " + res)
	}
	rows, err := db.QueryContext(ctx, `SELECT version FROM schema_migrations`)
	if err != nil {
		return errors.New("that is not a KronDNS database")
	}
	defer rows.Close()
	known, seen := knownMigrations(), 0
	for rows.Next() {
		var v string
		rows.Scan(&v)
		seen++
		if !known[v] {
			return errors.New("made by a newer version of KronDNS; update first")
		}
	}
	if seen == 0 {
		return errors.New("that is not a KronDNS database")
	}
	for _, t := range []string{"users", "settings"} {
		var n int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`, t).Scan(&n); err != nil || n == 0 {
			return errors.New("that is not a KronDNS database")
		}
	}
	return nil
}

func quote(id string) string { return `"` + strings.ReplaceAll(id, `"`, `""`) + `"` }

func tableNames(ctx context.Context, c *sql.Conn, schema string) ([]string, error) {
	rows, err := c.QueryContext(ctx, fmt.Sprintf(`SELECT name FROM %s.sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%%' AND name <> 'schema_migrations'`, schema))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var n string
		rows.Scan(&n)
		out = append(out, n)
	}
	return out, rows.Err()
}

func columns(ctx context.Context, c *sql.Conn, schema, table string) ([]string, error) {
	rows, err := c.QueryContext(ctx, fmt.Sprintf(`PRAGMA %s.table_info(%s)`, schema, quote(table)))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var cid, notnull, pk int
		var name, typ string
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err != nil {
			return nil, err
		}
		out = append(out, name)
	}
	return out, rows.Err()
}

// copyInto replaces the data of every table in the live database with the data of the
// same table in the backup. The live connection is the only one, so the rest of the
// program waits meanwhile. Tables or columns that did not exist when the backup was made
// keep their defaults; the schema itself is never touched.
func (m *Manager) copyInto(ctx context.Context, backupPath string) error {
	c, err := m.Store.DB.Conn(ctx)
	if err != nil {
		return err
	}
	defer c.Close()
	if _, err := c.ExecContext(ctx, `PRAGMA foreign_keys=OFF`); err != nil {
		return err
	}
	defer c.ExecContext(context.WithoutCancel(ctx), `PRAGMA foreign_keys=ON`)
	if _, err := c.ExecContext(ctx, `ATTACH DATABASE ? AS bk`, backupPath); err != nil {
		return err
	}
	defer c.ExecContext(context.WithoutCancel(ctx), `DETACH DATABASE bk`)

	live, err := tableNames(ctx, c, "main")
	if err != nil {
		return err
	}
	inBackup := map[string]bool{}
	bkTables, err := tableNames(ctx, c, "bk")
	if err != nil {
		return err
	}
	for _, t := range bkTables {
		inBackup[t] = true
	}

	tx, err := c.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, t := range live {
		if _, err := tx.ExecContext(ctx, `DELETE FROM main.`+quote(t)); err != nil {
			return fmt.Errorf("clearing %s: %w", t, err)
		}
	}
	for _, t := range live {
		if !inBackup[t] {
			continue
		}
		mc, err := columns(ctx, c, "main", t)
		if err != nil {
			return err
		}
		bc, err := columns(ctx, c, "bk", t)
		if err != nil {
			return err
		}
		have := map[string]bool{}
		for _, n := range bc {
			have[n] = true
		}
		var common []string
		for _, n := range mc {
			if have[n] {
				common = append(common, quote(n))
			}
		}
		if len(common) == 0 {
			continue
		}
		list := strings.Join(common, ", ")
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`INSERT INTO main.%s (%s) SELECT %s FROM bk.%s`, quote(t), list, list, quote(t))); err != nil {
			return fmt.Errorf("restoring %s: %w", t, err)
		}
	}
	// AUTOINCREMENT counters, so new rows never reuse ids the backup already handed out.
	if hasSeq(ctx, c, "bk") && hasSeq(ctx, c, "main") {
		tx.ExecContext(ctx, `DELETE FROM main.sqlite_sequence`)
		if _, err := tx.ExecContext(ctx, `INSERT INTO main.sqlite_sequence (name, seq) SELECT name, seq FROM bk.sqlite_sequence WHERE name IN (SELECT name FROM main.sqlite_master WHERE type='table')`); err != nil {
			return fmt.Errorf("restoring id counters: %w", err)
		}
	}
	fk, err := tx.QueryContext(ctx, `PRAGMA main.foreign_key_check`)
	if err != nil {
		return err
	}
	bad := fk.Next()
	fk.Close()
	if bad {
		return errors.New("the backup has rows that point at missing rows")
	}
	return tx.Commit()
}

func hasSeq(ctx context.Context, c *sql.Conn, schema string) bool {
	var n int
	c.QueryRowContext(ctx, fmt.Sprintf(`SELECT COUNT(*) FROM %s.sqlite_master WHERE name='sqlite_sequence'`, schema)).Scan(&n)
	return n > 0
}
