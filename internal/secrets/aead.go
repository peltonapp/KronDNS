package secrets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
)

const version byte = 1

// Box encrypts small secrets (provider credentials, SMTP password) with AES-256-GCM.
// Random 96-bit nonces are safe here: the number of stored secrets is far below
// the ~2^32 messages per key where collision risk starts to matter.
type Box struct{ aead cipher.AEAD }

// NewBox takes the base64 master key (32 bytes once decoded).
func NewBox(b64Key string) (*Box, error) {
	key, err := base64.StdEncoding.DecodeString(b64Key)
	if err != nil {
		return nil, fmt.Errorf("secret key is not valid base64: %w", err)
	}
	if len(key) != 32 {
		return nil, fmt.Errorf("secret key must decode to 32 bytes, got %d (generate with: openssl rand -base64 32)", len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	g, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Box{aead: g}, nil
}

// Seal returns version || nonce || ciphertext. aad binds the ciphertext to its
// purpose (e.g. "smtp") so blobs cannot be swapped between fields.
func (b *Box) Seal(plain []byte, aad string) ([]byte, error) {
	nonce := make([]byte, b.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	out := append([]byte{version}, nonce...)
	return b.aead.Seal(out, nonce, plain, []byte(aad)), nil
}

func (b *Box) Open(blob []byte, aad string) ([]byte, error) {
	n := b.aead.NonceSize()
	if len(blob) < 1+n || blob[0] != version {
		return nil, errors.New("secrets: malformed ciphertext")
	}
	return b.aead.Open(nil, blob[1:1+n], blob[1+n:], []byte(aad))
}
