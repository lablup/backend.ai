package secret

import (
	"fmt"
)

// KeyProvider encrypts and decrypts through one source of key encryption keys. It decides
// which key id it writes under and how the data encryption key is wrapped; a stored value
// names only the provider that reads it.
type KeyProvider interface {
	Type() ProviderType
	Encrypt(plaintext, context string) (Encrypted, error)
	Decrypt(data Encrypted, context string) (string, error)
}

// ConfigProviderOptions is the `config-provider` section of the secret encryption config:
// the key encryption keys by id and the id new values are written under. A key is 32 random
// bytes in base64 (`openssl rand -base64 32`); the standard and the url-safe alphabets are
// both read.
type ConfigProviderOptions struct {
	ActiveKeyID string            `json:"active-key-id"`
	Keys        map[string]string `json:"keys"`
}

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

// Type returns ProviderConfig.
func (p *ConfigProvider) Type() ProviderType { return ProviderConfig }

// Encrypt encrypts under a new data encryption key, wrapped by the active key.
func (p *ConfigProvider) Encrypt(plaintext, context string) (Encrypted, error) {
	dek, err := newDataKey()
	if err != nil {
		return Encrypted{}, err
	}
	s, err := seal(dek, []byte(plaintext), context)
	if err != nil {
		return Encrypted{}, err
	}
	wrapped, err := p.keys[p.active].wrap(dek, context)
	if err != nil {
		return Encrypted{}, err
	}
	return Encrypted{Provider: ProviderConfig, WrappedKey: wrapped, Nonce: s.nonce, Ciphertext: s.ciphertext}, nil
}

// Decrypt unwraps the data key with the key the value names, then decrypts the value.
func (p *ConfigProvider) Decrypt(data Encrypted, context string) (string, error) {
	k, ok := p.keys[data.WrappedKey.KeyID]
	if !ok {
		return "", fmt.Errorf("%w: %q", ErrUnknownKeyID, data.WrappedKey.KeyID)
	}
	dek, err := k.unwrap(data.WrappedKey, context)
	if err != nil {
		return "", err
	}
	if len(dek) != KeySize {
		return "", fmt.Errorf("%w: the data key is %d bytes", ErrInvalidKeyMaterial, len(dek))
	}
	plaintext, err := unseal(dek, data.Nonce, data.Ciphertext, context)
	if err != nil {
		return "", err
	}
	return string(plaintext), nil
}
