package store

import (
	"os"
	"path/filepath"
	"testing"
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
