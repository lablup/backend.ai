package loginclienttypestore

import (
	"errors"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/loginclienttype"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/loginclienttype/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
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

// Store runs the operations of the login client type entity. Build it with New.
type Store struct {
	std      standard.Env
	rows     loginClientTypeRows
	graph    *graph.Writer
	public   entity.RuntimeID
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[loginclienttype.LoginClientType]
	orders   search.OrderMap[loginclienttype.OrderField]
}

// New returns the Store. It builds the sqlc queries and the searcher of the table.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pipeline.Pools == nil:
		return nil, errors.New("login client type store: Pools is required")
	case d.Pipeline.Gate == nil:
		return nil, errors.New("login client type store: Gate is required")
	case d.Pipeline.Audit == nil:
		return nil, errors.New("login client type store: Audit is required")
	case d.Graph == nil:
		return nil, errors.New("login client type store: Graph is required")
	case d.Pipeline.Positions == nil:
		return nil, errors.New("login client type store: Positions is required")
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.LoginClientTypes,
		Entity:    loginclienttype.Type(),
		ID:        schema.LoginClientTypesID,
		CreatedAt: schema.LoginClientTypesCreatedAt,
	})
	if err != nil {
		return nil, err
	}
	s := &Store{
		std:      standard.Env{Pipeline: d.Pipeline, Graph: d.Graph},
		graph:    d.Graph,
		public:   d.Pipeline.Gate.PublicID(),
		q:        sqlgen.New(),
		spec:     spec,
		searcher: search.New(spec, scanner{}),
		orders: search.OrderMap[loginclienttype.OrderField]{
			loginclienttype.OrderCreatedAt: search.Col(schema.LoginClientTypesCreatedAt),
			loginclienttype.OrderUpdatedAt: search.Col(schema.LoginClientTypesUpdatedAt),
			loginclienttype.OrderName:      search.Col(schema.LoginClientTypesName),
		},
	}
	s.rows = loginClientTypeRows{s: s}
	return s, nil
}
