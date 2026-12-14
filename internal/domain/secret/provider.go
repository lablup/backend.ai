package secret

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"strings"
)

// KeyProvider encrypts and decrypts through one source of key encryption keys. It decides
// which key id it writes under and how the data encryption key is wrapped; a stored value
// names only the provider that reads it.
type KeyProvider interface {
	Type() ProviderType
	// Encrypt and Decrypt take the associated data aad (`<table>.<column>` of the secret).
	Encrypt(ctx context.Context, plaintext, aad string) (Encrypted, error)
	Decrypt(ctx context.Context, data Encrypted, aad string) (string, error)
}

// ConfigProviderOptions is the `config-provider` section of the secret encryption config:
// the key encryption keys by id and the id new values are written under. A key is 32 random
// bytes in base64 (`openssl rand -base64 32`); the standard and the url-safe alphabets are
// both read.
type ConfigProviderOptions struct {
	ActiveKeyID string            `json:"active-key-id"`
	Keys        map[string]string `json:"keys"`
}

// String hides the key material: it lists the key ids only.
func (o ConfigProviderOptions) String() string {
	ids := make([]string, 0, len(o.Keys))
	for id := range o.Keys {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return "ConfigProviderOptions{active-key-id: " + o.ActiveKeyID + ", keys: [" + strings.Join(ids, " ") + "] (hidden)}"
}

// GoString is String.
func (o ConfigProviderOptions) GoString() string { return o.String() }

// LogValue is String, for slog.
func (o ConfigProviderOptions) LogValue() slog.Value { return slog.StringValue(o.String()) }

// ConfigProvider reads its key encryption keys from the config.
type ConfigProvider struct {
	keys   map[KeyID]keyEncryptionKey
	active KeyID
}

// NewConfigProvider checks the options and builds the provider: every key decodes to
// KeySize bytes, no id is empty and the active id is one of the keys.
func NewConfigProvider(o ConfigProviderOptions) (*ConfigProvider, error) {
	keys := make(map[KeyID]keyEncryptionKey, len(o.Keys))
	for id, material := range o.Keys {
		raw, err := decode(material)
		if err != nil {
			return nil, fmt.Errorf("%w: the key %q is not valid base64", ErrInvalidKeyMaterial, id)
		}
		k, err := newKeyEncryptionKey(KeyID(id), raw)
		if err != nil {
			return nil, err
		}
		keys[k.id] = k
	}
	if _, ok := keys[KeyID(o.ActiveKeyID)]; !ok {
		return nil, fmt.Errorf("%w: the active key id %q is not among the keys", ErrUnknownKeyID, o.ActiveKeyID)
	}
	return &ConfigProvider{keys: keys, active: KeyID(o.ActiveKeyID)}, nil
}

// String hides the key material.
func (p *ConfigProvider) String() string { return "ConfigProvider(active " + string(p.active) + ")" }

// GoString is String.
func (p *ConfigProvider) GoString() string { return p.String() }

// Type returns ProviderConfig.
func (p *ConfigProvider) Type() ProviderType { return ProviderConfig }

// Encrypt encrypts under a new data encryption key, wrapped by the active key.
func (p *ConfigProvider) Encrypt(_ context.Context, plaintext, aad string) (Encrypted, error) {
	dek, err := newDataKey()
	if err != nil {
		return Encrypted{}, err
	}
	s, err := seal(dek, []byte(plaintext), aad)
	if err != nil {
		return Encrypted{}, err
	}
	wrapped, err := p.keys[p.active].wrap(dek, aad)
	if err != nil {
		return Encrypted{}, err
	}
	return Encrypted{Provider: ProviderConfig, WrappedKey: wrapped, Nonce: s.nonce, Ciphertext: s.ciphertext}, nil
}

// Decrypt unwraps the data key with the key the value names, then decrypts the value.
func (p *ConfigProvider) Decrypt(_ context.Context, data Encrypted, aad string) (string, error) {
	k, ok := p.keys[data.WrappedKey.KeyID]
	if !ok {
		return "", fmt.Errorf("%w: %q", ErrUnknownKeyID, data.WrappedKey.KeyID)
	}
	dek, err := k.unwrap(data.WrappedKey, aad)
	if err != nil {
		return "", err
	}
	if len(dek) != KeySize {
		return "", fmt.Errorf("%w: the data key is %d bytes", ErrInvalidKeyMaterial, len(dek))
	}
	plaintext, err := unseal(dek, data.Nonce, data.Ciphertext, aad)
	if err != nil {
		return "", err
	}
	return string(plaintext), nil
}
