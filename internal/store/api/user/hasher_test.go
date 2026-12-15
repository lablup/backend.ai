package userstore_test

import (
	"crypto/pbkdf2"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"testing"

	userstore "github.com/lablup/backend.ai/internal/store/api/user"
)

func TestPBKDF2HasherWritesThePythonManagerForm(t *testing.T) {
	h, err := userstore.PBKDF2Hasher{}.Hash("secret")
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(h, "$")
	if len(parts) != 4 || parts[0] != "pbkdf2_sha256" {
		t.Fatalf("hash = %q", h)
	}
	rounds, err := strconv.Atoi(parts[1])
	if err != nil || rounds != 600_000 {
		t.Fatalf("rounds = %q", parts[1])
	}
	salt, err := hex.DecodeString(parts[2])
	if err != nil || len(salt) != 32 {
		t.Fatalf("salt = %q", parts[2])
	}
	key, err := pbkdf2.Key(sha256.New, "secret", salt, rounds, sha256.Size)
	if err != nil || hex.EncodeToString(key) != parts[3] {
		t.Fatalf("the hash does not verify: %v", err)
	}
}

// The vector is made by hashlib.pbkdf2_hmac("sha256", b"secret", bytes(range(32)), 600000).
func TestPBKDF2HasherMatchesPython(t *testing.T) {
	salt := make([]byte, 32)
	for i := range salt {
		salt[i] = byte(i)
	}
	got, err := userstore.HashWithSalt("secret", salt)
	if err != nil {
		t.Fatal(err)
	}
	const want = "pbkdf2_sha256$600000$000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f$636e3b0189153840dd9c0d3d9bfa650e7cb2e6f5e1dc1ec54b78114e8983187b"
	if got != want {
		t.Fatalf("hash = %s, want %s", got, want)
	}
}
