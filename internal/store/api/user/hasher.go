package userstore

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
)

// The defaults of the password hash of the Python manager: the algorithm pbkdf2_sha256, 600000
// rounds and a 32-byte salt.
const (
	passwordRounds   = 600_000
	passwordSaltSize = 32
	passwordKeySize  = sha256.Size
)

// PBKDF2Hasher is the user.PasswordHasher that writes `pbkdf2_sha256$<rounds>$<salt>$<hash>`,
// the form the Python manager stores: salt and hash in hex.
type PBKDF2Hasher struct{}

// Hash returns the hash string of plain with a new random salt.
func (PBKDF2Hasher) Hash(plain string) (string, error) {
	salt := make([]byte, passwordSaltSize)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	return hashWithSalt(plain, salt)
}

func hashWithSalt(plain string, salt []byte) (string, error) {
	key, err := pbkdf2.Key(sha256.New, plain, salt, passwordRounds, passwordKeySize)
	if err != nil {
		return "", err
	}
	return "pbkdf2_sha256$" + strconv.Itoa(passwordRounds) + "$" + hex.EncodeToString(salt) + "$" + hex.EncodeToString(key), nil
}
