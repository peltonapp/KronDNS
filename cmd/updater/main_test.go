package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTagValidation(t *testing.T) {
	for _, ok := range []string{"latest", "v1.2.3", "v1.2.3-rc.1"} {
		if !tagRe.MatchString(ok) {
			t.Errorf("%q should be valid", ok)
		}
	}
	for _, bad := range []string{"", "1.2.3", "v1.2", "latest;rm -rf /", "../x", "v1.2.3\nX=1"} {
		if tagRe.MatchString(bad) {
			t.Errorf("%q should be rejected", bad)
		}
	}
}

func TestSetEnvVar(t *testing.T) {
	p := filepath.Join(t.TempDir(), ".env")
	os.WriteFile(p, []byte("A=1\nKRONDNS_TAG=old\n"), 0o600)
	if err := setEnvVar(p, "KRONDNS_TAG", "v2.0.0"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if string(b) != "A=1\nKRONDNS_TAG=v2.0.0\n" {
		t.Fatalf("got %q", b)
	}
}
