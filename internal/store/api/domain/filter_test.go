package domainstore_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	domainstore "github.com/lablup/backend.ai/internal/store/api/domain"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// filterSpecs are Specs of the domains and the relations, enough to render a filter.
func filterSpecs(t *testing.T) (domains, relations *search.Spec) {
	t.Helper()
	domains, err := search.NewSpec(search.SpecOptions{Table: schema.Domains, Entity: domain.Type(), ID: schema.DomainsID, CreatedAt: schema.DomainsCreatedAt})
	if err != nil {
		t.Fatal(err)
	}
	relations, err = search.NewSpec(search.SpecOptions{Table: schema.DomainContainerRegistryRelations, Entity: domain.Type(),
		Key: []schema.AnyCol{schema.DomainContainerRegistryRelationsDomainID, schema.DomainContainerRegistryRelationsNamespaceID}})
	if err != nil {
		t.Fatal(err)
	}
	return domains, relations
}

// noWake is a Waker that does nothing.
type noWake struct{}

func (noWake) Notify(entity.Type) {}

// storeSpec is the Spec of a store built with no database.
func storeSpec(t *testing.T) *search.Spec {
	t.Helper()
	store, err := domainstore.New(domainstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(nil, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), rbacstore.Singletons{}), Audit: &recorder{}, Positions: writepos.New()},
		Graph:    graph.New(),
		History:  history.New(),
		Wakeup:   noWake{},
	})
	if err != nil {
		t.Fatal(err)
	}
	spec, _ := domainstore.SpecOf(store)
	return spec
}

func TestFilterColumns(t *testing.T) {
	spec := storeSpec(t)
	id, at, has := uuid.Must(uuid.NewV7()), time.Unix(0, 0), true
	name, notName := &query.StringFilter{Equals: new("a")}, &query.StringFilter{NotEquals: new("a")}
	labels := query.EntityLabelRelationFilter{Exists: &has}
	searchtest.CheckFilterColumns(t, spec, domainstore.NewFilters(), map[string]searchtest.FilterCase[domain.Filter]{
		"Name": {
			Filter: domain.Filter{Name: name},
			Want:   search.Match(schema.DomainsName, *name),
		},
		"Description": {
			Filter: domain.Filter{Description: notName},
			Want:   search.MatchNullable(schema.DomainsDescription, *notName),
		},
		"EntityID": {
			Filter: domain.Filter{EntityID: &query.UUIDFilter{Equals: &id}},
			Want:   search.Eq(schema.DomainsID, entity.NewID[entity.DomainKind](id)),
		},
		"State": {
			Filter: domain.Filter{State: &query.EnumFilter[lifecycle.State]{Equals: new(lifecycle.StateDeleted)}},
			Want:   search.Eq(schema.DomainsState, string(lifecycle.StateDeleted)),
		},
		"DesiredState": {
			Filter: domain.Filter{DesiredState: &query.EnumFilter[lifecycle.DesiredState]{NotEquals: new(lifecycle.DesiredPurged)}},
			Want:   search.NotOrNull(schema.DomainsDesiredState, search.Eq(schema.DomainsDesiredState, string(lifecycle.DesiredPurged))),
		},
		"CreatedAt": {
			Filter: domain.Filter{CreatedAt: &query.TimeFilter{After: &at}},
			Want:   search.Time(schema.DomainsCreatedAt, query.TimeFilter{After: &at}),
		},
		"UpdatedAt": {
			Filter: domain.Filter{UpdatedAt: &query.TimeFilter{After: &at}},
			Want:   search.Time(schema.DomainsUpdatedAt, query.TimeFilter{After: &at}),
		},
		"ContainerRegistries": {
			Filter: domain.Filter{ContainerRegistries: &domain.RegistryRelationFilter{Exists: &has}},
			Want:   search.Exists(schema.DomainContainerRegistryRelationsDomainID, search.Cond{}),
		},
		"Labels": {
			Filter: domain.Filter{Labels: &labels},
			Want:   search.Labels(domain.Type(), labels),
		},
	})
}

func TestRegistryFilterColumns(t *testing.T) {
	_, spec := filterSpecs(t)
	id := uuid.Must(uuid.NewV7())
	eq := &query.UUIDFilter{Equals: &id}
	searchtest.CheckFilterColumns(t, spec, domainstore.NewRegistryFilters(), map[string]searchtest.FilterCase[domain.RegistryFilter]{
		"DomainID": {
			Filter: domain.RegistryFilter{DomainID: eq},
			Want:   search.Eq(schema.DomainContainerRegistryRelationsDomainID, entity.NewID[entity.DomainKind](id)),
		},
		"RegistryID": {
			Filter: domain.RegistryFilter{RegistryID: eq},
			Want:   search.Eq(schema.DomainContainerRegistryRelationsNamespaceID, entity.NewID[entity.ContainerRegistryNamespaceKind](id)),
		},
	})
}

// enumCase is the filter of one operator set of an enum field and the condition it makes; a
// nil want is an invalid filter.
type enumCase struct {
	name   string
	filter domain.Filter
	want   *search.Cond
}

// stateCases are the cases of State, whose column is never NULL.
func stateCases() []enumCase {
	ready, deleted := lifecycle.StateReady, lifecycle.StateDeleted
	eq := func(s lifecycle.State) search.Cond { return search.Eq(schema.DomainsState, string(s)) }
	of := func(f query.EnumFilter[lifecycle.State]) domain.Filter { return domain.Filter{State: &f} }
	both := search.Or(eq(ready), eq(deleted))
	return []enumCase{
		{"equals", of(query.EnumFilter[lifecycle.State]{Equals: &ready}), new(eq(ready))},
		{"in", of(query.EnumFilter[lifecycle.State]{In: []lifecycle.State{ready, deleted}}), &both},
		{"not equals", of(query.EnumFilter[lifecycle.State]{NotEquals: &ready}), new(search.Not(eq(ready)))},
		{"not in", of(query.EnumFilter[lifecycle.State]{NotIn: []lifecycle.State{ready, deleted}}), new(search.Not(both))},
		{"operators apply together", of(query.EnumFilter[lifecycle.State]{Equals: &ready, NotEquals: &deleted}),
			new(search.And(eq(ready), search.Not(eq(deleted))))},
		{"no operator", of(query.EnumFilter[lifecycle.State]{}), nil},
		{"empty in", of(query.EnumFilter[lifecycle.State]{In: []lifecycle.State{}}), nil},
		{"empty not in", of(query.EnumFilter[lifecycle.State]{NotIn: []lifecycle.State{}}), nil},
	}
}

// desiredStateCases are the cases of DesiredState, whose column may be NULL: a not operator
// matches the NULL rows too.
func desiredStateCases() []enumCase {
	purged := lifecycle.DesiredPurged
	eq := search.Eq(schema.DomainsDesiredState, string(purged))
	of := func(f query.EnumFilter[lifecycle.DesiredState]) domain.Filter { return domain.Filter{DesiredState: &f} }
	list := []lifecycle.DesiredState{purged, purged}
	both := search.Or(eq, eq)
	orNull := func(c search.Cond) search.Cond { return search.NotOrNull(schema.DomainsDesiredState, c) }
	return []enumCase{
		{"equals", of(query.EnumFilter[lifecycle.DesiredState]{Equals: &purged}), &eq},
		{"in", of(query.EnumFilter[lifecycle.DesiredState]{In: list}), &both},
		{"not equals", of(query.EnumFilter[lifecycle.DesiredState]{NotEquals: &purged}), new(orNull(eq))},
		{"not in", of(query.EnumFilter[lifecycle.DesiredState]{NotIn: list}), new(orNull(both))},
		{"operators apply together", of(query.EnumFilter[lifecycle.DesiredState]{Equals: &purged, NotEquals: &purged}),
			new(search.And(eq, orNull(eq)))},
		{"no operator", of(query.EnumFilter[lifecycle.DesiredState]{}), nil},
		{"empty in", of(query.EnumFilter[lifecycle.DesiredState]{In: []lifecycle.DesiredState{}}), nil},
		{"empty not in", of(query.EnumFilter[lifecycle.DesiredState]{NotIn: []lifecycle.DesiredState{}}), nil},
	}
}

func TestEnumFilterConditions(t *testing.T) {
	spec, _ := filterSpecs(t)
	render := func(c search.Cond) (search.Statement, error) {
		return spec.Statement(search.Query{Where: c, Columns: []schema.AnyCol{schema.DomainsID}})
	}
	for field, cases := range map[string][]enumCase{"state": stateCases(), "desired state": desiredStateCases()} {
		for _, c := range cases {
			t.Run(field+": "+c.name, func(t *testing.T) {
				got, err := render(domainstore.NewFilters().Cond(c.filter))
				if c.want == nil {
					if !errors.Is(err, errcode.InvalidInput) {
						t.Fatalf("err = %v, want InvalidInput", err)
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				want, err := render(*c.want)
				if err != nil {
					t.Fatal(err)
				}
				if got.SQL != want.SQL || !reflect.DeepEqual(got.Args, want.Args) {
					t.Errorf("%s %v\nwant %s %v", got.SQL, got.Args, want.SQL, want.Args)
				}
			})
		}
	}
}
