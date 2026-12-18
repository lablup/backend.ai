// Package secretcol encrypts and decrypts the value of a `secret` column with
// internal/domain/secret (BEP-1096, BEP-1065). The associated data of a value is
// `<table>.<column>` of the column, so a value copied to another column fails to decrypt. A
// column built with NewRowBound adds the id of the row (`<table>.<column>#<row id>`), so a
// value copied to another row fails to decrypt too.
// Both the API server stores and the worker stores use it; the store that owns the table
// builds one Column per secret column.
package secretcol

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/secret"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// Column is the encryption of one secret column. Build it with New.
type Column struct {
	pool *secret.Pool
	aad  string
	// rowBound is whether the associated data of a value has the id of its row.
	rowBound bool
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

// NewRowBound returns the Column of col whose values are tied to their row: use EncryptFor and
// DecryptFor with the id of the row. Encrypt and Decrypt fail for it.
func NewRowBound(pool *secret.Pool, col schema.Col[string]) (*Column, error) {
	c, err := New(pool, col)
	if err != nil {
		return nil, err
	}
	c.rowBound = true
	return c, nil
}

// RowBound reports whether the values of the column are tied to their row.
func (c *Column) RowBound() bool { return c.rowBound }

// ErrRowID is the error of Encrypt or Decrypt on a column that needs the id of the row.
var ErrRowID = errors.New("secretcol: the column is tied to its row, use EncryptFor and DecryptFor")

// EncryptFor is Encrypt for the row id. A column that is not row bound ignores id.
func (c *Column) EncryptFor(ctx context.Context, id uuid.UUID, plaintext string) (string, error) {
	return c.encrypt(ctx, c.aadFor(id), plaintext)
}

// DecryptFor is Decrypt for the row id. A column that is not row bound ignores id.
func (c *Column) DecryptFor(ctx context.Context, id uuid.UUID, stored string) (string, error) {
	return c.pool.DecryptStored(ctx, stored, c.aadFor(id))
}

func (c *Column) aadFor(id uuid.UUID) string {
	if !c.rowBound {
		return c.aad
	}
	return c.aad + "#" + id.String()
}

// AAD returns the associated data of the column, `<table>.<column>`.
func (c *Column) AAD() string { return c.aad }

// Encrypt returns the stored form of plaintext: encrypted under the write provider of the pool,
// or the plaintext form without one.
func (c *Column) Encrypt(ctx context.Context, plaintext string) (string, error) {
	if c.rowBound {
		return "", ErrRowID
	}
	return c.encrypt(ctx, c.aad, plaintext)
}

func (c *Column) encrypt(ctx context.Context, aad, plaintext string) (string, error) {
	v, err := c.pool.Encrypt(ctx, plaintext, aad)
	if err != nil {
		return "", err
	}
	return v.Serialize(), nil
}

// Decrypt returns the plaintext of a stored value. A value without the encryption marker is
// legacy plaintext and is returned as it is.
func (c *Column) Decrypt(ctx context.Context, stored string) (string, error) {
	if c.rowBound {
		return "", ErrRowID
	}
	return c.pool.DecryptStored(ctx, stored, c.aad)
}
