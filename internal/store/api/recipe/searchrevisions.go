package recipestore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/recipe"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// SearchRevisions reads the revisions of one recipe, a deleted one included, with the READ of
// the recipe. A page is read with the same number of statements whatever its size.
func (s *Store) SearchRevisions(ctx context.Context, id recipeentity.RecipeID, in recipe.RevisionSearchInput) (query.Result[recipe.SavedRevision], error) {
	return pipeline.Read(ctx, s.std.Pipeline, revisionSearch{s: s, id: id, in: in})
}

type revisionSearch struct {
	s  *Store
	id recipeentity.RecipeID
	in recipe.RevisionSearchInput
}

func (r revisionSearch) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: recipe.SearchRevisionsOperation(), ID: r.id.Runtime()}
}

func (revisionSearch) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r revisionSearch) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[recipe.SavedRevision], error) {
	none := query.Result[recipe.SavedRevision]{}
	keys := r.in.Order
	if keys == nil {
		// The default order: the times of revisions added at once need not follow the numbers.
		keys = []query.Order[recipe.RevisionOrderField]{{Field: recipe.OrderRevisionNumber, Direction: query.Desc}}
	}
	order, err := search.Resolve(r.s.revisionSpec, r.s.revisionOrders, keys)
	if err != nil {
		return none, err
	}
	res, err := r.s.revisions.Scoped(ctx, tx, []entity.RuntimeID{r.id.Runtime()}, search.Query{
		Where: revisionCond(r.in.Filter), Order: order, Page: r.in.Page, Skip: r.in.Skip,
		Columns: []schema.AnyCol{schema.RecipeRevisionsID},
	})
	if err != nil {
		return none, err
	}
	// Read after the search, which is the first statement. It also answers a recipe that does
	// not exist, for a caller the gate does not stop.
	shape, err := r.s.q.GetRecipeShape(ctx, tx, r.id)
	if err != nil {
		return none, db.TranslateError(err, recipe.Type(), errcode.Search)
	}
	if len(res.Items) == 0 {
		return res, nil
	}
	ids := make([]recipeentity.RevisionID, len(res.Items))
	for i, v := range res.Items {
		ids[i] = v.ID
	}
	got, err := r.s.savedRevisions(ctx, tx, recipe.Kind(shape.Kind), ids)
	if err != nil {
		return none, db.TranslateError(err, recipe.Type(), errcode.Search)
	}
	for i, id := range ids {
		res.Items[i] = got[id]
	}
	return res, nil
}

func revisionCond(f recipe.RevisionFilter) search.Cond {
	var cs []search.Cond
	if f.RevisionNumber != nil {
		cs = append(cs, search.Int(schema.RecipeRevisionsNumber, *f.RevisionNumber))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.RecipeRevisionsCreatedAt, *f.CreatedAt))
	}
	return search.And(cs...)
}

// revisionScanner reads the id of a revision; its content is read for the whole page.
type revisionScanner struct{}

func (revisionScanner) Scan(r search.Row) (recipe.SavedRevision, error) {
	var v recipe.SavedRevision
	err := r.Scan(&v.ID)
	return v, err
}
