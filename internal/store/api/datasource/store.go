package datasourcestore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/datasource"
	datasourceentity "github.com/lablup/backend.ai/internal/domain/entity/datasource"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/secret"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/datasource/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/schema"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
)

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	Pools     *db.Pools
	Gate      *rbacstore.Gate
	Audit     audit.Recorder
	Graph     *graph.Writer
	Positions *writepos.Recorder
	// Secrets encrypts and decrypts the secret column.
	Secrets *secret.Pool
	// Kinds checks a write against the data source plugins.
	Kinds datasource.Kinds
}

// Store reads and creates the data sources. Build it with New.
type Store struct {
	env    pipeline.Env
	std    standard.Env
	q      *sqlgen.Queries
	secret *secretcol.Column
	kinds  datasource.Kinds
	rows   sourceRows
	public publicRows
	links  linkRows
}

// New returns the Store.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("data source store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("data source store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("data source store: Audit is required")
	case d.Graph == nil:
		return nil, errors.New("data source store: Graph is required")
	case d.Positions == nil:
		return nil, errors.New("data source store: Positions is required")
	case d.Secrets == nil:
		return nil, errors.New("data source store: Secrets is required")
	case d.Kinds == nil:
		return nil, errors.New("data source store: Kinds is required")
	}
	col, err := secretcol.New(d.Secrets, schema.DataSourcesSecret)
	if err != nil {
		return nil, fmt.Errorf("data source store: %w", err)
	}
	env := pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions}
	s := &Store{env: env, std: standard.Env{Pipeline: env, Graph: d.Graph}, q: sqlgen.New(), secret: col, kinds: d.Kinds}
	if s.rows, err = newSourceRows(s); err != nil {
		return nil, fmt.Errorf("data source store: %w", err)
	}
	if s.public, err = newPublicRows(); err != nil {
		return nil, fmt.Errorf("data source store: %w", err)
	}
	if s.links, err = newLinkRows(s); err != nil {
		return nil, fmt.Errorf("data source store: %w", err)
	}
	return s, nil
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
	return pipeline.WriteAsWorker(ctx, s.env, createDefault{s: s, params: sqlgen.InsertDefaultDataSourceParams{
		Name: b.Name, Signal: string(b.Signal), Kind: b.Kind, Config: b.Config, Secret: stored,
	}})
}

// createDefault is the write of EnsureDefault.
type createDefault struct {
	s      *Store
	params sqlgen.InsertDefaultDataSourceParams
}

func (w createDefault) Write(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := w.s.q.InsertDefaultDataSource(ctx, tx, w.params)
	if err != nil {
		return false, db.TranslateError(err, datasourceentity.Kind{}.Type(), errcode.Create)
	}
	return n > 0, nil
}

// Default returns the default data source of signal, and false when there is none. A secret that
// cannot be read is a *datasource.SecretError with true.
func (s *Store) Default(ctx context.Context, signal datasource.Signal) (datasource.Connection, bool, error) {
	rows, err := pipeline.ReadPublic(ctx, s.env, readDefault{s: s, signal: signal})
	if err != nil {
		return datasource.Connection{}, false, err
	}
	if len(rows) == 0 {
		return datasource.Connection{}, false, nil
	}
	return s.connection(ctx, rows[0])
}

// Connection returns the data source of id with its secret, and false when there is none. A secret
// that cannot be read is a *datasource.SecretError with true. It asks no gate: the caller decided
// what it queries.
func (s *Store) Connection(ctx context.Context, id datasourceentity.DataSourceID) (datasource.Connection, bool, error) {
	rows, err := pipeline.ReadPublic(ctx, s.env, readConnection{s: s, id: id})
	if err != nil {
		return datasource.Connection{}, false, err
	}
	if len(rows) == 0 {
		return datasource.Connection{}, false, nil
	}
	return s.connection(ctx, sqlgen.GetDefaultDataSourceRow(rows[0]))
}

// connection decrypts the secret of a row.
func (s *Store) connection(ctx context.Context, r sqlgen.GetDefaultDataSourceRow) (datasource.Connection, bool, error) {
	conn := datasource.Connection{ID: r.ID, Name: r.Name, Kind: r.Kind, Config: r.Config}
	if r.Secret.Valid {
		plain, err := s.secret.Decrypt(ctx, r.Secret.String)
		if err != nil {
			return conn, true, &datasource.SecretError{Name: r.Name, Err: err}
		}
		conn.Secret = json.RawMessage(plain)
	}
	return conn, true, nil
}

// readDefault is the read of Default, on the primary so that a change applies to the next query.
type readDefault struct {
	s      *Store
	signal datasource.Signal
}

func (readDefault) Operation() rbac.Operation {
	return rbac.Operation{
		EntityType: datasourceentity.Kind{}.Type(), Permission: rbac.PermissionRead, ActionName: "read_default_data_source", CodeOperation: errcode.Read,
	}
}

func (readDefault) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r readDefault) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Public) ([]sqlgen.GetDefaultDataSourceRow, error) {
	rows, err := r.s.q.GetDefaultDataSource(ctx, tx, string(r.signal))
	if err != nil {
		return nil, db.TranslateError(err, datasourceentity.Kind{}.Type(), errcode.Read)
	}
	return rows, nil
}

// readConnection is the read of Connection, on the primary like readDefault.
type readConnection struct {
	s  *Store
	id datasourceentity.DataSourceID
}

func (readConnection) Operation() rbac.Operation {
	return rbac.Operation{
		EntityType: datasourceentity.Kind{}.Type(), Permission: rbac.PermissionRead, ActionName: "read_data_source_connection", CodeOperation: errcode.Read,
	}
}

func (readConnection) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r readConnection) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Public) ([]sqlgen.GetDataSourceConnectionRow, error) {
	rows, err := r.s.q.GetDataSourceConnection(ctx, tx, r.id)
	if err != nil {
		return nil, db.TranslateError(err, datasourceentity.Kind{}.Type(), errcode.Read)
	}
	return rows, nil
}
