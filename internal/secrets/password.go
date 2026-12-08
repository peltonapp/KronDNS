package secrets

import "github.com/alexedwards/argon2id"

// HashPassword returns an argon2id PHC string using the library defaults
// (64 MiB, 1 iteration, 2 lanes).
func HashPassword(pw string) (string, error) {
	return argon2id.CreateHash(pw, argon2id.DefaultParams)
}

// VerifyPassword compares in constant time.
func VerifyPassword(pw, hash string) (bool, error) {
	return argon2id.ComparePasswordAndHash(pw, hash)
}
