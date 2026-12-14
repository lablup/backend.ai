package secret

import (
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"strings"
)

// Errors of the stored form and of the keys. Each is wrapped with the detail.
var (
	ErrInvalidFormat      = errors.New("invalid encrypted secret format")
	ErrUnsupportedVersion = errors.New("unsupported secret format version")
	ErrUnknownProvider    = errors.New("unknown secret key provider")
	ErrInvalidKeyMaterial = errors.New("invalid secret key material")
	ErrUnknownKeyID       = errors.New("unknown secret key id")
	ErrDecryptionFailed   = errors.New("secret decryption failed")
	ErrMisconfigured      = errors.New("secret encryption misconfigured")
)

const (
	magic     = "bai-enc"
	delimiter = ":"
	marker    = magic + delimiter

	frameFieldCount    = 3
	trailingFieldCount = 3

	// The fields of a stored value `<marker>:<version>:<body>` and of the end of a body
	// `<wrapped key>:<nonce>:<ciphertext>`.
	frameVersionField   = 1
	frameBodyField      = 2
	trailingBlobField   = 0
	trailingNonceField  = 1
	trailingCipherField = 2
)

// FormatVersion is a stored format version this build reads. A new version is added, not
// swapped in.
type FormatVersion string

// FormatV1 is the version new values are written in.
const FormatV1 FormatVersion = "1"

// ProviderType says which key provider reads a stored value.
type ProviderType string

// The provider types. Plain is a write target only: a stored value never names it.
const (
	ProviderPlain  ProviderType = "plain"
	ProviderConfig ProviderType = "config"
)

// KeyID is the id of one key encryption key within a provider.
type KeyID string

// WrappedKey is the data encryption key as stored.
type WrappedKey struct {
	KeyID KeyID
	Blob  []byte
}

// Encrypted is a secret in its encrypted form, addressed to the provider that wrote it.
type Encrypted struct {
	Provider   ProviderType
	WrappedKey WrappedKey
	Nonce      []byte
	Ciphertext []byte
}

func (e Encrypted) check() error {
	switch {
	case e.Provider == ProviderPlain:
		return fmt.Errorf("%w: a plaintext secret has no marker, so it names no provider", ErrInvalidFormat)
	case e.WrappedKey.KeyID == "":
		return fmt.Errorf("%w: the key id of a wrapped key is empty", ErrInvalidFormat)
	case len(e.WrappedKey.Blob) == 0:
		return fmt.Errorf("%w: the wrapped key is empty", ErrInvalidFormat)
	case len(e.Nonce) == 0:
		return fmt.Errorf("%w: the nonce is empty", ErrInvalidFormat)
	case len(e.Ciphertext) == 0:
		return fmt.Errorf("%w: the ciphertext is empty", ErrInvalidFormat)
	}
	return nil
}

// Value is what a secret column holds: legacy plaintext, or a value a provider encrypted.
type Value struct {
	plaintext string
	encrypted *Encrypted
}

// Plain returns a plaintext value. A string that begins with the marker is an error.
func Plain(s string) (Value, error) {
	if strings.HasPrefix(s, marker) {
		return Value{}, fmt.Errorf("%w: a plaintext secret must not begin with the marker", ErrInvalidFormat)
	}
	return Value{plaintext: s}, nil
}

// Value returns the value of an encrypted secret.
func (e Encrypted) Value() (Value, error) {
	if err := e.check(); err != nil {
		return Value{}, err
	}
	return Value{encrypted: &e}, nil
}

// Encrypted returns the encrypted form, or false for plaintext.
func (v Value) Encrypted() (Encrypted, bool) {
	if v.encrypted == nil {
		return Encrypted{}, false
	}
	return *v.encrypted, true
}

// Plaintext returns the legacy plaintext, or false for an encrypted value.
func (v Value) Plaintext() (string, bool) {
	if v.encrypted != nil {
		return "", false
	}
	return v.plaintext, true
}

// ParseValue reads a stored string. A string without the marker is legacy plaintext.
func ParseValue(stored string) (Value, error) {
	if !strings.HasPrefix(stored, marker) {
		return Value{plaintext: stored}, nil
	}
	fields := strings.SplitN(stored, delimiter, frameFieldCount)
	if len(fields) != frameFieldCount {
		return Value{}, fmt.Errorf("%w: it must hold a marker, a format version and a body", ErrInvalidFormat)
	}
	switch FormatVersion(fields[frameVersionField]) {
	case FormatV1:
		e, err := parseBody(fields[frameBodyField])
		if err != nil {
			return Value{}, err
		}
		return e.Value()
	}
	return Value{}, fmt.Errorf("%w: version %q", ErrUnsupportedVersion, fields[frameVersionField])
}

// String and GoString hide the value: a plaintext value and the ciphertext are not printed.
// Serialize returns the stored form.
func (v Value) String() string {
	if v.encrypted == nil {
		return "secret.Value(plaintext, hidden)"
	}
	return "secret.Value(" + string(v.encrypted.Provider) + ":" + string(v.encrypted.WrappedKey.KeyID) + ", hidden)"
}

// GoString is String.
func (v Value) GoString() string { return v.String() }

// LogValue is String, for slog.
func (v Value) LogValue() slog.Value { return slog.StringValue(v.String()) }

// String hides the nonce, the ciphertext and the wrapped key.
func (e Encrypted) String() string {
	return "secret.Encrypted(" + string(e.Provider) + ":" + string(e.WrappedKey.KeyID) + ", hidden)"
}

// GoString is String.
func (e Encrypted) GoString() string { return e.String() }

// Serialize returns the stored form.
func (v Value) Serialize() string {
	if v.encrypted == nil {
		return v.plaintext
	}
	e := v.encrypted
	return strings.Join([]string{
		magic,
		string(FormatV1),
		string(e.Provider),
		string(e.WrappedKey.KeyID),
		encode(e.WrappedKey.Blob),
		encode(e.Nonce),
		encode(e.Ciphertext),
	}, delimiter)
}

// parseBody reads `<provider>:<key id>:<wrapped key>:<nonce>:<ciphertext>`. The key id is
// provider-defined and may hold the delimiter, so the three base64url fields are split off
// from the right.
func parseBody(body string) (Encrypted, error) {
	provider, tail, _ := strings.Cut(body, delimiter)
	var trailing [trailingFieldCount]string
	rest := tail
	for i := trailingFieldCount - 1; i >= 0; i-- {
		j := strings.LastIndex(rest, delimiter)
		if j < 0 {
			return Encrypted{}, fmt.Errorf("%w: it must hold a provider, a key id, a wrapped key, a nonce and a ciphertext", ErrInvalidFormat)
		}
		trailing[i] = rest[j+len(delimiter):]
		rest = rest[:j]
	}
	p, err := parseProvider(provider)
	if err != nil {
		return Encrypted{}, err
	}
	blob, err := decode(trailing[trailingBlobField])
	if err != nil {
		return Encrypted{}, err
	}
	nonce, err := decode(trailing[trailingNonceField])
	if err != nil {
		return Encrypted{}, err
	}
	ct, err := decode(trailing[trailingCipherField])
	if err != nil {
		return Encrypted{}, err
	}
	return Encrypted{Provider: p, WrappedKey: WrappedKey{KeyID: KeyID(rest), Blob: blob}, Nonce: nonce, Ciphertext: ct}, nil
}

func parseProvider(raw string) (ProviderType, error) {
	switch p := ProviderType(raw); p {
	case ProviderConfig, ProviderPlain:
		return p, nil
	}
	return "", fmt.Errorf("%w: %q", ErrUnknownProvider, raw)
}

func encode(b []byte) string { return base64.URLEncoding.EncodeToString(b) }

// decode reads a base64 field the way Python's `b64decode(altchars=b"-_", validate=True)`
// does: both alphabets, padding required, no other character.
func decode(s string) ([]byte, error) {
	if strings.ContainsAny(s, "\r\n") {
		return nil, fmt.Errorf("%w: a base64 field holds a line break", ErrInvalidFormat)
	}
	s = strings.NewReplacer("-", "+", "_", "/").Replace(s)
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return nil, fmt.Errorf("%w: a base64 field does not decode", ErrInvalidFormat)
	}
	return b, nil
}
