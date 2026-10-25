package secrets

import (
	"crypto/rand"
	"encoding/base64"
	"testing"
)

func testKey() string {
	k := make([]byte, 32)
	rand.Read(k)
	return base64.StdEncoding.EncodeToString(k)
}

func TestBoxRoundTripAndBinding(t *testing.T) {
	b, err := NewBox(testKey())
	if err != nil {
		t.Fatal(err)
	}
	blob, _ := b.Seal([]byte("hunter2"), "smtp")
	if got, err := b.Open(blob, "smtp"); err != nil || string(got) != "hunter2" {
		t.Fatalf("round trip: %q %v", got, err)
	}
	if _, err := b.Open(blob, "provider"); err == nil {
		t.Fatal("ciphertext opened under a different purpose")
	}
	blob[len(blob)-1] ^= 1
	if _, err := b.Open(blob, "smtp"); err == nil {
		t.Fatal("tampered ciphertext accepted")
	}
}

func TestNewBoxRejectsBadKeys(t *testing.T) {
	for _, k := range []string{"", "not base64!!", base64.StdEncoding.EncodeToString([]byte("short"))} {
		if _, err := NewBox(k); err == nil {
			t.Errorf("accepted bad key %q", k)
		}
	}
}
