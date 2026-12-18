package login

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
)

// SecretBytes is the size of a one-time secret in bytes: 256 bits.
const SecretBytes = 32

// Secret is a one-time secret: its text (hex) and its SHA-256 hash. The challenge, the login-start
// cookie and the session token are such secrets: the database holds the hash only.
type Secret struct {
	Value string
	Hash  []byte
}

// NewSecret reads a new secret from r.
func NewSecret(r io.Reader) (Secret, error) {
	b := make([]byte, SecretBytes)
	if _, err := io.ReadFull(r, b); err != nil {
		return Secret{}, fmt.Errorf("read a login secret: %w", err)
	}
	sum := sha256.Sum256(b)
	return Secret{Value: hex.EncodeToString(b), Hash: sum[:]}, nil
}

// HashSecret returns the hash of the text of a secret. The bool is false for a text that is not a
// secret of this package.
func HashSecret(value string) ([]byte, bool) {
	if len(value) != SecretBytes*2 {
		return nil, false
	}
	b, err := hex.DecodeString(value)
	if err != nil {
		return nil, false
	}
	sum := sha256.Sum256(b)
	return sum[:], true
}
