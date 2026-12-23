package idlecheckerstore

import (
	"context"
	"errors"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/idlechecker"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/idlechecker/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// Lister tells whether the acting user sees every entity extension, the disabled ones too
// (store/api/entityext Store.ListsAll).
type Lister interface {
	ListsAll(ctx context.Context) (bool, error)
}

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	Pools     *db.Pools
	Gate      *rbacstore.Gate
	Audit     audit.Recorder
	Graph     *graph.Writer
	Positions *writepos.Recorder
	// Registry holds the checker types.
	Registry *entityext.Registry[idlechecker.Spec]
	// Lister is the store of the enabled states of the entity extensions.
	Lister Lister
}

// Store runs the operations of the idle checker entity. Build it with New.
type Store struct {
	std      standard.Env
	rows     idleCheckerRows
	graph    *graph.Writer
	global   entity.RuntimeID
	q        *sqlgen.Queries
	registry *entityext.Registry[idlechecker.Spec]
	lister   Lister

	spec     *search.Spec
	searcher *search.Searcher[idlechecker.IdleChecker]
	orders   search.OrderMap[idlechecker.OrderField]
	filters  search.FilterSpec[idlechecker.Filter]

	bindingSpec     *search.Spec
	bindingSearcher *search.Searcher[idlechecker.Binding]
	bindingOrders   search.OrderMap[idlechecker.BindingOrderField]
	bindingFilters  search.FilterSpec[idlechecker.BindingFilter]

	checkSpec     *search.Spec
	checkSearcher *search.Searcher[idlechecker.SessionCheck]
}

// New returns the Store. It builds the sqlc queries and the searchers of the tables.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("idle checker store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("idle checker store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("idle checker store: Audit is required")
	case d.Graph == nil:
		return nil, errors.New("idle checker store: Graph is required")
	case d.Positions == nil:
		return nil, errors.New("idle checker store: Positions is required")
	case d.Registry == nil:
		return nil, errors.New("idle checker store: Registry is required")
	case d.Lister == nil:
		return nil, errors.New("idle checker store: Lister is required")
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.IdleCheckers,
		Entity:    idlechecker.Type(),
		ID:        schema.IdleCheckersID,
		CreatedAt: schema.IdleCheckersCreatedAt,
	})
	if err != nil {
		return nil, err
	}
	bindingSpec, err := search.NewSpec(search.SpecOptions{
		Table:  schema.IdleCheckerBindings,
		Entity: idlechecker.Type(),
		Key: []schema.AnyCol{
			schema.IdleCheckerBindingsIdleCheckerID, schema.IdleCheckerBindingsScopeType, schema.IdleCheckerBindingsScopeID,
		},
	})
	if err != nil {
		return nil, err
	}
	checkSpec, err := search.NewSpec(search.SpecOptions{
		Table:  schema.SessionIdleChecks,
		Entity: idlechecker.Type(),
		Key:    []schema.AnyCol{schema.SessionIdleChecksSessionID, schema.SessionIdleChecksIdleCheckerID},
	})
	if err != nil {
		return nil, err
	}
	s := &Store{
		std:      standard.Env{Pipeline: pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions}, Graph: d.Graph},
		graph:    d.Graph,
		global:   d.Gate.GlobalID(),
		q:        sqlgen.New(),
		registry: d.Registry,
		lister:   d.Lister,
		spec:     spec,
		searcher: search.New(spec, scanner{}),
		filters:  newFilters(),
		orders: search.OrderMap[idlechecker.OrderField]{
			idlechecker.OrderCreatedAt: search.Col(schema.IdleCheckersCreatedAt),
			idlechecker.OrderUpdatedAt: search.Col(schema.IdleCheckersUpdatedAt),
			idlechecker.OrderName:      search.Col(schema.IdleCheckersName),
			idlechecker.OrderType:      search.Col(schema.IdleCheckersType),
		},
		bindingSpec:     bindingSpec,
		bindingSearcher: search.New(bindingSpec, bindingScanner{}),
		bindingFilters:  newBindingFilters(),
		bindingOrders: search.OrderMap[idlechecker.BindingOrderField]{
			idlechecker.BindingOrderCreatedAt: search.Col(schema.IdleCheckerBindingsCreatedAt),
			idlechecker.BindingOrderUpdatedAt: search.Col(schema.IdleCheckerBindingsUpdatedAt),
		},
		checkSpec:     checkSpec,
		checkSearcher: search.New(checkSpec, checkScanner{}),
	}
	s.rows = idleCheckerRows{s: s}
	return s, nil
}

// Types lists the checker types with the JSON schema of their settings. Any authenticated
// caller reads it; a superadmin and a monitor see the disabled types too.
func (s *Store) Types(ctx context.Context) ([]entityext.Description, error) {
	all, err := s.lister.ListsAll(ctx)
	if err != nil {
		return nil, err
	}
	return s.registry.List(all), nil
}
