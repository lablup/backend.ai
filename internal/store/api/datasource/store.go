// Package datasourcestore is the store of the data sources (BEP-1097) that the API server uses: the default data
// source of the startup and of the metric queries. A data source has no permission type, so no
// method asks a gate or records an audit entry, and each runs one statement on the primary pool.
//
//   - EnsureDefault creates the default data source of a signal when there is none. Processes
//     that run it at once create one.
//   - Default returns the default data source with its secret decrypted
//     (datasourceplugin.Reader).
//
// It imports internal/domain and internal/store/common.
package datasourcestore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/datasource"
	datasourceentity "github.com/lablup/backend.ai/internal/domain/entity/datasource"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/secret"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/datasource/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
)

// Store reads and creates the data sources. Build it with New.
type Store struct {
	pool   *pgxpool.Pool
	q      *sqlgen.Queries
	secret *secretcol.Column
}

// New returns the Store on the primary pool. secrets encrypts and decrypts the secret column.
func New(pool *pgxpool.Pool, secrets *secret.Pool) (*Store, error) {
	if pool == nil {
		return nil, errors.New("data source store: pool is required")
	}
	col, err := secretcol.New(secrets, schema.DataSourcesSecret)
	if err != nil {
		return nil, fmt.Errorf("data source store: %w", err)
	}
	return &Store{pool: pool, q: sqlgen.New(), secret: col}, nil
}

// EnsureDefault creates b as the default data source of its signal and reports whether it did. A
// signal that has a default data source, or a data source of the name of b, leaves the table as
// it is.
func (s *Store) EnsureDefault(ctx context.Context, b datasource.Bootstrap) (bool, error) {
	var stored pgtype.Text
	if b.Secret != nil {
		enc, err := s.secret.Encrypt(ctx, string(b.Secret))
		if err != nil {
			return false, err
		}
		stored = pgtype.Text{String: enc, Valid: true}
	}
	n, err := s.q.InsertDefaultDataSource(ctx, s.pool, sqlgen.InsertDefaultDataSourceParams{
		Name: b.Name, Signal: string(b.Signal), Kind: b.Kind, Config: b.Config, Secret: stored,
	})
	if err != nil {
		return false, db.TranslateError(err, datasourceentity.Kind{}.Type(), errcode.Create)
	}
	return n > 0, nil
}

// Default returns the default data source of signal, and false when there is none.
func (s *Store) Default(ctx context.Context, signal datasource.Signal) (datasource.Connection, bool, error) {
	rows, err := s.q.GetDefaultDataSource(ctx, s.pool, string(signal))
	if err != nil {
		return datasource.Connection{}, false, db.TranslateError(err, datasourceentity.Kind{}.Type(), errcode.Read)
	}
	if len(rows) == 0 {
		return datasource.Connection{}, false, nil
	}
	r := rows[0]
	conn := datasource.Connection{ID: r.ID, Name: r.Name, Kind: r.Kind, Config: r.Config}
	if r.Secret.Valid {
		plain, err := s.secret.Decrypt(ctx, r.Secret.String)
		if err != nil {
			return datasource.Connection{}, false, err
		}
		conn.Secret = json.RawMessage(plain)
	}
	return conn, true, nil
}
