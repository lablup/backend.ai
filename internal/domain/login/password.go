package login

import (
	"crypto/pbkdf2"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"strconv"
	"strings"
)

// The stored form of a password is `pbkdf2_sha256$<rounds>$<salt>$<hash>`, salt and hash in hex
// (`userstore.PBKDF2Hasher` writes it, the Python manager wrote it).
const (
	passwordScheme = "pbkdf2_sha256"
	// maxPasswordRounds bounds the work a stored value can ask of a login.
	maxPasswordRounds = 10_000_000
	// dummyRounds is the work of the check of a name that has no password to compare with.
	dummyRounds = 600_000
)

// VerifyPassword reports whether plain is the password the stored hash was made from. A stored
// value that is not of the form is no match and costs the work of a wrong password.
func VerifyPassword(stored, plain string) bool {
	match, parsed := verifyPassword(stored, plain)
	if !parsed {
		SpendPasswordCheck(plain)
	}
	return match
}

// verifyPassword reports the match and whether stored had the form.
func verifyPassword(stored, plain string) (match, parsed bool) {
	parts := strings.Split(stored, "$")
	if len(parts) != 4 || parts[0] != passwordScheme {
		return false, false
	}
	rounds, err := strconv.Atoi(parts[1])
	if err != nil || rounds < 1 || rounds > maxPasswordRounds {
		return false, false
	}
	salt, err := hex.DecodeString(parts[2])
	if err != nil {
		return false, false
	}
	want, err := hex.DecodeString(parts[3])
	if err != nil || len(want) == 0 {
		return false, false
	}
	got, err := pbkdf2.Key(sha256.New, plain, salt, rounds, len(want))
	if err != nil {
		return false, false
	}
	return subtle.ConstantTimeCompare(got, want) == 1, true
}

// SpendPasswordCheck does the work of a password check and matches nothing: a name that is not a
// user or a user with no password takes as long as a wrong password does.
func SpendPasswordCheck(plain string) {
	_, _ = pbkdf2.Key(sha256.New, plain, []byte("no such user salt"), dummyRounds, sha256.Size)
}
