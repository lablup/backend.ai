package workerstorageproxy

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/secret"
	"github.com/lablup/backend.ai/internal/domain/storageproxy"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	"github.com/lablup/backend.ai/internal/store/common/schema"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/storageproxy/internal/sqlgen"
)

// Store reads the worker keys of the Storage Proxies. Build it with New.
type Store struct {
	pool *pgxpool.Pool
	q    *sqlgen.Queries
	col  *secretcol.Column
}

// New returns a Store on the primary pool. secrets holds the key encryption keys of the worker
// config.
func New(pool *pgxpool.Pool, secrets *secret.Pool) (*Store, error) {
	if pool == nil {
		return nil, errors.New("worker storage proxy store: pool is required")
	}
	col, err := secretcol.New(secrets, schema.StorageProxyWorkerKeysEncryptedKey)
	if err != nil {
		return nil, fmt.Errorf("worker storage proxy store: %w", err)
	}
	return &Store{pool: pool, q: sqlgen.New(), col: col}, nil
}

// WorkerKeys returns the keys of the Storage Proxy, one per version in the order of the version.
func (s *Store) WorkerKeys(ctx context.Context, proxy uuid.UUID) ([]storageproxy.Key, error) {
	rows, err := s.q.WorkerKeys(ctx, s.pool, proxy)
	if err != nil {
		return nil, fmt.Errorf("read the worker keys of the storage proxy %s: %w", proxy, err)
	}
	keys := make([]storageproxy.Key, 0, len(rows))
	for _, r := range rows {
		v, err := secret.ParseValue(r.EncryptedKey)
		if err != nil {
			return nil, fmt.Errorf("read the worker key %d of the storage proxy %s: %w", r.Version, proxy, err)
		}
		if _, ok := v.Encrypted(); !ok {
			return nil, fmt.Errorf("the worker key %d of the storage proxy %s is not encrypted", r.Version, proxy)
		}
		plain, err := s.col.Decrypt(ctx, r.EncryptedKey)
		if err != nil {
			return nil, fmt.Errorf("decrypt the worker key %d of the storage proxy %s: %w", r.Version, proxy, err)
		}
		raw, err := base64.StdEncoding.DecodeString(plain)
		if err != nil {
			return nil, fmt.Errorf("the worker key %d of the storage proxy %s is not base64", r.Version, proxy)
		}
		k, err := storageproxy.NewKey(int(r.Version), raw)
		if err != nil {
			return nil, fmt.Errorf("the worker key %d of the storage proxy %s: %w", r.Version, proxy, err)
		}
		keys = append(keys, k)
	}
	return keys, nil
}

// KeyVersion is a version of a worker key, with no key.
type KeyVersion struct {
	StorageProxyID uuid.UUID
	Version        int32
	CreatedAt      time.Time
}

// WorkerKeyVersions returns the versions of the worker keys of the Storage Proxy, or of every
// Storage Proxy when proxy is uuid.Nil, and never a key.
func (s *Store) WorkerKeyVersions(ctx context.Context, proxy uuid.UUID) ([]KeyVersion, error) {
	filter := uuid.NullUUID{UUID: proxy, Valid: proxy != uuid.Nil}
	rows, err := s.q.WorkerKeyVersions(ctx, s.pool, filter)
	if err != nil {
		return nil, fmt.Errorf("read the versions of the worker keys: %w", err)
	}
	out := make([]KeyVersion, 0, len(rows))
	for _, r := range rows {
		out = append(out, KeyVersion{StorageProxyID: r.StorageProxyID, Version: r.Version, CreatedAt: r.CreatedAt.Time})
	}
	return out, nil
}

// InsertWorkerKey stores the key of the version, base64 encoded and encrypted under the write
// provider of the pool. It returns false when the version exists.
func (s *Store) InsertWorkerKey(ctx context.Context, proxy uuid.UUID, version int32, key []byte) (bool, error) {
	stored, err := s.col.Encrypt(ctx, base64.StdEncoding.EncodeToString(key))
	if err != nil {
		return false, fmt.Errorf("encrypt the worker key: %w", err)
	}
	n, err := s.q.InsertWorkerKey(ctx, s.pool, sqlgen.InsertWorkerKeyParams{StorageProxyID: proxy, Version: version, EncryptedKey: stored})
	if err != nil {
		return false, fmt.Errorf("store the worker key %d of the storage proxy %s: %w", version, proxy, err)
	}
	return n == 1, nil
}

// Attempts returns the attempt state of the operations of ids that have one.
func (s *Store) Attempts(ctx context.Context, ids []string) (map[string]vfolder.Attempt, error) {
	rows, err := s.q.Attempts(ctx, s.pool, sqlgen.AttemptsParams{ExternalKind: vfolder.ObjectKind, ExternalIds: ids})
	if err != nil {
		return nil, fmt.Errorf("read the attempts of %d operations: %w", len(ids), err)
	}
	out := make(map[string]vfolder.Attempt, len(rows))
	for _, r := range rows {
		out[r.ExternalID] = vfolder.Attempt{
			Number: int(r.Attempt), ExpiresAt: r.ExpiresAt.Time, Dead: r.Dead, Unconfirmed: r.Unconfirmed,
			Failures: int(r.Failures), NextAt: r.NextAt.Time,
		}
	}
	return out, nil
}

func nextAt(a vfolder.Attempt) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: a.NextAt, Valid: !a.NextAt.IsZero()}
}

// StartAttempt writes the first state of an attempt, with its expiry. It wins, and returns true, when
// the operation has no attempt state or the one it has is of an older attempt (N when a is N+1); then
// of two writers of one attempt only one wins. It returns false when the stored attempt is a or newer:
// the caller reads the row and goes on with the expiry stored. It is an error when the operation has no
// runtime object: the operation is registered before it is requested.
func (s *Store) StartAttempt(ctx context.Context, id string, a vfolder.Attempt) (bool, error) {
	n, err := s.q.StartAttempt(ctx, s.pool, sqlgen.StartAttemptParams{
		Attempt: int32(a.Number), ExpiresAt: pgtype.Timestamptz{Time: a.ExpiresAt, Valid: true}, Dead: a.Dead,
		Unconfirmed: a.Unconfirmed, Failures: int32(a.Failures), NextAt: nextAt(a), ExternalKind: vfolder.ObjectKind, ExternalID: id,
	})
	if err != nil {
		return false, fmt.Errorf("start the attempt %d of %s: %w", a.Number, id, err)
	}
	if n == 1 {
		return true, nil
	}
	if err := s.registered(ctx, id, a.Number); err != nil {
		return false, err
	}
	return false, nil
}

// SaveAttempt updates the state of the attempt the row holds: the dead mark, the confirmation, the
// failures and the next time. The expiry never changes, a dead mark is never cleared and the failures
// and the next time never go down, so an update made from an older read cannot undo a newer one. A
// row of another attempt is kept as it is and is not an error. It is an error when the operation has no attempt state.
func (s *Store) SaveAttempt(ctx context.Context, id string, a vfolder.Attempt) error {
	n, err := s.q.SaveAttempt(ctx, s.pool, sqlgen.SaveAttemptParams{
		Dead: a.Dead, Unconfirmed: a.Unconfirmed, Failures: int32(a.Failures), NextAt: nextAt(a),
		ExternalKind: vfolder.ObjectKind, ExternalID: id, Attempt: int32(a.Number),
	})
	if err != nil {
		return fmt.Errorf("save the attempt %d of %s: %w", a.Number, id, err)
	}
	if n == 1 {
		return nil
	}
	return s.registered(ctx, id, a.Number)
}

// ConfirmAttempt marks the attempt answered by the Storage Proxy. A dead attempt, and a row of
// another attempt, are left as they are. It is an error when the operation has no attempt state.
func (s *Store) ConfirmAttempt(ctx context.Context, id string, attempt int) error {
	n, err := s.q.ConfirmAttempt(ctx, s.pool, sqlgen.ConfirmAttemptParams{ExternalKind: vfolder.ObjectKind, ExternalID: id, Attempt: int32(attempt)})
	if err != nil {
		return fmt.Errorf("confirm the attempt %d of %s: %w", attempt, id, err)
	}
	if n == 1 {
		return nil
	}
	return s.registered(ctx, id, attempt)
}

// registered is an error when the operation has no attempt state, which is the case of an operation
// that is not registered.
func (s *Store) registered(ctx context.Context, id string, attempt int) error {
	kept, err := s.Attempts(ctx, []string{id})
	if err != nil {
		return err
	}
	if _, ok := kept[id]; !ok {
		return fmt.Errorf("write the attempt %d of %s: the operation has no attempt state, or is not registered", attempt, id)
	}
	return nil
}
