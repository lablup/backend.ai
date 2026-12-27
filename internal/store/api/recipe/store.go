package recipestore

import (
	"cmp"
	"errors"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/recipe"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/recipe/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/devicecount"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// DefaultMaxPlacements is the placement bound of a store whose Options give none.
const DefaultMaxPlacements = 100_000

// Options are the tunable values of the store.
type Options struct {
	// MaxPlacements bounds the work of one request to tell which combinations start now: the
	// sum over the combinations of the kernels placed times the nodes of the group. A
	// combination past it is told as waiting. Zero means DefaultMaxPlacements.
	MaxPlacements int64
}

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	Pools     *db.Pools
	Gate      *rbacstore.Gate
	Audit     audit.Recorder
	Graph     *graph.Writer
	History   *history.Writer
	Positions *writepos.Recorder
	// Wakeup is passed to the standard operations; the recipe has no reconciler.
	Wakeup  standard.Waker
	Options Options
}

// Store runs the operations of the recipe entity. Build it with New.
type Store struct {
	std   standard.Env
	rows  recipeRows
	q     *sqlgen.Queries
	graph *graph.Writer
	gate  *rbacstore.Gate
	// devices reads the devices of the agents and what holds them.
	devices *devicecount.Store

	revisionSpec   *search.Spec
	revisions      *search.Searcher[recipe.SavedRevision]
	revisionOrders search.OrderMap[recipe.RevisionOrderField]
	spec           *search.Spec
	searcher       *search.Searcher[recipe.Recipe]
	orders         search.OrderMap[recipe.OrderField]
	filters        search.FilterSpec[recipe.Filter]
	// maxPlacements is Options.MaxPlacements.
	maxPlacements int64
}

// New returns the Store. It builds the sqlc queries.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("recipe store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("recipe store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("recipe store: Audit is required")
	case d.Graph == nil:
		return nil, errors.New("recipe store: Graph is required")
	case d.History == nil:
		return nil, errors.New("recipe store: History is required")
	case d.Positions == nil:
		return nil, errors.New("recipe store: Positions is required")
	case d.Wakeup == nil:
		return nil, errors.New("recipe store: Wakeup is required")
	case d.Options.MaxPlacements < 0:
		return nil, errors.New("recipe store: MaxPlacements must not be negative")
	}
	revisionSpec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.RecipeRevisions,
		Entity:    recipe.Type(),
		ID:        schema.RecipeRevisionsID,
		CreatedAt: schema.RecipeRevisionsCreatedAt,
		Scopes:    map[entity.Type]schema.AnyCol{recipe.Type(): schema.RecipeRevisionsRecipeID},
	})
	if err != nil {
		return nil, err
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.Recipes,
		Entity:    recipe.Type(),
		ID:        schema.RecipesID,
		CreatedAt: schema.RecipesCreatedAt,
		Scopes: map[entity.Type]schema.AnyCol{
			entity.ProjectKind{}.Type(): schema.RecipesProjectID,
			entity.UserKind{}.Type():    schema.RecipesUserID,
		},
	})
	if err != nil {
		return nil, err
	}
	env := pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions}
	s := &Store{
		std:     standard.Env{Pipeline: env, History: d.History, Wakeup: d.Wakeup, Graph: d.Graph},
		q:       sqlgen.New(),
		graph:   d.Graph,
		gate:    d.Gate,
		devices: devicecount.New(),

		revisionSpec: revisionSpec,
		revisions:    search.New(revisionSpec, revisionScanner{}),
		revisionOrders: search.OrderMap[recipe.RevisionOrderField]{
			recipe.OrderRevisionNumber: search.Col(schema.RecipeRevisionsNumber),
		},
		spec:     spec,
		searcher: search.New(spec, idScanner{}),
		filters:  newFilters(),
		orders: search.OrderMap[recipe.OrderField]{
			recipe.OrderCreatedAt: search.Col(schema.RecipesCreatedAt),
			recipe.OrderUpdatedAt: search.Col(schema.RecipesUpdatedAt),
			recipe.OrderName:      search.Col(schema.RecipesName),
		},
		maxPlacements: cmp.Or(d.Options.MaxPlacements, DefaultMaxPlacements),
	}
	s.rows = recipeRows{s: s}
	return s, nil
}
