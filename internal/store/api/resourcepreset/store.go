package resourcepresetstore

import (
	"errors"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/resourcepreset"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/resourcepreset/internal/sqlgen"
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

// Store runs the operations of the resource preset entity. Build it with New.
type Store struct {
	std      standard.Env
	rows     resourcePresetRows
	graph    *graph.Writer
	public   entity.RuntimeID
	global   entity.RuntimeID
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[resourcepreset.ResourcePreset]
	orders   search.OrderMap[resourcepreset.OrderField]
	filters  search.FilterSpec[resourcepreset.Filter]
}

// New returns the Store. It builds the sqlc queries and the searcher of the table.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("resource preset store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("resource preset store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("resource preset store: Audit is required")
	case d.Graph == nil:
		return nil, errors.New("resource preset store: Graph is required")
	case d.Positions == nil:
		return nil, errors.New("resource preset store: Positions is required")
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.ResourcePresets,
		Entity:    resourcepreset.Type(),
		ID:        schema.ResourcePresetsID,
		CreatedAt: schema.ResourcePresetsCreatedAt,
		Scopes:    map[entity.Type]schema.AnyCol{entity.ResourceGroupKind{}.Type(): schema.ResourcePresetsResourceGroupID},
	})
	if err != nil {
		return nil, err
	}
	s := &Store{
		std:      standard.Env{Pipeline: pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions}, Graph: d.Graph},
		graph:    d.Graph,
		public:   d.Gate.PublicID(),
		global:   d.Gate.GlobalID(),
		q:        sqlgen.New(),
		spec:     spec,
		searcher: search.New(spec, scanner{}),
		filters:  newFilters(),
		orders: search.OrderMap[resourcepreset.OrderField]{
			resourcepreset.OrderCreatedAt: search.Col(schema.ResourcePresetsCreatedAt),
			resourcepreset.OrderName:      search.Col(schema.ResourcePresetsName),
		},
	}
	s.rows = resourcePresetRows{s: s}
	return s, nil
}
