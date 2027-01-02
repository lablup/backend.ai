package workerdatasource

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/domain/secret"
	"github.com/lablup/backend.ai/internal/store/common/schema"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/datasource/internal/sqlgen"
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
		return nil, errors.New("worker data source store: pool is required")
	}
	col, err := secretcol.New(secrets, schema.DataSourcesSecret)
	if err != nil {
		return nil, fmt.Errorf("worker data source store: %w", err)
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
		return false, fmt.Errorf("insert the default data source: %w", err)
	}
	return n > 0, nil
}

// NodeLinks returns the data source of signal of each node of the execution environment that has
// one, in the order of the agent names. A secret that cannot be read is a *datasource.SecretError.
func (s *Store) NodeLinks(ctx context.Context, environment entity.ExecutionEnvironmentID, signal datasource.Signal) ([]datasource.NodeLink, error) {
	rows, err := s.q.ListNodeDataSources(ctx, s.pool, sqlgen.ListNodeDataSourcesParams{Signal: string(signal), EnvironmentID: environment})
	if err != nil {
		return nil, fmt.Errorf("read the data sources of the nodes: %w", err)
	}
	out := make([]datasource.NodeLink, 0, len(rows))
	for _, r := range rows {
		node, ok := strings.CutPrefix(r.AgentName, executionenvironment.ClusterAgentName(r.EnvironmentName, ""))
		if !ok {
			continue
		}
		conn := datasource.Connection{ID: r.ID, Name: r.Name, Kind: r.Kind, Config: r.Config}
		if r.Secret.Valid {
			plain, err := s.secret.Decrypt(ctx, r.Secret.String)
			if err != nil {
				return nil, &datasource.SecretError{Name: r.Name, Err: err}
			}
			conn.Secret = json.RawMessage(plain)
		}
		out = append(out, datasource.NodeLink{Node: node, Source: conn})
	}
	return out, nil
}

// Default returns the default data source of signal, and false when there is none. A secret that
// cannot be read is a *datasource.SecretError with true.
func (s *Store) Default(ctx context.Context, signal datasource.Signal) (datasource.Connection, bool, error) {
	rows, err := s.q.GetDefaultDataSource(ctx, s.pool, string(signal))
	if err != nil {
		return datasource.Connection{}, false, fmt.Errorf("read the default data source: %w", err)
	}
	if len(rows) == 0 {
		return datasource.Connection{}, false, nil
	}
	r := rows[0]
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
