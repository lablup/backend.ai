package resourceslottypestore

import (
	"errors"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/resourceslottype"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/resourceslottype/internal/sqlgen"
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

// Store runs the operations of the resource slot type entity. Build it with New.
type Store struct {
	std      standard.Env
	rows     slotTypeRows
	graph    *graph.Writer
	public   entity.RuntimeID
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[resourceslottype.ResourceSlotType]
	orders   search.OrderMap[resourceslottype.OrderField]
	filters  search.FilterSpec[resourceslottype.Filter]
}

// New returns the Store. It builds the sqlc queries and the searcher of the table.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("resource slot type store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("resource slot type store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("resource slot type store: Audit is required")
	case d.Graph == nil:
		return nil, errors.New("resource slot type store: Graph is required")
	case d.Positions == nil:
		return nil, errors.New("resource slot type store: Positions is required")
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.ResourceSlotTypes,
		Entity:    resourceslottype.Type(),
		ID:        schema.ResourceSlotTypesID,
		CreatedAt: schema.ResourceSlotTypesCreatedAt,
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
		filters:  newFilters(),
		orders: search.OrderMap[resourceslottype.OrderField]{
			resourceslottype.OrderCreatedAt: search.Col(schema.ResourceSlotTypesCreatedAt),
			resourceslottype.OrderSlotName:  search.Col(schema.ResourceSlotTypesSlotName),
			resourceslottype.OrderRank:      search.Col(schema.ResourceSlotTypesRank),
		},
	}
	s.rows = slotTypeRows{s: s}
	return s, nil
}
