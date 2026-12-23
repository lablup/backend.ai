package metricquerystore

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	datasourceentity "github.com/lablup/backend.ai/internal/domain/entity/datasource"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metric"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/metricquery/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	// Pipeline runs the reads; a read needs no Audit and no Positions.
	Pipeline pipeline.Env
	// CandidatePage is the sessions one statement reads and one decision takes. Zero means
	// DefaultCandidatePage.
	CandidatePage int
}

// DefaultCandidatePage is the default of Deps.CandidatePage.
const DefaultCandidatePage = 1000

// Store decides the queries of session and node metrics. Build it with New.
type Store struct {
	env  pipeline.Env
	q    *sqlgen.Queries
	page int
}

// New returns the Store.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pipeline.Pools == nil:
		return nil, errors.New("metric query store: Pools is required")
	case d.Pipeline.Gate == nil:
		return nil, errors.New("metric query store: Gate is required")
	}
	if d.CandidatePage <= 0 {
		d.CandidatePage = DefaultCandidatePage
	}
	return &Store{env: d.Pipeline, q: sqlgen.New(), page: d.CandidatePage}, nil
}

// choice is the data source a request of the metrics of kind names, nil for none.
type choice struct {
	kind  entity.Type
	asked *datasourceentity.DataSourceID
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

func translate(err error, kind entity.Type) error {
	return db.TranslateError(err, kind, errcode.Read)
}
