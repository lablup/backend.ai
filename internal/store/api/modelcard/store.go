package modelcardstore

import (
	"errors"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/modelcard"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/modelcard/internal/sqlgen"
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

// Store runs the operations of the model card entity. Build it with New.
type Store struct {
	std      standard.Env
	rows     cardRows
	graph    *graph.Writer
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[modelcard.ModelCard]
	orders   search.OrderMap[modelcard.OrderField]
}

// New returns the Store. It builds the sqlc queries and the searcher of the table.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("model card store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("model card store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("model card store: Audit is required")
	case d.Graph == nil:
		return nil, errors.New("model card store: Graph is required")
	case d.Positions == nil:
		return nil, errors.New("model card store: Positions is required")
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.ModelCards,
		Entity:    modelcard.Type(),
		ID:        schema.ModelCardsID,
		CreatedAt: schema.ModelCardsCreatedAt,
		Scopes: map[entity.Type]schema.AnyCol{
			entity.ProjectKind{}.Type(): schema.ModelCardsProjectID,
			entity.UserKind{}.Type():    schema.ModelCardsCreatorID,
		},
	})
	if err != nil {
		return nil, err
	}
	s := &Store{
		std:      standard.Env{Pipeline: pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions}, Graph: d.Graph},
		graph:    d.Graph,
		q:        sqlgen.New(),
		spec:     spec,
		searcher: search.New(spec, scanner{}),
		orders: search.OrderMap[modelcard.OrderField]{
			modelcard.OrderCreatedAt: search.Col(schema.ModelCardsCreatedAt),
			modelcard.OrderUpdatedAt: search.Col(schema.ModelCardsUpdatedAt),
			modelcard.OrderName:      search.Col(schema.ModelCardsName),
		},
	}
	s.rows = cardRows{s: s}
	return s, nil
}
