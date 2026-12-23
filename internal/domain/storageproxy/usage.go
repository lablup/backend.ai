package storageproxy

import (
	"crypto/hmac"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// The limits of a usage file.
const (
	// MaxUsageScopes is the largest number of quota scopes of a usage file.
	MaxUsageScopes = 100_000
	// MaxUsageSize is the size in bytes of the largest usage file.
	MaxUsageSize = 8 << 20
	// UsageFileName is the name of the usage file in the usage directory of a volume.
	UsageFileName = "usage.json"
)

// UsageOperationID returns the operation id of the computation of the usage of the volume
// requested at at: `refresh_usage:<volume>:<time>`.
func UsageOperationID(volume string, at time.Time) string {
	return string(OperationRefreshUsage) + ":" + volume + ":" + at.UTC().Format(usageTimeLayout)
}

// Usage is the content of the usage file of a volume, without the HMAC: the bytes of each quota
// scope (`user:<id>` or `project:<id>`) as computed at UpdatedAt. KeyVersion is the version of
// the worker key that signed it (SignUsage sets it).
type Usage struct {
	Volume         string           `json:"volume"`
	StorageProxyID uuid.UUID        `json:"storage_proxy_id"`
	KeyVersion     int              `json:"key_version"`
	UpdatedAt      time.Time        `json:"updated_at"`
	Scopes         map[string]int64 `json:"scopes"`
}

// Validate checks the usage and the limit of the number of quota scopes.
func (u Usage) Validate() error {
	if err := validateVolume(u.Volume); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	if u.StorageProxyID == uuid.Nil {
		return fmt.Errorf("%w: storage proxy id is empty", ErrInvalid)
	}
	if u.KeyVersion < 1 || u.KeyVersion > maxKeyVersion {
		return fmt.Errorf("%w: key version %d is not 1 to %d", ErrInvalid, u.KeyVersion, maxKeyVersion)
	}
	if u.UpdatedAt.IsZero() || u.UpdatedAt.Unix() <= 0 {
		return fmt.Errorf("%w: updated at %v is not set", ErrInvalid, u.UpdatedAt)
	}
	if u.Scopes == nil || len(u.Scopes) > MaxUsageScopes {
		return fmt.Errorf("%w: scopes are not set or more than %d", ErrInvalid, MaxUsageScopes)
	}
	for scope, size := range u.Scopes {
		if _, err := ParseQuotaScopeID(scope); err != nil {
			return err
		}
		if size < 0 {
			return fmt.Errorf("%w: the usage of %s is negative", ErrInvalid, scope)
		}
	}
	return nil
}

// canonical returns the normalized body that the HMAC of the usage covers: the JSON of every
// field in the order of Usage, with the scopes in the order of their ids.
func (u Usage) canonical() ([]byte, error) {
	if err := u.Validate(); err != nil {
		return nil, err
	}
	return canonicalJSON(u)
}

// SignedUsage is the content of the usage file: the usage and the HMAC of its canonical form,
// in lower case hex, made with the worker key under its own context.
type SignedUsage struct {
	Usage
	HMAC string `json:"hmac"`
}

func (k Key) macUsage(u Usage) (string, error) {
	if err := k.check(); err != nil {
		return "", err
	}
	body, err := u.canonical()
	if err != nil {
		return "", err
	}
	return k.sum(usageMacContext, body), nil
}

// SignUsage sets the key version of the usage, validates it and returns it with its HMAC. The
// Storage Proxy worker signs every usage file it writes.
func SignUsage(key Key, u Usage) (SignedUsage, error) {
	u.KeyVersion = key.version
	sum, err := key.macUsage(u)
	if err != nil {
		return SignedUsage{}, err
	}
	return SignedUsage{Usage: u, HMAC: sum}, nil
}

// Encode returns the content of the usage file. It is an error for one over MaxUsageSize.
func (s SignedUsage) Encode() ([]byte, error) {
	data, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	if len(data) > MaxUsageSize {
		return nil, fmt.Errorf("%w: the usage file is over %d bytes", ErrInvalid, MaxUsageSize)
	}
	return data, nil
}

// ExpectedUsage is what the Manager worker asks: the Storage Proxy and the volume of the usage.
type ExpectedUsage struct {
	StorageProxyID uuid.UUID
	Volume         string
}

// VerifyUsage parses the content of a usage file in strict JSON, validates it, finds the key of
// its version, compares the HMAC in constant time and checks that it is of the expected Storage
// Proxy and volume. A file with no HMAC, such as one written before the files were signed, is an
// error.
func (v *Verifier) VerifyUsage(data []byte, want ExpectedUsage) (Usage, error) {
	var s SignedUsage
	if err := decodeStrict(MaxUsageSize, data, &s); err != nil {
		return Usage{}, err
	}
	if err := s.Validate(); err != nil {
		return Usage{}, err
	}
	if err := validateHMAC(s.HMAC); err != nil {
		return Usage{}, err
	}
	key, err := v.key(s.KeyVersion)
	if err != nil {
		return Usage{}, err
	}
	sum, err := key.macUsage(s.Usage)
	if err != nil {
		return Usage{}, err
	}
	if !hmac.Equal([]byte(s.HMAC), []byte(sum)) {
		return Usage{}, ErrBadSignature
	}
	if s.StorageProxyID != want.StorageProxyID || s.Volume != want.Volume {
		return Usage{}, fmt.Errorf("%w: usage of %s on %q, expected %s on %q", ErrTargetMismatch, s.StorageProxyID, s.Volume, want.StorageProxyID, want.Volume)
	}
	return s.Usage, nil
}
