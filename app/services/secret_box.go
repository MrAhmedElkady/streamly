package services

import (
	"errors"

	"streamly/app/facades"
)

// currentKeyVersion is stored next to every ciphertext so APP_KEY rotation can
// be added later without guessing which key sealed a value.
const currentKeyVersion int16 = 1

var ErrSecretUnavailable = errors.New("stored secret cannot be decrypted (was APP_KEY changed?)")

// Seal encrypts a secret with the application key.
func Seal(plain string) (ciphertext string, version int16, err error) {
	ct, err := facades.Crypt().EncryptString(plain)
	return ct, currentKeyVersion, err
}

// Open decrypts a secret sealed by Seal.
func Open(ciphertext string, version int16) (string, error) {
	if version != currentKeyVersion {
		return "", ErrSecretUnavailable
	}
	plain, err := facades.Crypt().DecryptString(ciphertext)
	if err != nil {
		return "", ErrSecretUnavailable
	}
	return plain, nil
}

// Hint returns the last four characters for display ("••••abcd").
func Hint(secret string) string {
	r := []rune(secret)
	if len(r) <= 4 {
		return "••••"
	}
	return "••••" + string(r[len(r)-4:])
}
