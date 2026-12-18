package usertoken

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"strings"
	"time"

	"github.com/google/uuid"
)

// The limits of BEP-1093.
const (
	// DefaultLifetime is the lifetime of a personal token that names none.
	DefaultLifetime = 90 * 24 * time.Hour
	// MaxLifetime is the longest lifetime of a personal token. A token never lives without an
	// expiry.
	MaxLifetime = 365 * 24 * time.Hour
	// LastUsedInterval is the shortest time between two records of the last use of a token.
	LastUsedInterval = time.Minute
	// MaxNameLength is the length of the longest name, in characters.
	MaxNameLength = 64
)

const (
	prefix       = "bai"
	secretBytes  = 32
	checksumHex  = 8
	idHexLength  = 32
	secretHexLen = secretBytes * 2
	partCount    = 4
)

// ErrMalformed is the error of a text that is not a token of the format.
var ErrMalformed = errors.New("malformed token")

// Parsed is the parts of a token text: the kind, the row id and the secret.
type Parsed struct {
	Kind   Kind
	ID     uuid.UUID
	Secret []byte
}

// NewSecret reads a new secret from r.
func NewSecret(r io.Reader) ([]byte, error) {
	b := make([]byte, secretBytes)
	if _, err := io.ReadFull(r, b); err != nil {
		return nil, fmt.Errorf("read a token secret: %w", err)
	}
	return b, nil
}

// NewSecretFromSystem reads a new secret from the system random source.
func NewSecretFromSystem() ([]byte, error) { return NewSecret(rand.Reader) }

// Hash returns the SHA-256 hash of a secret: the value the database stores.
func Hash(secret []byte) []byte {
	h := sha256.Sum256(secret)
	return h[:]
}

// Compose returns the token text `bai_<kind>_<row id>_<secret><checksum>`: the id in 32 hex digits
// and the secret in 64, followed by the 8 hex digits of the CRC-32 of the text before them.
func Compose(kind Kind, id uuid.UUID, secret []byte) string {
	body := prefix + "_" + string(kind) + "_" + hex.EncodeToString(id[:]) + "_" + hex.EncodeToString(secret)
	return body + checksum(body)
}

func checksum(body string) string {
	return fmt.Sprintf("%08x", crc32.ChecksumIEEE([]byte(body)))
}

// Parse splits a token text and checks its format and its checksum. It reads no database.
func Parse(text string) (Parsed, error) {
	parts := strings.Split(text, "_")
	if len(parts) != partCount || parts[0] != prefix {
		return Parsed{}, ErrMalformed
	}
	kind, ok := ParseKind(parts[1])
	if !ok || len(parts[2]) != idHexLength || len(parts[3]) != secretHexLen+checksumHex {
		return Parsed{}, ErrMalformed
	}
	body := text[:len(text)-checksumHex]
	if checksum(body) != parts[3][secretHexLen:] {
		return Parsed{}, ErrMalformed
	}
	idBytes, err := hex.DecodeString(parts[2])
	if err != nil {
		return Parsed{}, ErrMalformed
	}
	secret, err := hex.DecodeString(parts[3][:secretHexLen])
	if err != nil {
		return Parsed{}, ErrMalformed
	}
	id, err := uuid.FromBytes(idBytes)
	if err != nil {
		return Parsed{}, ErrMalformed
	}
	return Parsed{Kind: kind, ID: id, Secret: secret}, nil
}

// BearerToken returns the token of an `Authorization` header value `Bearer <token>`. The bool is
// false when the value is not of that form. The scheme is matched without regard to case.
func BearerToken(header string) (string, bool) {
	scheme, token, ok := strings.Cut(header, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") || token == "" || strings.ContainsAny(token, " \t") {
		return "", false
	}
	return token, true
}
