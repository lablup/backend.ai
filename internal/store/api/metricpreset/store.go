package metricpresetstore

import (
	"errors"

	"github.com/lablup/backend.ai/internal/domain/metricpreset"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/metricpreset/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	Pools     *db.Pools
	Gate      *rbacstore.Gate
	Audit     audit.Recorder
	Graph     *graph.Writer
	Positions *writepos.Recorder
	// Queries checks a query template.
	Queries QueryChecker
}

// QueryChecker refuses a text that is not PromQL.
type QueryChecker interface {
	CheckQuery(expr string) error
}

// Store runs the operations of the metric preset entity. Build it with New.
type Store struct {
	std      standard.Env
	rows     metricPresetRows
	queries  QueryChecker
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[metricpreset.MetricPreset]
	orders   search.OrderMap[metricpreset.OrderField]
}

// New returns the Store. It builds the sqlc queries and the searcher of the table.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("metric preset store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("metric preset store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("metric preset store: Audit is required")
	case d.Graph == nil:
		return nil, errors.New("metric preset store: Graph is required")
	case d.Positions == nil:
		return nil, errors.New("metric preset store: Positions is required")
	case d.Queries == nil:
		return nil, errors.New("metric preset store: Queries is required")
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.MetricPresets,
		Entity:    metricpreset.Type(),
		ID:        schema.MetricPresetsID,
		CreatedAt: schema.MetricPresetsCreatedAt,
	})
	if err != nil {
		return nil, err
	}
	s := &Store{
		std:      standard.Env{Pipeline: pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions}, Graph: d.Graph},
		queries:  d.Queries,
		q:        sqlgen.New(),
		spec:     spec,
		searcher: search.New(spec, scanner{}),
		orders: search.OrderMap[metricpreset.OrderField]{
			metricpreset.OrderCreatedAt: search.Col(schema.MetricPresetsCreatedAt),
			metricpreset.OrderUpdatedAt: search.Col(schema.MetricPresetsUpdatedAt),
			metricpreset.OrderName:      search.Col(schema.MetricPresetsName),
			metricpreset.OrderRank:      search.Col(schema.MetricPresetsRank),
		},
	}
	s.rows = metricPresetRows{s: s}
	return s, nil
}
