package storagegroupstore

import (
	"errors"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/storagegroup"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/storagegroup/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	Pipeline pipeline.Env
	Graph    *graph.Writer
}

// Store runs the operations of the storage group entity. Build it with New.
type Store struct {
	std      standard.Env
	rows     storageGroupRows
	graph    *graph.Writer
	global   entity.RuntimeID
	q        *sqlgen.Queries
	spec     *search.Spec
	filters  search.FilterSpec[storagegroup.Filter]
	searcher *search.Searcher[storagegroup.StorageGroup]
	orders   search.OrderMap[storagegroup.OrderField]
}

// New returns the Store. It builds the sqlc queries and the searcher of the table.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pipeline.Pools == nil:
		return nil, errors.New("storage group store: Pools is required")
	case d.Pipeline.Gate == nil:
		return nil, errors.New("storage group store: Gate is required")
	case d.Pipeline.Audit == nil:
		return nil, errors.New("storage group store: Audit is required")
	case d.Graph == nil:
		return nil, errors.New("storage group store: Graph is required")
	case d.Pipeline.Positions == nil:
		return nil, errors.New("storage group store: Positions is required")
	}
	spec, err := newSpec()
	if err != nil {
		return nil, err
	}
	s := &Store{
		std:      standard.Env{Pipeline: d.Pipeline, Graph: d.Graph},
		graph:    d.Graph,
		global:   d.Pipeline.Gate.GlobalID(),
		q:        sqlgen.New(),
		spec:     spec,
		filters:  newFilters(),
		searcher: search.New(spec, scanner{}),
		orders: search.OrderMap[storagegroup.OrderField]{
			storagegroup.OrderCreatedAt: search.Col(schema.StorageGroupsCreatedAt),
			storagegroup.OrderName:      search.Col(schema.StorageGroupsName),
		},
	}
	s.rows = storageGroupRows{s: s}
	return s, nil
}

// newSpec returns the search Spec of the table.
func newSpec() (*search.Spec, error) {
	return search.NewSpec(search.SpecOptions{
		Table:     schema.StorageGroups,
		Entity:    storagegroup.Type(),
		ID:        schema.StorageGroupsID,
		CreatedAt: schema.StorageGroupsCreatedAt,
	})
}
