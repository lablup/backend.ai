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
