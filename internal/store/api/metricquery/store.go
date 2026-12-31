package metricquerystore

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/agentmetric"
	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/entity"
	datasourceentity "github.com/lablup/backend.ai/internal/domain/entity/datasource"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metric"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/sessionmetric"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/metricquery/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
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
	// Sources reads the data source a decision chose.
	Sources DataSources
	// CandidatePage is the sessions one statement reads and one decision takes. Zero means
	// DefaultCandidatePage.
	CandidatePage int
}

// DefaultCandidatePage is the default of Deps.CandidatePage.
const DefaultCandidatePage = 1000

// Store decides the queries of session and node metrics. Build it with New.
type Store struct {
	env     pipeline.Env
	sources DataSources
	q       *sqlgen.Queries
	page    int
}

// New returns the Store.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pipeline.Pools == nil:
		return nil, errors.New("metric query store: Pools is required")
	case d.Pipeline.Gate == nil:
		return nil, errors.New("metric query store: Gate is required")
	case d.Sources == nil:
		return nil, errors.New("metric query store: Sources is required")
	}
	if d.CandidatePage <= 0 {
		d.CandidatePage = DefaultCandidatePage
	}
	return &Store{env: d.Pipeline, sources: d.Sources, q: sqlgen.New(), page: d.CandidatePage}, nil
}

// choice is the data source a request of the metrics of kind names, nil for none.
type choice struct {
	kind  entity.Type
	asked *datasourceentity.DataSourceID
}

// noPages lists no candidate.
type noPages struct{}

func (noPages) Next(context.Context, pgx.Tx, int) ([]entity.RuntimeID, error) { return nil, nil }

// noCandidates are the candidates of a query that is not narrowed: a refused requirement then
// reaches Read with nothing readable.
func noCandidates(op rbac.BulkOp) pipeline.Candidates {
	return pipeline.Candidates{Op: op, Pages: noPages{}, PageSize: 1, MaxAllowed: 1, MaxDecided: 1}
}

// nodeSources are the data sources the nodes of a scope are linked to, the nil id for a node
// with none, and the choice of the request.
type nodeSources struct {
	choice choice
	linked []datasourceentity.DataSourceID
}

// ofNodes returns the one data source of the nodes of a scope. A scope with no node has the
// default one.
func (s *Store) ofNodes(ctx context.Context, tx pgx.Tx, n nodeSources) (datasourceentity.DataSourceID, error) {
	var none datasourceentity.DataSourceID
	var found []datasourceentity.DataSourceID
	unlinked := len(n.linked) == 0
	for _, id := range n.linked {
		if id == none {
			unlinked = true
			continue
		}
		found = append(found, id)
	}
	if unlinked {
		def, err := s.defaultSource(ctx, tx, n.choice.kind)
		if err != nil {
			return none, err
		}
		found = append(found, def)
	}
	for _, id := range found[1:] {
		if id != found[0] {
			return none, metric.Invalid(n.choice.kind, "the nodes of the scope send to more than one data source: query one node at a time")
		}
	}
	if n.choice.asked != nil && *n.choice.asked != found[0] {
		return none, metric.Invalid(n.choice.kind, "the nodes of the scope send to another data source: leave the data source out")
	}
	return found[0], nil
}

// chosen returns the data source of the request, or the default one.
func (s *Store) chosen(ctx context.Context, tx pgx.Tx, c choice) (datasourceentity.DataSourceID, error) {
	if c.asked == nil {
		return s.defaultSource(ctx, tx, c.kind)
	}
	ok, err := s.q.MetricSourceExists(ctx, tx, *c.asked)
	if err != nil {
		return *c.asked, translate(err, c.kind)
	}
	if !ok {
		return *c.asked, metric.DataSourceNotFound(c.kind)
	}
	return *c.asked, nil
}

func (s *Store) defaultSource(ctx context.Context, tx pgx.Tx, kind entity.Type) (datasourceentity.DataSourceID, error) {
	var none datasourceentity.DataSourceID
	ids, err := s.q.DefaultSource(ctx, tx)
	if err != nil {
		return none, translate(err, kind)
	}
	if len(ids) == 0 {
		return none, metric.NoStore(nil)
	}
	return ids[0], nil
}

// sessionDecision and agentDecision are the answers of the decisions.
type (
	sessionDecision = datasource.Decided[sessionmetric.Grant]
	agentDecision   = datasource.Decided[agentmetric.Grant]
)

// sessionSource adds the data source of g, read in tx, to the decision.
func (s *Store) sessionSource(ctx context.Context, tx pgx.Tx, g sessionmetric.Grant) (sessionDecision, error) {
	source, err := s.source(ctx, tx, g.DataSource)
	return sessionDecision{Grant: g, Source: source}, err
}

// agentSource is sessionSource for a decision of agent metrics.
func (s *Store) agentSource(ctx context.Context, tx pgx.Tx, g agentmetric.Grant) (agentDecision, error) {
	source, err := s.source(ctx, tx, g.DataSource)
	return agentDecision{Grant: g, Source: source}, err
}

// source reads the connection of the data source the decision chose. One that is not there, or
// whose secret cannot be read, is the Err of the Source and not an error of the read.
func (s *Store) source(ctx context.Context, tx pgx.Tx, id datasourceentity.DataSourceID) (datasource.Source, error) {
	conn, found, err := s.sources.ConnectionIn(ctx, tx, id)
	switch {
	case err != nil && !found:
		return datasource.Source{}, err
	case err != nil || !found:
		return datasource.Source{Err: metric.NoStore(err)}, nil
	}
	return datasource.Source{Connection: conn}, nil
}

func translate(err error, kind entity.Type) error {
	return db.TranslateError(err, kind, errcode.Read)
}
