package agentstore

import (
	"errors"

	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/store/api/agent/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/runtimeobject"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	Pools     *db.Pools
	Gate      *rbacstore.Gate
	Audit     audit.Recorder
	Graph     *graph.Writer
	History   *history.Writer
	Positions *writepos.Recorder
	// Wakeup is told after the commit of a request that a reconciler has to act on.
	Wakeup standard.Waker
}

// Store runs the operations of the agent entity. Build it with New.
type Store struct {
	std      standard.Env
	pools    *db.Pools
	rows     agentRows
	graph    *graph.Writer
	history  *history.Writer
	runtime  *runtimeobject.Writer
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[agent.Agent]
	orders   search.OrderMap[agent.OrderField]

	resSpec     *search.Spec
	resSearcher *search.Searcher[agent.Resource]
	resOrders   search.OrderMap[agent.ResourceOrderField]
}

// New returns the Store. It builds the sqlc queries and the searcher of the table.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("agent store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("agent store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("agent store: Audit is required")
	case d.Graph == nil:
		return nil, errors.New("agent store: Graph is required")
	case d.History == nil:
		return nil, errors.New("agent store: History is required")
	case d.Positions == nil:
		return nil, errors.New("agent store: Positions is required")
	case d.Wakeup == nil:
		return nil, errors.New("agent store: Wakeup is required")
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.Agents,
		Entity:    agent.Type(),
		ID:        schema.AgentsID,
		CreatedAt: schema.AgentsCreatedAt,
		Scopes:    map[entity.Type]schema.AnyCol{entity.ResourceGroupKind{}.Type(): schema.AgentsResourceGroupID},
	})
	if err != nil {
		return nil, err
	}
	resSpec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.AgentResources,
		Entity:    agent.ResourceType(),
		ID:        schema.AgentResourcesID,
		CreatedAt: schema.AgentResourcesCreatedAt,
		Joins:     []search.Join{{Local: schema.AgentResourcesResourceSlotTypeID, Remote: schema.ResourceSlotTypesID}},
	})
	if err != nil {
		return nil, err
	}
	s := &Store{
		std:         standard.Env{Pipeline: pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions}, Graph: d.Graph, History: d.History, Wakeup: d.Wakeup},
		pools:       d.Pools,
		graph:       d.Graph,
		history:     d.History,
		runtime:     runtimeobject.New(),
		q:           sqlgen.New(),
		spec:        spec,
		searcher:    search.New(spec, scanner{}),
		resSpec:     resSpec,
		resSearcher: search.New(resSpec, resourceScanner{}),
		resOrders: search.OrderMap[agent.ResourceOrderField]{
			agent.ResourceOrderSlotName: search.Col(schema.ResourceSlotTypesSlotName),
		},
		orders: search.OrderMap[agent.OrderField]{
			agent.OrderCreatedAt:      search.Col(schema.AgentsCreatedAt),
			agent.OrderName:           search.Col(schema.AgentsName),
			agent.OrderFirstContactAt: search.NullableCol(schema.AgentsFirstContactAt),
		},
	}
	s.rows = agentRows{s: s}
	return s, nil
}
