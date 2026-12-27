package recipestore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/recipe"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// GlobalSearch searches the recipes of the whole table (superadmin). It returns the ready
// recipes unless the filter has a condition on the state. It reads from the standby when the
// standby replayed the write positions of the request (BEP-1094). A read records no audit
// entry, as the other searches do.
func (s *Store) GlobalSearch(ctx context.Context, in recipe.SearchInput) (query.Result[recipe.Recipe], error) {
	return standard.GlobalSearch(ctx, s.std, s.rows, in)
}

// ScopedSearch searches the recipes of the projects and users in scopes. The caller needs the
// READ of the recipes in every scope.
func (s *Store) ScopedSearch(ctx context.Context, scopes []recipe.SearchScope, in recipe.SearchInput) (query.Result[recipe.Recipe], error) {
	return pipeline.Read(ctx, s.std.Pipeline, scopedRead{s: s, scopes: scopes, in: in})
}

// MySearch searches the recipes of the acting user.
func (s *Store) MySearch(ctx context.Context, in recipe.SearchInput) (query.Result[recipe.Recipe], error) {
	user, ok := requestctx.ActingUser(ctx)
	if !ok {
		return query.Result[recipe.Recipe]{}, errcode.NewEntity(recipe.Type(), errcode.Search, errcode.Unauthorized)
	}
	return s.ScopedSearch(ctx, []recipe.SearchScope{recipe.UserSearchScope(user.ID)}, in)
}

// PublicSearch searches the public recipes. The caller needs the READ of the recipes in the
// public scope.
func (s *Store) PublicSearch(ctx context.Context, in recipe.SearchInput) (query.Result[recipe.Recipe], error) {
	return pipeline.Read(ctx, s.std.Pipeline, publicRead{s: s, in: in})
}

// scopedRead is the read of ScopedSearch.
type scopedRead struct {
	s      *Store
	scopes []recipe.SearchScope
	in     recipe.SearchInput
}

func (r scopedRead) Requirement() rbac.Requirement {
	ids := make([]entity.RuntimeID, len(r.scopes))
	for i, sc := range r.scopes {
		ids[i] = sc.Runtime()
	}
	return rbac.ScopeRequirement{Op: recipe.ScopedSearchOperation(), Scopes: ids}
}

func (scopedRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r scopedRead) Read(ctx context.Context, tx pgx.Tx, g pipeline.Granted) (query.Result[recipe.Recipe], error) {
	q, err := r.s.rows.SearchQuery(r.in)
	if err != nil {
		return query.Result[recipe.Recipe]{}, err
	}
	res, err := r.s.searcher.Scoped(ctx, tx, g.Scopes, q)
	return r.s.filled(ctx, tx, res, err)
}

// publicRead is the read of PublicSearch.
type publicRead struct {
	s  *Store
	in recipe.SearchInput
}

func (r publicRead) Requirement() rbac.Requirement {
	return rbac.ScopeRequirement{Op: recipe.PublicSearchOperation(), Scopes: []entity.RuntimeID{r.s.gate.PublicID()}}
}

func (publicRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r publicRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[recipe.Recipe], error) {
	q, err := r.s.rows.SearchQuery(r.in)
	if err != nil {
		return query.Result[recipe.Recipe]{}, err
	}
	q.Where = search.And(q.Where, search.Eq(schema.RecipesScopeType, string(recipe.ScopePublic)))
	res, err := r.s.searcher.Global(ctx, tx, q)
	return r.s.filled(ctx, tx, res, err)
}

// filled reads the recipes of a page.
func (s *Store) filled(ctx context.Context, tx pgx.Tx, res query.Result[recipe.Recipe], err error) (query.Result[recipe.Recipe], error) {
	if err != nil || len(res.Items) == 0 {
		return res, err
	}
	return res, s.rows.Fill(ctx, tx, res.Items)
}

func (recipeRows) SearchOp() rbac.GlobalOp { return recipe.SearchOperation() }

func (r recipeRows) Searcher() *search.Searcher[recipe.Recipe] { return r.s.searcher }

// SearchQuery selects the ids of a page; Fill reads the recipes.
func (r recipeRows) SearchQuery(in recipe.SearchInput) (search.Query, error) {
	order, err := search.Resolve(r.s.spec, r.s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	where := r.s.filters.Cond(in.Filter)
	if !hasState(in.Filter) {
		where = search.And(where, search.Eq(schema.RecipesState, string(lifecycle.StateReady)))
	}
	return search.Query{
		Where: where, Order: order, Page: in.Page, Columns: []schema.AnyCol{schema.RecipesID}, Skip: in.Skip,
	}, nil
}

// Fill reads the recipes of the page, with one statement for each table.
func (r recipeRows) Fill(ctx context.Context, tx pgx.Tx, items []recipe.Recipe) error {
	ids := make([]recipeentity.RecipeID, len(items))
	for i, v := range items {
		ids[i] = v.ID
	}
	got, err := r.ReadMany(ctx, tx, ids, errcode.Search)
	if err != nil {
		return err
	}
	for i, id := range ids {
		items[i] = got[id]
	}
	return nil
}

// idScanner reads the id of a row of recipes.
type idScanner struct{}

func (idScanner) Scan(r search.Row) (recipe.Recipe, error) {
	var v recipe.Recipe
	err := r.Scan(&v.ID)
	return v, err
}

// newFilters declares the filter of the recipes.
func newFilters() search.FilterSpec[recipe.Filter] {
	type F = recipe.Filter
	return search.FilterSpec[F]{
		Fields: []search.Field[F]{
			search.UUIDField(schema.RecipesID, func(f F) *query.UUIDFilter { return f.EntityID }),
			search.StringField(schema.RecipesName, func(f F) *query.StringFilter { return f.Name }),
			enumField(schema.RecipesKind, func(f F) *query.EnumFilter[recipe.Kind] { return f.Kind }),
			enumField(schema.RecipesScopeType, func(f F) *query.EnumFilter[recipe.ScopeType] { return f.ScopeType }),
			nullableUUIDField(schema.RecipesProjectID, func(f F) *query.UUIDFilter { return f.ProjectID }),
			nullableUUIDField(schema.RecipesUserID, func(f F) *query.UUIDFilter { return f.UserID }),
			enumField(schema.RecipesState, func(f F) *query.EnumFilter[lifecycle.State] { return f.State }),
			search.TimeField(schema.RecipesCreatedAt, func(f F) *query.TimeFilter { return f.CreatedAt }),
			search.TimeField(schema.RecipesUpdatedAt, func(f F) *query.TimeFilter { return f.UpdatedAt }),
			search.LabelsField(recipe.Type(), func(f F) *query.EntityLabelRelationFilter { return f.Labels }),
		},
		Nested: func(f F) search.Nested[F] {
			return search.Nested[F]{And: f.And, Or: f.Or, Not: f.Not}
		},
	}
}

// hasState reports whether the filter, or a filter it nests, has a condition on the state.
func hasState(f recipe.Filter) bool {
	if f.State != nil {
		return true
	}
	for _, list := range [][]recipe.Filter{f.And, f.Or, f.Not} {
		for _, n := range list {
			if hasState(n) {
				return true
			}
		}
	}
	return false
}

// enumField is the field of an enum filter on a column that is never NULL. A filter with no
// operator is refused, as in the search of session templates.
func enumField[F any, T ~string](col schema.Col[string], get func(F) *query.EnumFilter[T]) search.Field[F] {
	return func(f F) search.Cond {
		v := get(f)
		if v == nil {
			return search.Cond{}
		}
		anyOf := func(vs []T) search.Cond {
			out := make([]search.Cond, len(vs))
			for i, x := range vs {
				out[i] = search.Eq(col, string(x))
			}
			return search.Or(out...)
		}
		var cs []search.Cond
		if v.Equals != nil {
			cs = append(cs, search.Eq(col, string(*v.Equals)))
		}
		if v.NotEquals != nil {
			cs = append(cs, search.Not(search.Eq(col, string(*v.NotEquals))))
		}
		if v.In != nil {
			cs = append(cs, anyOf(v.In))
		}
		if v.NotIn != nil {
			cs = append(cs, search.Not(anyOf(v.NotIn)))
		}
		if len(cs) == 0 {
			return search.Or()
		}
		return search.And(cs...)
	}
}

// nullableUUIDField is the field of a UUID filter on an id column that may be NULL: a not
// operator matches the NULL rows too, as in the search of session templates.
func nullableUUIDField[F any, K entity.Kind](col schema.Col[entity.ID[K]], get func(F) *query.UUIDFilter) search.Field[F] {
	return func(f F) search.Cond {
		v := get(f)
		if v == nil {
			return search.Cond{}
		}
		anyOf := func(ids []uuid.UUID) search.Cond {
			out := make([]search.Cond, len(ids))
			for i, id := range ids {
				out[i] = search.Eq(col, entity.NewID[K](id))
			}
			return search.Or(out...)
		}
		var cs []search.Cond
		if v.Equals != nil {
			cs = append(cs, search.Eq(col, entity.NewID[K](*v.Equals)))
		}
		if v.NotEquals != nil {
			cs = append(cs, search.NotOrNull(col, search.Eq(col, entity.NewID[K](*v.NotEquals))))
		}
		if v.In != nil {
			cs = append(cs, anyOf(v.In))
		}
		if v.NotIn != nil {
			cs = append(cs, search.NotOrNull(col, anyOf(v.NotIn)))
		}
		return search.And(cs...)
	}
}
