// Package backup makes, lists, prunes and restores backups of the KronDNS database.
//
// A backup is a consistent snapshot of the SQLite file (taken with VACUUM INTO, so it is
// safe while the server runs), gzipped, plus a small JSON file beside it that records the
// version, the checksum and a fingerprint of the master key. The master key itself is NOT
// in a backup: provider credentials inside it are encrypted with KRONDNS_SECRET_KEY, and a
// backup that carried the key would defeat that encryption. Keep the key somewhere else.
package backup

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/peltonapp/krondns/internal/store"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"sync"
	"time"
)

// Kinds of backup, which also decide what pruning may delete: only "auto" is pruned.
const (
	KindAuto       = "auto"
	KindManual     = "manual"
	KindPreRestore = "pre-restore"
	KindPreUpdate  = "pre-update"
	KindUploaded   = "uploaded"
)

// maxUnpacked bounds how large a backup may become when decompressed.
const maxUnpacked = 4 << 30

var nameRe = regexp.MustCompile(`^krondns-\d{8}-\d{6}-(auto|manual|pre-restore|pre-update|uploaded)\.db\.gz$`)

// ValidName reports whether name can only refer to a file this package would create,
// which also rules out any path component.
func ValidName(name string) bool { return nameRe.MatchString(name) }

// Info describes one backup.
type Info struct {
	Name      string    `json:"name"`
	Kind      string    `json:"kind"`
	CreatedAt time.Time `json:"createdAt"`
	Size      int64     `json:"size"`
	Version   string    `json:"version,omitempty"` // KronDNS version that made it
	SHA256    string    `json:"sha256,omitempty"`
	KeyMatch  *bool     `json:"keyMatch,omitempty"` // made with this instance's master key? nil if unknown
	Problem   string    `json:"problem,omitempty"`  // why it cannot be restored here, if so
}

type manifest struct {
	Version      string    `json:"version"`
	CreatedAt    time.Time `json:"createdAt"`
	SHA256       string    `json:"sha256"`
	KeyCheck     string    `json:"keyCheck"`
	Migrations   []string  `json:"migrations"`
	DatabaseSize int64     `json:"databaseSize"`
}

// Manager owns a backup directory for one database.
type Manager struct {
	Store          *store.Store
	Dir            string
	Version        string // of this running build
	KeyFingerprint string // of the master key (secrets.Box.Fingerprint)

	mu  sync.Mutex // one backup or restore at a time
	now func() time.Time
}

// New prepares dir (created with owner-only permissions) for use.
func New(st *store.Store, dir, version, keyFingerprint string) (*Manager, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("backup directory: %w", err)
	}
	return &Manager{Store: st, Dir: dir, Version: version, KeyFingerprint: keyFingerprint, now: time.Now}, nil
}

// DefaultDir is where backups live when KRONDNS_BACKUP_DIR is not set: beside the database.
func DefaultDir(dbPath string) string { return filepath.Join(filepath.Dir(dbPath), "backups") }

func (m *Manager) path(name string) string { return filepath.Join(m.Dir, name) }

// Create takes a backup now.
func (m *Manager) Create(ctx context.Context, kind string) (Info, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.create(ctx, kind)
}

func (m *Manager) create(ctx context.Context, kind string) (Info, error) {
	created := m.now().UTC()
	name := fmt.Sprintf("krondns-%s-%s.db.gz", created.Format("20060102-150405"), kind)
	if !ValidName(name) {
		return Info{}, fmt.Errorf("invalid backup kind %q", kind)
	}
	// Two backups in the same second would collide; wait for the next one.
	for i := 0; fileExists(m.path(name)) && i < 3; i++ {
		created = created.Add(time.Second)
		name = fmt.Sprintf("krondns-%s-%s.db.gz", created.Format("20060102-150405"), kind)
	}

	tmp, err := os.CreateTemp(m.Dir, ".snapshot-*.db")
	if err != nil {
		return Info{}, err
	}
	tmpPath := tmp.Name()
	tmp.Close()
	defer os.Remove(tmpPath)
	os.Remove(tmpPath) // VACUUM INTO wants to create the file itself
	if _, err := m.Store.DB.ExecContext(ctx, `VACUUM INTO ?`, tmpPath); err != nil {
		return Info{}, fmt.Errorf("snapshot: %w", err)
	}
	st, err := os.Stat(tmpPath)
	if err != nil {
		return Info{}, err
	}

	gzTmp := m.path(name) + ".part"
	sum, err := gzipFile(tmpPath, gzTmp)
	if err != nil {
		os.Remove(gzTmp)
		return Info{}, err
	}
	if err := os.Rename(gzTmp, m.path(name)); err != nil {
		os.Remove(gzTmp)
		return Info{}, err
	}
	mf := manifest{
		Version: m.Version, CreatedAt: created, SHA256: sum, KeyCheck: m.KeyFingerprint,
		Migrations: store.MigrationVersions(), DatabaseSize: st.Size(),
	}
	b, _ := json.MarshalIndent(mf, "", "  ")
	if err := os.WriteFile(m.path(name)+".json", b, 0o600); err != nil {
		slog.Warn("backup manifest not written", "name", name, "err", err)
	}
	info, err := m.info(name)
	slog.Info("backup created", "name", name, "kind", kind, "size", info.Size)
	return info, err
}

func gzipFile(src, dst string) (sum string, err error) {
	in, err := os.Open(src)
	if err != nil {
		return "", err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	zw := gzip.NewWriter(io.MultiWriter(out, h))
	if _, err = io.Copy(zw, in); err == nil {
		err = zw.Close()
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	return hex.EncodeToString(h.Sum(nil)), err
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }

// List returns all backups, newest first.
func (m *Manager) List() ([]Info, error) {
	entries, err := os.ReadDir(m.Dir)
	if err != nil {
		return nil, err
	}
	out := []Info{}
	for _, e := range entries {
		if e.IsDir() || !ValidName(e.Name()) {
			continue
		}
		if info, err := m.info(e.Name()); err == nil {
			out = append(out, info)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name > out[j].Name }) // names sort by time
	return out, nil
}

func (m *Manager) info(name string) (Info, error) {
	st, err := os.Stat(m.path(name))
	if err != nil {
		return Info{}, err
	}
	info := Info{Name: name, Kind: kindOf(name), CreatedAt: timeOf(name), Size: st.Size()}
	if b, err := os.ReadFile(m.path(name) + ".json"); err == nil {
		var mf manifest
		if json.Unmarshal(b, &mf) == nil {
			info.Version, info.SHA256 = mf.Version, mf.SHA256
			if !mf.CreatedAt.IsZero() {
				info.CreatedAt = mf.CreatedAt
			}
			if mf.KeyCheck != "" && m.KeyFingerprint != "" {
				ok := mf.KeyCheck == m.KeyFingerprint
				info.KeyMatch = &ok
			}
			if known := knownMigrations(); len(mf.Migrations) > 0 {
				for _, v := range mf.Migrations {
					if !known[v] {
						info.Problem = "made by a newer version of KronDNS (" + mf.Version + "); update first"
						break
					}
				}
			}
		}
	}
	return info, nil
}

func knownMigrations() map[string]bool {
	k := map[string]bool{}
	for _, v := range store.MigrationVersions() {
		k[v] = true
	}
	return k
}

func kindOf(name string) string {
	if m := nameRe.FindStringSubmatch(name); m != nil {
		return m[1]
	}
	return ""
}

func timeOf(name string) time.Time {
	t, _ := time.Parse("20060102-150405", name[len("krondns-"):len("krondns-20060102-150405")])
	return t
}

// Path returns the file for a download, or an error for an unknown or invalid name.
func (m *Manager) Path(name string) (string, error) {
	if !ValidName(name) || !fileExists(m.path(name)) {
		return "", ErrNotFound
	}
	return m.path(name), nil
}

var ErrNotFound = errors.New("backup not found")

// Delete removes a backup and its manifest.
func (m *Manager) Delete(name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !ValidName(name) || !fileExists(m.path(name)) {
		return ErrNotFound
	}
	os.Remove(m.path(name) + ".json")
	return os.Remove(m.path(name))
}

// Prune deletes the oldest automatic backups beyond keep. Manual, uploaded and
// pre-restore backups are only ever deleted by hand.
func (m *Manager) Prune(keep int) (int, error) {
	if keep < 1 {
		keep = 1
	}
	all, err := m.List()
	if err != nil {
		return 0, err
	}
	n, removed := 0, 0
	for _, b := range all { // newest first
		if b.Kind != KindAuto {
			continue
		}
		if n++; n > keep {
			if err := m.Delete(b.Name); err == nil {
				removed++
			}
		}
	}
	return removed, nil
}

// Save stores an uploaded backup after checking that it is a restorable KronDNS database.
func (m *Manager) Save(ctx context.Context, r io.Reader) (Info, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	up, err := os.CreateTemp(m.Dir, ".upload-*.gz")
	if err != nil {
		return Info{}, err
	}
	upPath := up.Name()
	defer os.Remove(upPath)
	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(up, h), r); err != nil {
		up.Close()
		return Info{}, err
	}
	if err := up.Close(); err != nil {
		return Info{}, err
	}
	db, cleanup, err := unpack(upPath, m.Dir)
	if err != nil {
		return Info{}, err
	}
	defer cleanup()
	if err := checkRestorable(ctx, db); err != nil {
		return Info{}, err
	}
	created := m.now().UTC()
	name := fmt.Sprintf("krondns-%s-%s.db.gz", created.Format("20060102-150405"), KindUploaded)
	for i := 0; fileExists(m.path(name)) && i < 3; i++ {
		created = created.Add(time.Second)
		name = fmt.Sprintf("krondns-%s-%s.db.gz", created.Format("20060102-150405"), KindUploaded)
	}
	if err := os.Rename(upPath, m.path(name)); err != nil {
		return Info{}, err
	}
	mf, _ := json.MarshalIndent(manifest{CreatedAt: created, SHA256: hex.EncodeToString(h.Sum(nil))}, "", "  ")
	os.WriteFile(m.path(name)+".json", mf, 0o600)
	return m.info(name)
}
