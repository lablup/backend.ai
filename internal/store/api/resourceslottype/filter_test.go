package resourceslottypestore_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/resourceslottype"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	resourceslottypestore "github.com/lablup/backend.ai/internal/store/api/resourceslottype"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// slotTypeSpec is the Spec the store searches with, which needs no database.
func slotTypeSpec(t *testing.T) *search.Spec {
	t.Helper()
	spec, _ := resourceslottypestore.SpecOf(buildStore(t, nil, rbacstore.NewGate(rbacstore.NewReader(), rbacstore.Singletons{})))
	return spec
}

func TestFilterColumns(t *testing.T) {
	id, has := uuid.Must(uuid.NewV7()), true
	name := stringEq("a")
	labels := query.EntityLabelRelationFilter{Exists: &has}
	searchtest.CheckFilterColumns(t, slotTypeSpec(t), resourceslottypestore.NewFilters(), map[string]searchtest.FilterCase[resourceslottype.Filter]{
		"EntityID": {
			Filter: resourceslottype.Filter{EntityID: &query.UUIDFilter{Equals: &id}},
			Want:   search.Eq(schema.ResourceSlotTypesID, entity.NewID[entity.ResourceSlotTypeKind](id)),
		},
		"SlotName": {
			Filter: resourceslottype.Filter{SlotName: name},
			Want:   search.Match(schema.ResourceSlotTypesSlotName, *name),
		},
		"SlotType": {
			Filter: resourceslottype.Filter{SlotType: &query.EnumFilter[resourceslottype.Kind]{Equals: new(resourceslottype.KindCount)}},
			Want:   search.Eq(schema.ResourceSlotTypesSlotType, string(resourceslottype.KindCount)),
		},
		"DisplayName": {
			Filter: resourceslottype.Filter{DisplayName: name},
			Want:   search.Match(schema.ResourceSlotTypesDisplayName, *name),
		},
		"Enabled": {
			Filter: resourceslottype.Filter{Enabled: &has},
			Want:   search.Eq(schema.ResourceSlotTypesEnabled, true),
		},
		"Required": {
			Filter: resourceslottype.Filter{Required: &has},
			Want:   search.Eq(schema.ResourceSlotTypesRequired, true),
		},
		"Labels": {
			Filter: resourceslottype.Filter{Labels: &labels},
			Want:   search.Labels(resourceslottype.Type(), labels),
		},
	})
}

func TestSlotTypeFilterConditions(t *testing.T) {
	count, bytes := resourceslottype.KindCount, resourceslottype.KindBytes
	eq := func(k resourceslottype.Kind) search.Cond {
		return search.Eq(schema.ResourceSlotTypesSlotType, string(k))
	}
	both := search.Or(eq(count), eq(bytes))
	list := []resourceslottype.Kind{count, bytes}
	type kinds = query.EnumFilter[resourceslottype.Kind]
	for name, c := range map[string]struct {
		filter kinds
		want   *search.Cond // nil is an invalid filter
	}{
		"equals":         {kinds{Equals: &count}, new(eq(count))},
		"not equals":     {kinds{NotEquals: &count}, new(search.Not(eq(count)))},
		"in":             {kinds{In: list}, &both},
		"not in":         {kinds{NotIn: list}, new(search.Not(both))},
		"apply together": {kinds{Equals: &count, NotEquals: &bytes}, new(search.And(eq(count), search.Not(eq(bytes))))},
		"no operator":    {kinds{}, new(search.Cond{})},
		"empty in":       {kinds{In: []resourceslottype.Kind{}}, nil},
		"empty not in":   {kinds{NotIn: []resourceslottype.Kind{}}, nil},
	} {
		got, err := statement(t, resourceslottypestore.NewFilters().Cond(resourceslottype.Filter{SlotType: &c.filter}))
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
	return slotTypeSpec(t).Statement(search.Query{Where: c, Columns: []schema.AnyCol{schema.ResourceSlotTypesID}})
}
