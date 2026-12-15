package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"

	"github.com/lablup/backend.ai/internal/domain/secret"
)

// SecretEncryption is the `secret-encryption` section of the config (BEP-1065): which provider
// writes a new secret and the key encryption keys of the config provider. The zero value
// writes plaintext and decrypts nothing.
type SecretEncryption struct {
	// WriteProviderType is the provider new secrets are written through. Empty means plain.
	WriteProviderType secret.ProviderType `json:"write-provider-type"`
	// ConfigProvider holds the key encryption keys of the config provider; nil configures none.
	ConfigProvider *secret.ConfigProviderOptions `json:"config-provider"`
}

// pool builds the pool the stores encrypt and decrypt their secret columns through.
func (c SecretEncryption) pool() (*secret.Pool, error) {
	var providers []secret.KeyProvider
	if c.ConfigProvider != nil {
		p, err := secret.NewConfigProvider(*c.ConfigProvider)
		if err != nil {
			return nil, fmt.Errorf("config provider: %w", err)
		}
		providers = append(providers, p)
	}
	pool, err := secret.NewPool(providers, c.WriteProviderType)
	if err != nil {
		return nil, fmt.Errorf("secret encryption: %w", err)
	}
	return pool, nil
}

// readSecretEncryption reads the section from a JSON file. An unknown key is an error. A key
// cannot come from an environment variable, so the file is the source.
func readSecretEncryption(path string) (SecretEncryption, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return SecretEncryption{}, fmt.Errorf("read the secret encryption config: %w", err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var c SecretEncryption
	if err := dec.Decode(&c); err != nil {
		return SecretEncryption{}, fmt.Errorf("parse the secret encryption config %s: %w", path, err)
	}
	return c, nil
}
