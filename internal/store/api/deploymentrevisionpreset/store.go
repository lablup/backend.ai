package deploymentrevisionpresetstore

import (
	"errors"

	"github.com/lablup/backend.ai/internal/domain/deploymentrevisionpreset"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/deploymentrevisionpreset/internal/sqlgen"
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

// Store runs the operations of the deployment revision preset entity. Build it with New.
type Store struct {
	std      standard.Env
	rows     presetRows
	graph    *graph.Writer
	public   entity.RuntimeID
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[deploymentrevisionpreset.Preset]
	orders   search.OrderMap[deploymentrevisionpreset.OrderField]
}

// New returns the Store. It builds the sqlc queries and the searcher of the table.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("deployment revision preset store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("deployment revision preset store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("deployment revision preset store: Audit is required")
	case d.Graph == nil:
		return nil, errors.New("deployment revision preset store: Graph is required")
	case d.Positions == nil:
		return nil, errors.New("deployment revision preset store: Positions is required")
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.DeploymentRevisionPresets,
		Entity:    deploymentrevisionpreset.Type(),
		ID:        schema.DeploymentRevisionPresetsID,
		CreatedAt: schema.DeploymentRevisionPresetsCreatedAt,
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
		orders: search.OrderMap[deploymentrevisionpreset.OrderField]{
			deploymentrevisionpreset.OrderCreatedAt: search.Col(schema.DeploymentRevisionPresetsCreatedAt),
			deploymentrevisionpreset.OrderUpdatedAt: search.Col(schema.DeploymentRevisionPresetsUpdatedAt),
			deploymentrevisionpreset.OrderName:      search.Col(schema.DeploymentRevisionPresetsName),
			deploymentrevisionpreset.OrderRank:      search.Col(schema.DeploymentRevisionPresetsRank),
		},
	}
	s.rows = presetRows{s: s}
	return s, nil
}
