package executionenvironmentstore

import (
	"errors"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/executionenvironment/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/groupcluster"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	Pipeline pipeline.Env
	Graph    *graph.Writer
}

// Store runs the operations of the execution environment entity. Build it with New.
type Store struct {
	std      standard.Env
	rows     executionEnvironmentRows
	graph    *graph.Writer
	global   entity.RuntimeID
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[executionenvironment.ExecutionEnvironment]
	orders   search.OrderMap[executionenvironment.OrderField]
	groups   *groupcluster.Writer
}

// New returns the Store. It builds the sqlc queries and the searcher of the table.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pipeline.Pools == nil:
		return nil, errors.New("execution environment store: Pools is required")
	case d.Pipeline.Gate == nil:
		return nil, errors.New("execution environment store: Gate is required")
	case d.Pipeline.Audit == nil:
		return nil, errors.New("execution environment store: Audit is required")
	case d.Graph == nil:
		return nil, errors.New("execution environment store: Graph is required")
	case d.Pipeline.Positions == nil:
		return nil, errors.New("execution environment store: Positions is required")
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.ExecutionEnvironments,
		Entity:    executionenvironment.Type(),
		ID:        schema.ExecutionEnvironmentsID,
		CreatedAt: schema.ExecutionEnvironmentsCreatedAt,
	})
	if err != nil {
		return nil, err
	}
	s := &Store{
		std:      standard.Env{Pipeline: d.Pipeline, Graph: d.Graph},
		graph:    d.Graph,
		global:   d.Pipeline.Gate.GlobalID(),
		q:        sqlgen.New(),
		groups:   groupcluster.New(),
		spec:     spec,
		searcher: search.New(spec, scanner{}),
		orders: search.OrderMap[executionenvironment.OrderField]{
			executionenvironment.OrderCreatedAt: search.Col(schema.ExecutionEnvironmentsCreatedAt),
			executionenvironment.OrderUpdatedAt: search.Col(schema.ExecutionEnvironmentsUpdatedAt),
			executionenvironment.OrderName:      search.Col(schema.ExecutionEnvironmentsName),
		},
	}
	s.rows = executionEnvironmentRows{s: s}
	return s, nil
}
