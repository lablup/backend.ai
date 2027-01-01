package resourceallocationstore

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/resourceallocation"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// The conditions of the fields that read no other table first. SlotName and ResourceGroupID
// read the database and are tested on it.
func TestFilterConditions(t *testing.T) {
	s, err := New(Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(nil, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), rbacstore.Singletons{}), Audit: noAudit{}, Positions: writepos.New()},
	})
	if err != nil {
		t.Fatal(err)
	}
	a, b := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	list := []uuid.UUID{a, b}
	at := time.Unix(0, 0)
	one := query.Decimal("1")
	idEq := func(id uuid.UUID) search.Cond { return search.Eq(schema.ResourceAllocationsID, id) }
	kernelEq := func(id uuid.UUID) search.Cond {
		return search.And(search.Not(search.IsNull(kernelIDCol)), search.Eq(kernelIDCol, entity.NewFieldID[entity.KernelKind](id)))
	}
	type filter = resourceallocation.Filter
	ids := func(f query.UUIDFilter) filter { return filter{ID: &f} }
	kernels := func(f query.UUIDFilter) filter { return filter{KernelID: &f} }
	x, y := ids(query.UUIDFilter{Equals: &a}), ids(query.UUIDFilter{Equals: &b})
	cases := map[string]struct {
		filter filter
		want   *search.Cond // nil is an invalid filter
	}{
		"zero":          {filter{}, new(search.Cond{})},
		"id equals":     {x, new(idEq(a))},
		"id not equals": {ids(query.UUIDFilter{NotEquals: &a}), new(search.Not(idEq(a)))},
		"id in":         {ids(query.UUIDFilter{In: list}), new(search.Or(idEq(a), idEq(b)))},
		"id not in":     {ids(query.UUIDFilter{NotIn: list}), new(search.Not(search.Or(idEq(a), idEq(b))))},
		"id operators apply together": {ids(query.UUIDFilter{NotEquals: &a, In: list}),
			new(search.And(search.Not(idEq(a)), search.Or(idEq(a), idEq(b))))},
		"id no operator": {ids(query.UUIDFilter{}), new(search.Cond{})},
		"id empty in":    {ids(query.UUIDFilter{In: []uuid.UUID{}}), nil},
		"kernel equals":  {kernels(query.UUIDFilter{Equals: &a}), new(kernelEq(a))},
		"kernel not in":  {kernels(query.UUIDFilter{NotIn: list}), new(search.Not(search.Or(kernelEq(a), kernelEq(b))))},
		"requested": {filter{Requested: &query.DecimalFilter{NotEquals: &one}},
			new(search.Numeric(schema.ResourceAllocationsRequested, query.DecimalFilter{NotEquals: &one}))},
		// used and freed_at may be NULL: only a not operator tells a nullable condition apart.
		"used": {filter{Used: &query.DecimalFilter{NotEquals: &one}},
			new(search.NumericNullable(schema.ResourceAllocationsUsed, query.DecimalFilter{NotEquals: &one}))},
		"freed at": {filter{FreedAt: &query.TimeFilter{NotEquals: &at}},
			new(search.TimeNullable(schema.ResourceAllocationsFreedAt, query.TimeFilter{NotEquals: &at}))},
		"fields apply together": {filter{ID: x.ID, KernelID: &query.UUIDFilter{Equals: &b}}, new(search.And(idEq(a), kernelEq(b)))},
		"and":                   {filter{And: []filter{x, y}}, new(search.And(idEq(a), idEq(b)))},
		"or":                    {filter{Or: []filter{x, y}}, new(search.Or(idEq(a), idEq(b)))},
		"not is none of them":   {filter{Not: []filter{x, y}}, new(search.Not(search.Or(idEq(a), idEq(b))))},
		"empty or":              {filter{Or: []filter{}}, nil},
	}
	statement := func(c search.Cond) (search.Statement, error) {
		return s.spec.Statement(search.Query{Where: c, Columns: []schema.AnyCol{schema.ResourceAllocationsID}})
	}
	for name, c := range cases {
		// No case reads the database, so there is no transaction.
		cond, err := s.cond(t.Context(), nil, c.filter, true)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got, err := statement(cond)
		if c.want == nil {
			if !errors.Is(err, errcode.InvalidInput) {
				t.Errorf("%s: %v, want InvalidInput", name, err)
			}
			continue
		}
		want, wantErr := statement(*c.want)
		if err != nil || wantErr != nil || got.SQL != want.SQL || !reflect.DeepEqual(got.Args, want.Args) {
			t.Errorf("%s: %s %v, %v, want %s %v", name, got.SQL, got.Args, err, want.SQL, want.Args)
		}
	}
}
