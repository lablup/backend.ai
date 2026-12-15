package search_test

import (
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

func strPtr(s string) *string { return &s }

// TestLabelsInAScopedSearch uses the condition on the labels in a scoped search of the items:
// the items of the owners o1 and o2 that carry a label of the entity type "item".
//
//	1: color=red size=big   (o1)   2: color=blue (o1)   3: color=red (o2)
//	4, 5: no label (o2, o1)        6: color=red (o3)
//	7: color=red, but of the type "user" (o3)
func TestLabelsInAScopedSearch(t *testing.T) {
	pool := seed(t)
	add := func(typ string, n int, key, value string) {
		t.Helper()
		if _, err := pool.Exec(t.Context(),
			`INSERT INTO entity_labels (entity_type, entity_id, key, value) VALUES ($1, $2, $3, $4)`, typ, uid(n), key, value); err != nil {
			t.Fatal(err)
		}
	}
	add("item", 1, "color", "red")
	add("item", 1, "size", "big")
	add("item", 2, "color", "blue")
	add("item", 3, "color", "red")
	add("item", 6, "color", "red")
	add("user", 7, "color", "red")
	s := newSpec(t)
	scope := func(n int) entity.RuntimeID { return entity.RuntimeID{Type: ownerEntity, UUID: uid(100 + n)} }
	eq := func(v string) *query.StringFilter { return &query.StringFilter{Equals: strPtr(v)} }
	yes, no := true, false

	cases := []struct {
		name   string
		scopes []entity.RuntimeID
		filter query.EntityLabelRelationFilter
		want   []int
	}{
		{"some, in the scopes o1 and o2", []entity.RuntimeID{scope(1), scope(2)},
			query.EntityLabelRelationFilter{Some: &query.EntityLabelFilter{Key: eq("color"), Value: eq("red")}}, []int{3, 1}},
		{"some: the key and the value are of the same label", []entity.RuntimeID{scope(1), scope(2)},
			query.EntityLabelRelationFilter{Some: &query.EntityLabelFilter{Key: eq("size"), Value: eq("red")}}, []int{}},
		{"none, in the scope o1", []entity.RuntimeID{scope(1)},
			query.EntityLabelRelationFilter{None: &query.EntityLabelFilter{Key: eq("color"), Value: eq("red")}}, []int{5, 2}},
		{"every, with the item that has no label", []entity.RuntimeID{scope(1)},
			query.EntityLabelRelationFilter{Every: &query.EntityLabelFilter{Key: eq("color")}}, []int{5, 2}},
		{"exists true", []entity.RuntimeID{scope(1), scope(2)},
			query.EntityLabelRelationFilter{Exists: &yes}, []int{3, 2, 1}},
		{"exists false", []entity.RuntimeID{scope(1), scope(2), scope(3)},
			query.EntityLabelRelationFilter{Exists: &no}, []int{7, 5, 4}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			q := globalQuery(nil, query.Page{}, search.Labels("item", c.filter))
			res, err := search.New(s, itemScanner{}).Scoped(t.Context(), pool, c.scopes, q)
			if err != nil {
				t.Fatal(err)
			}
			if got := ordinals(res.Items); !slices.Equal(got, c.want) {
				t.Errorf("items = %v, want %v", got, c.want)
			}
			if res.Total != len(c.want) {
				t.Errorf("total = %d, want %d", res.Total, len(c.want))
			}
		})
	}
}

// TestLabelFilterFields filters the items by each field of a label filter, in a global search.
//
//	1: color=red, created T0   2: color=blue, created T0+1h, updated T0+2h   3: no label
func TestLabelFilterFields(t *testing.T) {
	pool := seed(t)
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	ids := map[int]uuid.UUID{}
	add := func(n int, value string, created, updated time.Time) {
		t.Helper()
		var id uuid.UUID
		err := pool.QueryRow(t.Context(),
			`INSERT INTO entity_labels (entity_type, entity_id, key, value, created_at, updated_at) VALUES ('item', $1, 'color', $2, $3, $4) RETURNING id`,
			uid(n), value, created, updated).Scan(&id)
		if err != nil {
			t.Fatal(err)
		}
		ids[n] = id
	}
	add(1, "red", t0, t0)
	add(2, "blue", t0.Add(time.Hour), t0.Add(2*time.Hour))
	s := newSpec(t)
	some := func(f query.EntityLabelFilter) query.EntityLabelRelationFilter {
		return query.EntityLabelRelationFilter{Some: &f}
	}
	after, before := t0.Add(30*time.Minute), t0.Add(90*time.Minute)
	cases := []struct {
		name   string
		filter query.EntityLabelFilter
		want   []int
	}{
		{"entityType equals", query.EntityLabelFilter{EntityType: &query.StringFilter{Equals: strPtr("item")}}, []int{2, 1}},
		{"entityType of another type", query.EntityLabelFilter{EntityType: &query.StringFilter{Equals: strPtr("user")}}, []int{}},
		{"entityId equals", query.EntityLabelFilter{EntityID: &query.UUIDFilter{Equals: ptr(uid(1))}}, []int{1}},
		{"entityId in", query.EntityLabelFilter{EntityID: &query.UUIDFilter{In: []uuid.UUID{uid(1), uid(2)}}}, []int{2, 1}},
		{"entityId notIn", query.EntityLabelFilter{EntityID: &query.UUIDFilter{NotIn: []uuid.UUID{uid(1)}}}, []int{2}},
		{"entityId notEquals", query.EntityLabelFilter{EntityID: &query.UUIDFilter{NotEquals: ptr(uid(2))}}, []int{1}},
		{"fieldId equals", query.EntityLabelFilter{FieldID: &query.UUIDFilter{Equals: ptr(ids[2])}}, []int{2}},
		{"fieldId in", query.EntityLabelFilter{FieldID: &query.UUIDFilter{In: []uuid.UUID{ids[1]}}}, []int{1}},
		{"fieldId notIn", query.EntityLabelFilter{FieldID: &query.UUIDFilter{NotIn: []uuid.UUID{ids[1]}}}, []int{2}},
		{"createdAt after", query.EntityLabelFilter{CreatedAt: &query.TimeFilter{After: &after}}, []int{2}},
		{"createdAt before", query.EntityLabelFilter{CreatedAt: &query.TimeFilter{Before: &after}}, []int{1}},
		{"updatedAt after", query.EntityLabelFilter{UpdatedAt: &query.TimeFilter{After: &before}}, []int{2}},
		{"updatedAt before", query.EntityLabelFilter{UpdatedAt: &query.TimeFilter{Before: &before}}, []int{1}},
		{"createdAt and updatedAt of the same label", query.EntityLabelFilter{
			CreatedAt: &query.TimeFilter{Before: &after}, UpdatedAt: &query.TimeFilter{After: &before}}, []int{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			q := globalQuery(nil, query.Page{}, search.Labels("item", some(c.filter)))
			res, err := search.New(s, itemScanner{}).Global(t.Context(), pool, q)
			if err != nil {
				t.Fatal(err)
			}
			if got := ordinals(res.Items); !slices.Equal(got, c.want) {
				t.Errorf("items = %v, want %v", got, c.want)
			}
		})
	}

	invalid := map[string]query.EntityLabelRelationFilter{
		"entityId with an empty in":    some(query.EntityLabelFilter{EntityID: &query.UUIDFilter{In: []uuid.UUID{}}}),
		"fieldId with an empty in":     some(query.EntityLabelFilter{FieldID: &query.UUIDFilter{In: []uuid.UUID{}}}),
		"entityId with an empty notIn": some(query.EntityLabelFilter{EntityID: &query.UUIDFilter{NotIn: []uuid.UUID{}}}),
		"entityType with no operator":  some(query.EntityLabelFilter{EntityType: &query.StringFilter{}}),
		"createdAt with no operator":   some(query.EntityLabelFilter{CreatedAt: &query.TimeFilter{}}),
	}
	for name, f := range invalid {
		t.Run("invalid: "+name, func(t *testing.T) {
			q := globalQuery(nil, query.Page{}, search.Labels("item", f))
			_, err := search.New(s, itemScanner{}).Global(t.Context(), pool, q)
			wantKind(t, err, errcode.InvalidInput)
		})
	}
	t.Run("invalid: no entity type", func(t *testing.T) {
		q := globalQuery(nil, query.Page{}, search.Labels("", query.EntityLabelRelationFilter{Exists: ptr(true)}))
		_, err := search.New(s, itemScanner{}).Global(t.Context(), pool, q)
		wantKind(t, err, errcode.InvalidInput)
	})
}
