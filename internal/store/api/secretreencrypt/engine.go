package secretreencryptstore

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/secret"
	"github.com/lablup/backend.ai/internal/domain/secretreencrypt"
	"github.com/lablup/backend.ai/internal/store/api/secretreencrypt/internal/sqlgen"
)

// chunkSize is the number of rows one transaction of a pass reads and writes.
const chunkSize = 500

// engine is the work of a pass on one database handle: a transaction of the API server or the
// pool of the admin command. It asks no gate.
type engine struct {
	q       *sqlgen.Queries
	pool    *secret.Pool
	targets []target
}

func newEngine(pool *secret.Pool) (*engine, error) {
	q := sqlgen.New()
	targets, err := newTargets(q, pool)
	if err != nil {
		return nil, err
	}
	return &engine{q: q, pool: pool, targets: targets}, nil
}

// chunk is the outcome of one chunk of one column. A chunk shorter than chunkSize is the last
// of its column.
type chunk struct {
	scanned     int
	reencrypted int
	last        uuid.UUID
}

func (c chunk) done() bool { return c.scanned < chunkSize }

// reencryptChunk encrypts again the values of the chunk of t that follows `after`. A row that
// changed after the read is left as it is. A value that does not decrypt stops the chunk with
// an error that names the column and the row, never the value. In the API server the chunk is
// one savepoint, so the rows it wrote before the error are rolled back; the Runner writes each
// row on its own, so they stay. Either way every stored value is valid and a new pass continues.
func (e *engine) reencryptChunk(ctx context.Context, db sqlgen.DBTX, t target, after uuid.UUID) (chunk, error) {
	rows, err := t.list(ctx, db, after, chunkSize)
	if err != nil {
		return chunk{}, fmt.Errorf("read %s: %w", t.name(), err)
	}
	c := chunk{scanned: len(rows), last: after}
	for _, r := range rows {
		c.last = r.id
		plain, err := t.column().DecryptFor(ctx, r.id, r.value)
		if err != nil {
			return chunk{}, errcode.NewSystem(secretreencrypt.ErrorDomain, errcode.Update, errcode.Internal).
				WithMsg(fmt.Sprintf("the value of %s of the row %s cannot be decrypted", t.name(), r.id)).Wrap(err)
		}
		next, err := t.column().EncryptFor(ctx, r.id, plain)
		if err != nil {
			return chunk{}, errcode.NewSystem(secretreencrypt.ErrorDomain, errcode.Update, errcode.Internal).
				WithMsg(fmt.Sprintf("the value of %s of the row %s cannot be encrypted", t.name(), r.id)).Wrap(err)
		}
		if next == r.value {
			continue
		}
		written, err := t.replace(ctx, db, swap{id: r.id, prev: r.value, next: next})
		if err != nil {
			return chunk{}, fmt.Errorf("write %s: %w", t.name(), err)
		}
		if written {
			c.reencrypted++
		}
	}
	return c, nil
}

// status counts the stored values of every column per provider and key id.
func (e *engine) status(ctx context.Context, db sqlgen.DBTX) (secretreencrypt.Status, error) {
	tally := secretreencrypt.NewTally()
	for _, t := range e.targets {
		after := uuid.Nil
		for {
			rows, err := t.list(ctx, db, after, chunkSize)
			if err != nil {
				return secretreencrypt.Status{}, fmt.Errorf("read %s: %w", t.name(), err)
			}
			for _, r := range rows {
				k, err := classify(r.value)
				if err != nil {
					return secretreencrypt.Status{}, errcode.NewSystem(secretreencrypt.ErrorDomain, errcode.Read, errcode.Internal).
						WithMsg(fmt.Sprintf("the value of %s of the row %s is not in the stored form", t.name(), r.id)).Wrap(err)
				}
				tally.Add(t.name(), k.provider, k.keyID)
				after = r.id
			}
			if len(rows) < chunkSize {
				break
			}
		}
	}
	return secretreencrypt.Status{WriteProvider: string(e.pool.WriteProvider()), Counts: tally.Counts()}, nil
}

// keyRef is the provider and the key id a stored value names.
type keyRef struct {
	provider string
	keyID    string
}

// classify returns the key a stored value names: a value with no marker is plaintext and has no
// key id. The error holds no plaintext of an encrypted value.
func classify(stored string) (keyRef, error) {
	v, err := secret.ParseValue(stored)
	if err != nil {
		return keyRef{}, err
	}
	e, ok := v.Encrypted()
	if !ok {
		return keyRef{provider: secretreencrypt.ProviderPlain}, nil
	}
	return keyRef{provider: string(e.Provider), keyID: string(e.WrappedKey.KeyID)}, nil
}
