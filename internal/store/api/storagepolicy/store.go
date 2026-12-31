package storagepolicystore

import (
	"errors"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/storagepolicy"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/storagepolicy/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	Pipeline pipeline.Env
	Graph    *graph.Writer
}

// Store runs the operations of the storage policy entity. Build it with New.
type Store struct {
	std      standard.Env
	rows     storagePolicyRows
	graph    *graph.Writer
	global   entity.RuntimeID
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[storagepolicy.StoragePolicy]
	orders   search.OrderMap[storagepolicy.OrderField]
}

// New returns the Store. It builds the sqlc queries and the searcher of the table.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pipeline.Pools == nil:
		return nil, errors.New("storage policy store: Pools is required")
	case d.Pipeline.Gate == nil:
		return nil, errors.New("storage policy store: Gate is required")
	case d.Pipeline.Audit == nil:
		return nil, errors.New("storage policy store: Audit is required")
	case d.Graph == nil:
		return nil, errors.New("storage policy store: Graph is required")
	case d.Pipeline.Positions == nil:
		return nil, errors.New("storage policy store: Positions is required")
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.StoragePolicies,
		Entity:    storagepolicy.Type(),
		ID:        schema.StoragePoliciesID,
		CreatedAt: schema.StoragePoliciesCreatedAt,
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
		orders: search.OrderMap[storagepolicy.OrderField]{
			storagepolicy.OrderCreatedAt: search.Col(schema.StoragePoliciesCreatedAt),
			storagepolicy.OrderName:      search.Col(schema.StoragePoliciesName),
		},
	}
	s.rows = storagePolicyRows{s: s}
	return s, nil
}
