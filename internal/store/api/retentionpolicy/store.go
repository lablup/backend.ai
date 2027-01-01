package retentionpolicystore

import (
	"errors"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/retentionpolicy"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/retentionpolicy/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	Pipeline pipeline.Env
	Graph    *graph.Writer
}

// Store runs the operations of the retention policy entity. Build it with New.
type Store struct {
	std      standard.Env
	rows     policyRows
	graph    *graph.Writer
	global   entity.RuntimeID
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[retentionpolicy.Policy]
	orders   search.OrderMap[retentionpolicy.OrderField]
}

// New returns the Store. It builds the sqlc queries and the searcher of the table.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pipeline.Pools == nil:
		return nil, errors.New("retention policy store: Pools is required")
	case d.Pipeline.Gate == nil:
		return nil, errors.New("retention policy store: Gate is required")
	case d.Pipeline.Audit == nil:
		return nil, errors.New("retention policy store: Audit is required")
	case d.Graph == nil:
		return nil, errors.New("retention policy store: Graph is required")
	case d.Pipeline.Positions == nil:
		return nil, errors.New("retention policy store: Positions is required")
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.RetentionPolicies,
		Entity:    retentionpolicy.Type(),
		ID:        schema.RetentionPoliciesID,
		CreatedAt: schema.RetentionPoliciesCreatedAt,
	})
	if err != nil {
		return nil, err
	}
	s := &Store{
		std:      standard.Env{Pipeline: d.Pipeline, Graph: d.Graph},
		graph:    d.Graph,
		global:   d.Pipeline.Gate.GlobalID(),
		q:        sqlgen.New(),
		spec:     spec,
		searcher: search.New(spec, scanner{}),
		orders: search.OrderMap[retentionpolicy.OrderField]{
			retentionpolicy.OrderCategory:  search.Col(schema.RetentionPoliciesCategory),
			retentionpolicy.OrderCreatedAt: search.Col(schema.RetentionPoliciesCreatedAt),
		},
	}
	s.rows = policyRows{s: s}
	return s, nil
}
