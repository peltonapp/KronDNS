package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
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

// NewHostToken makes a push token "prefix.secret". The prefix is a public lookup
// key; only the SHA-256 of the secret is stored, and it is shown once.
func NewHostToken() (prefix, secret string, hash []byte) {
	const alpha = "abcdefghijklmnopqrstuvwxyz234567"
	p := make([]byte, 8)
	rand.Read(p)
	for i := range p {
		p[i] = alpha[int(p[i])%len(alpha)]
	}
	s, h := NewToken()
	return string(p), s, h
}

// NewPublicID is a random identifier that is safe to show in the UI; unlike the
// cookie value it cannot be used to authenticate.
func NewPublicID() string {
	b := make([]byte, 8)
	rand.Read(b)
	return hex.EncodeToString(b)
}
