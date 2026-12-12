package secret

import (
	"context"
	"fmt"
)

// Pool is the set of configured key providers and which one writes. A read goes to the
// provider the stored value names; a write goes to the write provider. Without one, a new
// value is stored as plaintext.
type Pool struct {
	providers map[ProviderType]KeyProvider
	writer    KeyProvider
}

// NewPool builds the pool. write is the provider type new values are written through;
// ProviderPlain stores them unencrypted.
func NewPool(providers []KeyProvider, write ProviderType) (*Pool, error) {
	byType := make(map[ProviderType]KeyProvider, len(providers))
	for _, p := range providers {
		if _, dup := byType[p.Type()]; dup {
			return nil, fmt.Errorf("%w: two key providers share the type %q", ErrMisconfigured, p.Type())
		}
		byType[p.Type()] = p
	}
	pool := &Pool{providers: byType}
	if write == ProviderPlain || write == "" {
		return pool, nil
	}
	w, ok := byType[write]
	if !ok {
		return nil, fmt.Errorf("%w: the write key provider %q is not configured", ErrMisconfigured, write)
	}
	pool.writer = w
	return pool, nil
}

// WriteProvider returns the provider type new values are written through.
func (p *Pool) WriteProvider() ProviderType {
	if p.writer == nil {
		return ProviderPlain
	}
	return p.writer.Type()
}

// Encrypt makes the stored value of plaintext. It is Plain without a write provider.
func (p *Pool) Encrypt(ctx context.Context, plaintext, aad string) (Value, error) {
	if p.writer == nil {
		return Plain(plaintext)
	}
	e, err := p.writer.Encrypt(ctx, plaintext, aad)
	if err != nil {
		return Value{}, err
	}
	return e.Value()
}

// Decrypt returns the plaintext of a stored value. A legacy plaintext value is returned as it is.
func (p *Pool) Decrypt(ctx context.Context, v Value, aad string) (string, error) {
	e, ok := v.Encrypted()
	if !ok {
		s, _ := v.Plaintext()
		return s, nil
	}
	provider, ok := p.providers[e.Provider]
	if !ok {
		return "", fmt.Errorf("%w: no provider of type %q is configured", ErrUnknownProvider, e.Provider)
	}
	return provider.Decrypt(ctx, e, aad)
}

// DecryptStored parses a stored string and decrypts it.
func (p *Pool) DecryptStored(ctx context.Context, stored, aad string) (string, error) {
	v, err := ParseValue(stored)
	if err != nil {
		return "", err
	}
	return p.Decrypt(ctx, v, aad)
}
