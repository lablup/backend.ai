package workerstorageproxy

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/secret"
	"github.com/lablup/backend.ai/internal/domain/storageproxy"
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
