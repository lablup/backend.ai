package ingressstore

import (
	"errors"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/ingress"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/ingress/internal/sqlgen"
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
	// Registry holds the kinds of ingress, the entity extensions.
	Registry *ingress.Registry
}

// Store runs the operations of the ingress. Build it with New.
type Store struct {
	std      standard.Env
	rows     ingressRows
	graph    *graph.Writer
	registry *ingress.Registry
	global   entity.RuntimeID
	q        *sqlgen.Queries

	spec     *search.Spec
	searcher *search.Searcher[ingress.Ingress]
	orders   search.OrderMap[ingress.OrderField]
	filters  search.FilterSpec[ingress.Filter]
}

// New returns the Store. It builds the sqlc queries.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("ingress store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("ingress store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("ingress store: Audit is required")
	case d.Graph == nil:
		return nil, errors.New("ingress store: Graph is required")
	case d.Positions == nil:
		return nil, errors.New("ingress store: Positions is required")
	case d.Registry == nil:
		return nil, errors.New("ingress store: Registry is required")
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table: schema.Ingresses, Entity: ingress.Type(),
		ID: schema.IngressesID, CreatedAt: schema.IngressesCreatedAt,
	})
	if err != nil {
		return nil, err
	}
	s := &Store{
		std:      standard.Env{Pipeline: pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions}, Graph: d.Graph},
		graph:    d.Graph,
		registry: d.Registry,
		global:   d.Gate.GlobalID(),
		q:        sqlgen.New(),

		spec:     spec,
		searcher: search.New(spec, ingressScanner{}),
		orders:   search.OrderMap[ingress.OrderField]{ingress.OrderCreatedAt: search.Col(schema.IngressesCreatedAt)},
		filters:  filterSpec(),
	}
	s.rows = ingressRows{s: s}
	return s, nil
}
