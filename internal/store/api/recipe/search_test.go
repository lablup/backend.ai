package recipestore_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/recipe"
	recipestore "github.com/lablup/backend.ai/internal/store/api/recipe"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// searched are the recipes the search tests read: one of each scope, two more in another
// project and of another user, and the member of the project.
type searched struct {
	public, project, personal, elsewhere, others recipe.Recipe
}

func (e *env) searched(t *testing.T) searched {
	t.Helper()
	seed.NewRole(t, e.pool, seed.Role{Scope: e.project.Runtime(), Users: []entity.UserID{e.user}, Grants: []seed.Grant{
		{On: recipe.Type(), Perm: rbac.PermissionRead},
	}})
	other := seed.NewProject(t, e.pool, seed.Project{Domain: e.domain})
	owner := seed.NewUser(t, e.pool, seed.User{Domain: e.domain})
	create := func(name string, scope recipe.ScopeType, project *entity.ProjectID, user *entity.UserID) recipe.Recipe {
		in := recipe.CreateInput{
			Name: name, Kind: recipe.KindSession, ScopeType: scope, ProjectID: project, UserID: user,
			Common:         settings(t, `{}`),
			Configurations: []recipe.Configuration{{Name: "cpu", Order: 1, Condition: recipe.DeviceCondition{Type: recipe.ConditionCPU}}},
		}
		v, err := e.store.Create(e.admin, in)
		require.NoError(t, err)
		return v
	}
	return searched{
		public:    create("public", recipe.ScopePublic, nil, nil),
		project:   create("project", recipe.ScopeProject, &e.project, nil),
		personal:  create("personal", recipe.ScopeUser, nil, &e.user),
		elsewhere: create("elsewhere", recipe.ScopeProject, &other, nil),
		others:    create("others", recipe.ScopeUser, nil, &owner),
	}
}

func ids(res query.Result[recipe.Recipe]) []recipeentity.RecipeID {
	out := []recipeentity.RecipeID{}
	for _, v := range res.Items {
		out = append(out, v.ID)
	}
	return out
}

func page(limit int) recipe.SearchInput { return recipe.SearchInput{Page: query.Page{Limit: &limit}} }

func TestSearchesReadOnlyTheRecipesOfTheirScope(t *testing.T) {
	e := newEnv(t)
	made := e.searched(t)
	project := []recipe.SearchScope{recipe.ProjectSearchScope(e.project)}
	for name, c := range map[string]struct {
		search func(context.Context, recipe.SearchInput) (query.Result[recipe.Recipe], error)
		ctx    context.Context
		want   []recipe.Recipe
	}{
		"public of a regular user": {e.store.PublicSearch, e.outsider, []recipe.Recipe{made.public}},
		"my":                       {e.store.MySearch, e.member, []recipe.Recipe{made.personal}},
		"project of a member": {
			func(ctx context.Context, in recipe.SearchInput) (query.Result[recipe.Recipe], error) {
				return e.store.ScopedSearch(ctx, project, in)
			}, e.member, []recipe.Recipe{made.project},
		},
		"all of a superadmin": {
			e.store.GlobalSearch, e.admin,
			[]recipe.Recipe{made.others, made.elsewhere, made.personal, made.project, made.public},
		},
	} {
		t.Run(name, func(t *testing.T) {
			res, err := c.search(c.ctx, recipe.SearchInput{})
			require.NoError(t, err)
			require.Equal(t, len(c.want), res.Total)
			require.Equal(t, c.want, res.Items, "each item is the recipe with its current revision")
			require.False(t, res.HasNext)

			first, err := c.search(c.ctx, page(1))
			require.NoError(t, err)
			require.Equal(t, len(c.want), first.Total)
			require.Equal(t, len(c.want) > 1, first.HasNext)
		})
	}
}

func TestSearchPermissions(t *testing.T) {
	e := newEnv(t)
	e.searched(t)
	_, err := e.store.ScopedSearch(e.outsider, []recipe.SearchScope{recipe.ProjectSearchScope(e.project)}, recipe.SearchInput{})
	require.ErrorIs(t, err, errcode.Forbidden)
	_, err = e.store.ScopedSearch(e.member, []recipe.SearchScope{
		recipe.ProjectSearchScope(e.project), recipe.UserSearchScope(entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))),
	}, recipe.SearchInput{})
	require.ErrorIs(t, err, errcode.Forbidden, "one scope the user cannot read refuses the search")
	_, err = e.store.GlobalSearch(e.member, recipe.SearchInput{})
	require.ErrorIs(t, err, errcode.Forbidden)
}

func TestSearchLeavesDeletedRecipesOut(t *testing.T) {
	e := newEnv(t)
	made := e.searched(t)
	_, err := e.pool.Exec(t.Context(), `UPDATE recipes SET state = 'deleted', deleted_at = now() WHERE id = $1`, made.public.ID.UUID())
	require.NoError(t, err)
	res, err := e.store.PublicSearch(e.member, recipe.SearchInput{})
	require.NoError(t, err)
	require.Zero(t, res.Total)
	require.Empty(t, res.Items)
	res, err = e.store.PublicSearch(e.member, recipe.SearchInput{Filter: recipe.Filter{
		State: &query.EnumFilter[lifecycle.State]{Equals: ptr(lifecycle.StateDeleted)},
	}})
	require.NoError(t, err)
	require.Equal(t, []recipeentity.RecipeID{made.public.ID}, ids(res))
}

func TestSearchFiltersAndOrders(t *testing.T) {
	e := newEnv(t)
	made := e.searched(t)
	res, err := e.store.GlobalSearch(e.admin, recipe.SearchInput{
		Filter: recipe.Filter{ScopeType: &query.EnumFilter[recipe.ScopeType]{Equals: ptr(recipe.ScopeProject)}},
		Order:  []query.Order[recipe.OrderField]{{Field: recipe.OrderName, Direction: query.Asc}},
	})
	require.NoError(t, err)
	require.Equal(t, []recipeentity.RecipeID{made.elsewhere.ID, made.project.ID}, ids(res))

	res, err = e.store.GlobalSearch(e.admin, recipe.SearchInput{Filter: recipe.Filter{
		ProjectID: &query.UUIDFilter{NotEquals: ptr(e.project.UUID())},
		Not:       []recipe.Filter{{Name: &query.StringFilter{Equals: ptr("public")}}},
	}})
	require.NoError(t, err)
	require.Equal(t, []recipeentity.RecipeID{made.others.ID, made.elsewhere.ID, made.personal.ID}, ids(res),
		"a not operator on a project matches the recipes of no project")
}

func TestSearchOrderIndexes(t *testing.T) {
	e := newEnv(t)
	spec, orders := recipestore.SpecOf(e.store)
	searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
}

func TestRecipeFilterColumns(t *testing.T) {
	spec, err := search.NewSpec(search.SpecOptions{Table: schema.Recipes, Entity: recipe.Type(), ID: schema.RecipesID, CreatedAt: schema.RecipesCreatedAt})
	require.NoError(t, err)
	id := uuid.Must(uuid.NewV7())
	name := &query.StringFilter{Equals: ptr("a")}
	now := &query.TimeFilter{After: ptr(time.Unix(0, 0))}
	labels := &query.EntityLabelRelationFilter{Exists: ptr(true)}
	searchtest.CheckFilterColumns(t, spec, recipestore.NewFilters(), map[string]searchtest.FilterCase[recipe.Filter]{
		"EntityID": {
			Filter: recipe.Filter{EntityID: &query.UUIDFilter{Equals: &id}},
			Want:   search.Eq(schema.RecipesID, entity.NewID[recipeentity.Kind](id)),
		},
		"Name": {Filter: recipe.Filter{Name: name}, Want: search.Match(schema.RecipesName, *name)},
		"Kind": {
			Filter: recipe.Filter{Kind: &query.EnumFilter[recipe.Kind]{Equals: ptr(recipe.KindSession)}},
			Want:   search.Eq(schema.RecipesKind, "session"),
		},
		"ScopeType": {
			Filter: recipe.Filter{ScopeType: &query.EnumFilter[recipe.ScopeType]{Equals: ptr(recipe.ScopeUser)}},
			Want:   search.Eq(schema.RecipesScopeType, "user"),
		},
		"ProjectID": {
			Filter: recipe.Filter{ProjectID: &query.UUIDFilter{NotEquals: &id}},
			Want:   search.NotOrNull(schema.RecipesProjectID, search.Eq(schema.RecipesProjectID, entity.NewID[entity.ProjectKind](id))),
		},
		"UserID": {
			Filter: recipe.Filter{UserID: &query.UUIDFilter{NotEquals: &id}},
			Want:   search.NotOrNull(schema.RecipesUserID, search.Eq(schema.RecipesUserID, entity.NewID[entity.UserKind](id))),
		},
		"State": {
			Filter: recipe.Filter{State: &query.EnumFilter[lifecycle.State]{Equals: ptr(lifecycle.StateReady)}},
			Want:   search.Eq(schema.RecipesState, "ready"),
		},
		"CreatedAt": {Filter: recipe.Filter{CreatedAt: now}, Want: search.Time(schema.RecipesCreatedAt, *now)},
		"UpdatedAt": {Filter: recipe.Filter{UpdatedAt: now}, Want: search.Time(schema.RecipesUpdatedAt, *now)},
		"Labels":    {Filter: recipe.Filter{Labels: labels}, Want: search.Labels(recipe.Type(), *labels)},
	})
}

// An enum filter with no operator is refused, so that it does not drop the default state.
func TestSearchesRefuseAnEnumFilterWithNoOperator(t *testing.T) {
	e := newEnv(t)
	e.searched(t)
	project := []recipe.SearchScope{recipe.ProjectSearchScope(e.project)}
	searches := map[string]func(recipe.SearchInput) (query.Result[recipe.Recipe], error){
		"all": func(in recipe.SearchInput) (query.Result[recipe.Recipe], error) {
			return e.store.GlobalSearch(e.admin, in)
		},
		"scoped": func(in recipe.SearchInput) (query.Result[recipe.Recipe], error) {
			return e.store.ScopedSearch(e.member, project, in)
		},
		"my": func(in recipe.SearchInput) (query.Result[recipe.Recipe], error) {
			return e.store.MySearch(e.member, in)
		},
		"public": func(in recipe.SearchInput) (query.Result[recipe.Recipe], error) {
			return e.store.PublicSearch(e.member, in)
		},
	}
	filters := map[string]recipe.Filter{
		"state":     {State: &query.EnumFilter[lifecycle.State]{}},
		"kind":      {Kind: &query.EnumFilter[recipe.Kind]{}},
		"scopeType": {ScopeType: &query.EnumFilter[recipe.ScopeType]{}},
	}
	for searchName, find := range searches {
		for field, f := range filters {
			for nesting, nested := range map[string]recipe.Filter{
				"alone": f,
				"AND":   {And: []recipe.Filter{f}},
				"OR":    {Or: []recipe.Filter{f}},
				"NOT":   {Not: []recipe.Filter{f}},
			} {
				_, err := find(recipe.SearchInput{Filter: nested})
				require.ErrorIs(t, err, errcode.InvalidInput, "%s: %s %s", searchName, field, nesting)
			}
		}
	}
}
