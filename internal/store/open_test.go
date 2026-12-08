package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOpenExplainsAnUnusableDirectory(t *testing.T) {
	// a regular file where the directory should be
	f := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(f, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Open(filepath.Join(f, "krondns.db"))
	if err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(err.Error(), "krondns.db") {
		t.Fatalf("the error should name the database path: %v", err)
	}
}

func TestOpenCreatesMissingDirectory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "data", "krondns.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("database file was not created: %v", err)
	}
}
