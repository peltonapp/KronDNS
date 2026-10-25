package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
)

// NewToken returns a random cookie value and the SHA-256 that is stored in the
// database, so a database leak does not yield usable sessions.
func NewToken() (value string, hash []byte) {
	b := make([]byte, 32)
	rand.Read(b)
	value = base64.RawURLEncoding.EncodeToString(b)
	return value, HashToken(value)
}

func HashToken(value string) []byte {
	h := sha256.Sum256([]byte(value))
	return h[:]
}
