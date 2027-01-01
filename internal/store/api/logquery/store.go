package logquerystore

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/entity"
	datasourceentity "github.com/lablup/backend.ai/internal/domain/entity/datasource"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/logquery"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/logquery/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/sessionpage"
)

// DataSources reads data sources in the transaction of a permission decision. The data source
// store implements it.
type DataSources interface {
	// ConnectionIn returns the data source of id with its secret, and false when there is none; an
	// error with true is a secret that cannot be read.
	ConnectionIn(ctx context.Context, tx pgx.Tx, id datasourceentity.DataSourceID) (datasource.Connection, bool, error)
}

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	// Pipeline runs the reads; a read needs no Audit and no Positions.
	Pipeline pipeline.Env
	// Sources reads the data sources.
	Sources DataSources
	// CandidatePage is the sessions one statement reads and one decision takes. Zero means
	// DefaultCandidatePage.
	CandidatePage int
}

// DefaultCandidatePage is the default of Deps.CandidatePage.
const DefaultCandidatePage = 1000

// Store decides the queries of session logs. Build it with New.
type Store struct {
	env      pipeline.Env
	sources  DataSources
	q        *sqlgen.Queries
	sessions sessionpage.Lister
	page     int
}

// New returns the Store.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pipeline.Pools == nil:
		return nil, errors.New("log query store: Pools is required")
	case d.Pipeline.Gate == nil:
		return nil, errors.New("log query store: Gate is required")
	case d.Sources == nil:
		return nil, errors.New("log query store: Sources is required")
	}
	if d.CandidatePage <= 0 {
		d.CandidatePage = DefaultCandidatePage
	}
	return &Store{env: d.Pipeline, sources: d.Sources, q: sqlgen.New(), sessions: sessionpage.NewLister(), page: d.CandidatePage}, nil
}

// logSources reads every log data source with its connection. One whose secret cannot be read is
// the Err of its Source and not an error of the read.
func (s *Store) logSources(ctx context.Context, tx pgx.Tx) ([]datasource.Source, error) {
	ids, err := s.q.LogSources(ctx, tx)
	if err != nil {
		return nil, translate(err)
	}
	var out []datasource.Source
	for _, id := range ids {
		conn, found, err := s.sources.ConnectionIn(ctx, tx, id)
		switch {
		case err != nil && !found:
			return nil, err
		case err != nil || !found:
			out = append(out, datasource.Source{Err: logquery.NoStore(err)})
		default:
			out = append(out, datasource.Source{Connection: conn})
		}
	}
	return out, nil
}

func translate(err error) error {
	return db.TranslateError(err, entity.SessionKind{}.Type(), errcode.Read)
}
