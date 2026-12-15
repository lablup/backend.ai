package clientipmaskingstore

import (
	"errors"

	"github.com/lablup/backend.ai/internal/domain/clientipmasking"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/clientipmasking/internal/sqlgen"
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

// Store runs the operations of the client IP masking policy entity. Build it with New.
type Store struct {
	std      standard.Env
	rows     policyRows
	graph    *graph.Writer
	global   entity.RuntimeID
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[clientipmasking.Policy]
	orders   search.OrderMap[clientipmasking.OrderField]
}

// New returns the Store. It builds the sqlc queries and the searcher of the table.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("client IP masking policy store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("client IP masking policy store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("client IP masking policy store: Audit is required")
	case d.Graph == nil:
		return nil, errors.New("client IP masking policy store: Graph is required")
	case d.Positions == nil:
		return nil, errors.New("client IP masking policy store: Positions is required")
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.ClientIPMaskingPolicies,
		Entity:    clientipmasking.Type(),
		ID:        schema.ClientIPMaskingPoliciesID,
		CreatedAt: schema.ClientIPMaskingPoliciesCreatedAt,
	})
	if err != nil {
		return nil, err
	}
	s := &Store{
		std:      standard.Env{Pipeline: pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions}, Graph: d.Graph},
		graph:    d.Graph,
		global:   d.Gate.GlobalID(),
		q:        sqlgen.New(),
		spec:     spec,
		searcher: search.New(spec, scanner{}),
		orders: search.OrderMap[clientipmasking.OrderField]{
			clientipmasking.OrderCreatedAt: search.Col(schema.ClientIPMaskingPoliciesCreatedAt),
			clientipmasking.OrderUpdatedAt: search.Col(schema.ClientIPMaskingPoliciesUpdatedAt),
		},
	}
	s.rows = policyRows{s: s}
	return s, nil
}
