// Package secretcol encrypts and decrypts the value of a `secret` column with
// internal/domain/secret (BEP-1096, BEP-1065). The associated data of a value is
// `<table>.<column>` of the column, so a value copied to another column fails to decrypt.
// Both the API server stores and the worker stores use it; the store that owns the table
// builds one Column per secret column.
package secretcol

import (
	"context"
	"errors"

	"github.com/lablup/backend.ai/internal/domain/secret"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// Column is the encryption of one secret column. Build it with New.
type Column struct {
	pool *secret.Pool
	aad  string
}

// New returns the Column of col, which holds the stored form of a value (a text column).
func New(pool *secret.Pool, col schema.Col[string]) (*Column, error) {
	if pool == nil {
		return nil, errors.New("secretcol: the pool is required")
	}
	if col == "" {
		return nil, errors.New("secretcol: the column is required")
	}
	return &Column{pool: pool, aad: string(col)}, nil
}

// AAD returns the associated data of the column, `<table>.<column>`.
func (c *Column) AAD() string { return c.aad }

// Encrypt returns the stored form of plaintext: encrypted under the write provider of the pool,
// or the plaintext form without one.
func (c *Column) Encrypt(ctx context.Context, plaintext string) (string, error) {
	v, err := c.pool.Encrypt(ctx, plaintext, c.aad)
	if err != nil {
		return "", err
	}
	return v.Serialize(), nil
}

// Decrypt returns the plaintext of a stored value. A value without the encryption marker is
// legacy plaintext and is returned as it is.
func (c *Column) Decrypt(ctx context.Context, stored string) (string, error) {
	return c.pool.DecryptStored(ctx, stored, c.aad)
}
