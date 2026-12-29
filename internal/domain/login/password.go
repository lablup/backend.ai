package login

import (
	"crypto/pbkdf2"
	"crypto/sha256"
	"crypto/sha3"
	"crypto/subtle"
	"encoding/hex"
	"strconv"
	"strings"

	"github.com/lablup/backend.ai/internal/domain/entity"
)

// The stored forms of a password. v2 writes `pbkdf2_sha256$<rounds>$<salt>$<hash>`
// (`userstore.PBKDF2Hasher`). The v1 manager also wrote the schemes below in the same four
// fields, and bcrypt values (`$2...`). The hash is in hex. The salt is hex bytes for PBKDF2 and
// the text itself for the sha schemes, which hash `salt + previous value` rounds times.
const (
	schemePBKDF2SHA256 = "pbkdf2_sha256"
	schemePBKDF2SHA3   = "pbkdf2_sha3_256"
	schemeSHA256       = "sha256"
	schemeSHA3         = "sha3_256"
	bcryptPrefix       = "$2"
)

// The bounds of the work a stored value can ask of a login.
const (
	// maxPasswordRounds bounds pbkdf2_sha256.
	maxPasswordRounds = 10_000_000
	// maxV1Rounds bounds the other schemes: the largest `password_hash_rounds` of v1.
	maxV1Rounds = 2_000_000
	// maxSaltLength is the hex of the largest `password_hash_salt_size` of v1, 256 bytes.
	maxSaltLength = 512
	minBcryptCost = 4
	// maxBcryptCost bounds bcrypt, whose work doubles with the cost. v1 accepts up to 31.
	maxBcryptCost = 16
	// bcryptLength is the length of a bcrypt value.
	bcryptLength = 60
	// bcryptPasswordBytes is how much of a password bcrypt reads.
	bcryptPasswordBytes = 72
	// dummyBcryptCost is the bcrypt cost whose work is nearest to the dummy check (measured:
	// 56ms at cost 10, 60ms for dummyRounds). A wrong password of a higher cost takes longer
	// than a name that is no user (226ms at cost 12), until the user logs in once.
	dummyBcryptCost = 10
	// dummyRounds is the work of the check of a name that has no password to compare with.
	dummyRounds = 600_000
)

// Bcrypt matches a password against a bcrypt value. The domain imports the standard library
// only, so the assembly gives it.
type Bcrypt interface {
	// Match reports whether plain is the password of the bcrypt value stored.
	Match(stored, plain string) bool
}

// Rehash replaces the stored hash Old of the password of User with New.
type Rehash struct {
	User     entity.UserID
	Old, New string
}

// VerifyPassword reports whether plain is the password the stored hash was made from. A stored
// value that is not of a form is no match and costs the work of a wrong password, and so does
// a wrong password of a value that is cheaper to check.
func VerifyPassword(stored, plain string, bc Bcrypt) bool {
	match, spend := verifyPassword(stored, plain, bc)
	if spend {
		SpendPasswordCheck(plain)
	}
	return match
}

// NeedsRehash reports whether a stored value that plain verified against is stored again in the
// scheme v2 writes. bcrypt reads the first 72 bytes: a plain of 72 bytes or more may be the start
// of a longer password, or differ past them from it, so it is not stored.
func NeedsRehash(stored, plain string) bool {
	if strings.HasPrefix(stored, bcryptPrefix) {
		return len(plain) < bcryptPasswordBytes
	}
	return !strings.HasPrefix(stored, schemePBKDF2SHA256+"$")
}

// BcryptCostTooHigh reports whether stored is a bcrypt value of a cost above the supported
// range: no password matches it, so the user needs a new one.
func BcryptCostTooHigh(stored string) bool {
	cost, ok := bcryptShape(stored)
	return ok && cost > maxBcryptCost
}

// verifyPassword reports the match, and whether the check has to spend the dummy work.
func verifyPassword(stored, plain string, bc Bcrypt) (match, spend bool) {
	if strings.HasPrefix(stored, bcryptPrefix) {
		cost, ok := bcryptCost(stored)
		if !ok || bc == nil {
			return false, true
		}
		match = bc.Match(stored, plain)
		return match, !match && cost < dummyBcryptCost
	}
	v, ok := parseHash(stored)
	if !ok {
		return false, true
	}
	got, ok := v.hash(plain)
	if !ok {
		return false, true
	}
	match = subtle.ConstantTimeCompare(got, v.want) == 1
	return match, !match && v.rounds < dummyRounds
}

// bcryptCost reads the cost of a bcrypt value within the bounds.
func bcryptCost(stored string) (int, bool) {
	cost, ok := bcryptShape(stored)
	return cost, ok && cost >= minBcryptCost && cost <= maxBcryptCost
}

// bcryptShape reads the cost of a `$2b$<cost>$<salt and hash>` value.
func bcryptShape(stored string) (int, bool) {
	if !strings.HasPrefix(stored, bcryptPrefix) {
		return 0, false
	}
	parts := strings.Split(stored, "$")
	if len(stored) != bcryptLength || len(parts) != 4 || len(parts[1]) > 2 || len(parts[2]) != 2 {
		return 0, false
	}
	cost, err := strconv.Atoi(parts[2])
	if err != nil {
		return 0, false
	}
	return cost, true
}

// passwordHash is a stored value of the four fields.
type passwordHash struct {
	scheme string
	rounds int
	salt   string
	want   []byte
}

func parseHash(stored string) (passwordHash, bool) {
	parts := strings.Split(stored, "$")
	if len(parts) != 4 {
		return passwordHash{}, false
	}
	limit := maxV1Rounds
	switch parts[0] {
	case schemePBKDF2SHA256:
		limit = maxPasswordRounds
	case schemePBKDF2SHA3, schemeSHA256, schemeSHA3:
	default:
		return passwordHash{}, false
	}
	rounds, err := strconv.Atoi(parts[1])
	if err != nil || rounds < 1 || rounds > limit || len(parts[2]) > maxSaltLength {
		return passwordHash{}, false
	}
	// Every scheme has a hash of 32 bytes: a longer one would multiply the work of PBKDF2.
	want, err := hex.DecodeString(parts[3])
	if err != nil || len(want) != sha256.Size {
		return passwordHash{}, false
	}
	return passwordHash{scheme: parts[0], rounds: rounds, salt: parts[2], want: want}, true
}

// hash makes the hash of plain the way the scheme of the value does.
func (v passwordHash) hash(plain string) ([]byte, bool) {
	switch v.scheme {
	case schemeSHA256:
		return v.iterate(plain, func(b []byte) [32]byte { return sha256.Sum256(b) }), true
	case schemeSHA3:
		return v.iterate(plain, sha3.Sum256), true
	}
	salt, err := hex.DecodeString(v.salt)
	if err != nil {
		return nil, false
	}
	var key []byte
	if v.scheme == schemePBKDF2SHA3 {
		key, err = pbkdf2.Key(sha3.New256, plain, salt, v.rounds, len(v.want))
	} else {
		key, err = pbkdf2.Key(sha256.New, plain, salt, v.rounds, len(v.want))
	}
	return key, err == nil
}

// iterate hashes the salt and the previous value, in hex after the first round, rounds times.
func (v passwordHash) iterate(plain string, sum func([]byte) [32]byte) []byte {
	value := []byte(plain)
	var digest [32]byte
	for range v.rounds {
		digest = sum(append([]byte(v.salt), value...))
		value = hex.AppendEncode(value[:0], digest[:])
	}
	return digest[:]
}

// SpendPasswordCheck does the work of a password check and matches nothing: a name that is not a
// user or a user with no password takes as long as a wrong password does.
func SpendPasswordCheck(plain string) {
	_, _ = pbkdf2.Key(sha256.New, plain, []byte("no such user salt"), dummyRounds, sha256.Size)
}
