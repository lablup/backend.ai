package metricpresetcategorystore

import (
	"errors"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/metricpresetcategory"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/metricpresetcategory/internal/sqlgen"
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
}

// Store runs the operations of the metric preset category entity. Build it with New.
type Store struct {
	std      standard.Env
	rows     metricPresetCategoryRows
	graph    *graph.Writer
	public   entity.RuntimeID
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[metricpresetcategory.MetricPresetCategory]
	orders   search.OrderMap[metricpresetcategory.OrderField]
}

// New returns the Store. It builds the sqlc queries and the searcher of the table.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("metric preset category store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("metric preset category store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("metric preset category store: Audit is required")
	case d.Graph == nil:
		return nil, errors.New("metric preset category store: Graph is required")
	case d.Positions == nil:
		return nil, errors.New("metric preset category store: Positions is required")
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.MetricPresetCategories,
		Entity:    metricpresetcategory.Type(),
		ID:        schema.MetricPresetCategoriesID,
		CreatedAt: schema.MetricPresetCategoriesCreatedAt,
	})
	if err != nil {
		return nil, err
	}
	s := &Store{
		std:      standard.Env{Pipeline: pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions}, Graph: d.Graph},
		graph:    d.Graph,
		public:   d.Gate.PublicID(),
		q:        sqlgen.New(),
		spec:     spec,
		searcher: search.New(spec, scanner{}),
		orders: search.OrderMap[metricpresetcategory.OrderField]{
			metricpresetcategory.OrderCreatedAt: search.Col(schema.MetricPresetCategoriesCreatedAt),
			metricpresetcategory.OrderUpdatedAt: search.Col(schema.MetricPresetCategoriesUpdatedAt),
			metricpresetcategory.OrderName:      search.Col(schema.MetricPresetCategoriesName),
		},
	}
	s.rows = metricPresetCategoryRows{s: s}
	return s, nil
}
