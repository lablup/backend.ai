package secretcol

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"

	"github.com/lablup/backend.ai/internal/domain/secret"
)

// Config is the `secret-encryption` section of the config (BEP-1065), shared by the manager
// and the worker: which provider writes a new secret and the key encryption keys of the config
// provider. The zero value writes plaintext and decrypts nothing.
type Config struct {
	// WriteProviderType is the provider new secrets are written through. Empty means plain.
	WriteProviderType secret.ProviderType `json:"write-provider-type"`
	// ConfigProvider holds the key encryption keys of the config provider; nil configures none.
	ConfigProvider *secret.ConfigProviderOptions `json:"config-provider"`
}

// Pool builds the pool the stores encrypt and decrypt their secret columns through.
func (c Config) Pool() (*secret.Pool, error) {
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

// LogValue logs the write provider and the key ids; the key values are hidden.
func (c Config) LogValue() slog.Value {
	write := c.WriteProviderType
	if write == "" {
		write = secret.ProviderPlain
	}
	attrs := []slog.Attr{slog.String("write-provider", string(write))}
	if c.ConfigProvider != nil {
		attrs = append(attrs, slog.Any("config-provider", c.ConfigProvider.LogValue()))
	}
	return slog.GroupValue(attrs...)
}

// ReadConfig reads the section from a JSON file. An unknown key or a second value is an error.
// A key cannot come from an environment variable, so the file is the source.
func ReadConfig(path string) (Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("read the secret encryption config: %w", err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var c Config
	if err := dec.Decode(&c); err != nil {
		return Config{}, fmt.Errorf("parse the secret encryption config %s: %w", path, err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return Config{}, fmt.Errorf("parse the secret encryption config %s: %w", path, errors.New("text after the JSON value"))
	}
	return c, nil
}
