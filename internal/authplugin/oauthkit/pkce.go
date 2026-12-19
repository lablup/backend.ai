package oauthkit

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
)

// RandomString returns n random bytes from r as base64url text with no padding.
func RandomString(r io.Reader, n int) (string, error) {
	b := make([]byte, n)
	if _, err := io.ReadFull(r, b); err != nil {
		return "", fmt.Errorf("read random bytes: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// verifierBytes is the size of a code verifier: 43 characters, the shortest RFC 7636 allows.
const verifierBytes = 32

// PKCE is a code verifier and its S256 challenge (RFC 7636).
type PKCE struct {
	Verifier  string
	Challenge string
}

// NewPKCE makes a PKCE pair from r.
func NewPKCE(r io.Reader) (PKCE, error) {
	v, err := RandomString(r, verifierBytes)
	if err != nil {
		return PKCE{}, err
	}
	sum := sha256.Sum256([]byte(v))
	return PKCE{Verifier: v, Challenge: base64.RawURLEncoding.EncodeToString(sum[:])}, nil
}
