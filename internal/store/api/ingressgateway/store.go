package ingressgatewaystore

import (
	"errors"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/ingressgateway"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/ingressgateway/internal/sqlgen"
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
	// Registry holds the kinds of ingress gateway, the entity extensions.
	Registry *ingressgateway.Registry
}

// Store runs the operations of the ingress gateway. Build it with New.
type Store struct {
	std      standard.Env
	rows     ingressGatewayRows
	graph    *graph.Writer
	registry *ingressgateway.Registry
	global   entity.RuntimeID
	q        *sqlgen.Queries

	spec     *search.Spec
	searcher *search.Searcher[ingressgateway.IngressGateway]
	orders   search.OrderMap[ingressgateway.OrderField]
	filters  search.FilterSpec[ingressgateway.Filter]
}

// New returns the Store. It builds the sqlc queries.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("ingress gateway store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("ingress gateway store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("ingress gateway store: Audit is required")
	case d.Graph == nil:
		return nil, errors.New("ingress gateway store: Graph is required")
	case d.Positions == nil:
		return nil, errors.New("ingress gateway store: Positions is required")
	case d.Registry == nil:
		return nil, errors.New("ingress gateway store: Registry is required")
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table: schema.IngressGateways, Entity: ingressgateway.Type(),
		ID: schema.IngressGatewaysID, CreatedAt: schema.IngressGatewaysCreatedAt,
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
		searcher: search.New(spec, ingressGatewayScanner{}),
		orders:   search.OrderMap[ingressgateway.OrderField]{ingressgateway.OrderCreatedAt: search.Col(schema.IngressGatewaysCreatedAt)},
		filters:  filterSpec(),
	}
	s.rows = ingressGatewayRows{s: s}
	return s, nil
}
