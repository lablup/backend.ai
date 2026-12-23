package resourcepresetstore_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/resourcepreset"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	resourcepresetstore "github.com/lablup/backend.ai/internal/store/api/resourcepreset"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// presetSpec is the Spec the store searches with, which needs no database.
func presetSpec(t *testing.T) *search.Spec {
	t.Helper()
	spec, _ := resourcepresetstore.SpecOf(buildStore(t, nil, rbacstore.NewGate(rbacstore.NewReader(), rbacstore.Singletons{})))
	return spec
}

func TestFilterColumns(t *testing.T) {
	id, at, has := uuid.Must(uuid.NewV7()), time.Unix(0, 0), true
	name := &query.StringFilter{Equals: new("a")}
	labels := query.EntityLabelRelationFilter{Exists: &has}
	group := entity.NewID[entity.ResourceGroupKind](id)
	searchtest.CheckFilterColumns(t, presetSpec(t), resourcepresetstore.NewFilters(), map[string]searchtest.FilterCase[resourcepreset.Filter]{
		"EntityID": {
			Filter: resourcepreset.Filter{EntityID: &query.UUIDFilter{Equals: &id}},
			Want:   search.Eq(schema.ResourcePresetsID, entity.NewID[entity.ResourcePresetKind](id)),
		},
		"Name": {
			Filter: resourcepreset.Filter{Name: name},
			Want:   search.Match(schema.ResourcePresetsName, *name),
		},
		"ResourceGroupID": {
			Filter: resourcepreset.Filter{ResourceGroupID: &query.UUIDFilter{NotEquals: &id}},
			Want:   search.NotOrNull(schema.ResourcePresetsResourceGroupID, search.Eq(schema.ResourcePresetsResourceGroupID, group)),
		},
		"CreatedAt": {
			Filter: resourcepreset.Filter{CreatedAt: &query.TimeFilter{After: &at}},
			Want:   search.Time(schema.ResourcePresetsCreatedAt, query.TimeFilter{After: &at}),
		},
		"Labels": {
			Filter: resourcepreset.Filter{Labels: &labels},
			Want:   search.Labels(resourcepreset.Type(), labels),
		},
	})
}

// The resource group column may be NULL: a not operator matches the presets of no group too.
func TestResourceGroupFilterConditions(t *testing.T) {
	a, b := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	col := schema.ResourcePresetsResourceGroupID
	eq := func(id uuid.UUID) search.Cond { return search.Eq(col, entity.NewID[entity.ResourceGroupKind](id)) }
	orNull := func(c search.Cond) search.Cond { return search.NotOrNull(col, c) }
	both := search.Or(eq(a), eq(b))
	list := []uuid.UUID{a, b}
	for name, c := range map[string]struct {
		filter query.UUIDFilter
		want   *search.Cond // nil is an invalid filter
	}{
		"equals":         {query.UUIDFilter{Equals: &a}, new(eq(a))},
		"not equals":     {query.UUIDFilter{NotEquals: &a}, new(orNull(eq(a)))},
		"in":             {query.UUIDFilter{In: list}, &both},
		"not in":         {query.UUIDFilter{NotIn: list}, new(orNull(both))},
		"apply together": {query.UUIDFilter{NotEquals: &a, In: list}, new(search.And(orNull(eq(a)), both))},
		"no operator":    {query.UUIDFilter{}, new(search.Cond{})},
		"empty in":       {query.UUIDFilter{In: []uuid.UUID{}}, nil},
		"empty not in":   {query.UUIDFilter{NotIn: []uuid.UUID{}}, nil},
	} {
		got, err := statement(t, resourcepresetstore.NewFilters().Cond(resourcepreset.Filter{ResourceGroupID: &c.filter}))
		if c.want == nil {
			if !errors.Is(err, errcode.InvalidInput) {
				t.Errorf("%s: %v, want InvalidInput", name, err)
			}
			continue
		}
		want, wantErr := statement(t, *c.want)
		if err != nil || wantErr != nil || got.SQL != want.SQL || !reflect.DeepEqual(got.Args, want.Args) {
			t.Errorf("%s: %s %v, %v, want %s %v", name, got.SQL, got.Args, err, want.SQL, want.Args)
		}
	}
}

func statement(t *testing.T, c search.Cond) (search.Statement, error) {
	t.Helper()
	return presetSpec(t).Statement(search.Query{Where: c, Columns: []schema.AnyCol{schema.ResourcePresetsID}})
}
