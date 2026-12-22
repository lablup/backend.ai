package resourcepolicystore

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/resourcepolicy"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

func policySpec(t *testing.T) *search.Spec {
	t.Helper()
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.ResourcePolicies,
		Entity:    resourcepolicy.Type(),
		ID:        schema.ResourcePoliciesID,
		CreatedAt: schema.ResourcePoliciesCreatedAt,
	})
	if err != nil {
		t.Fatal(err)
	}
	return spec
}

func statement(t *testing.T, f resourcepolicy.Filter) (search.Statement, error) {
	t.Helper()
	return policySpec(t).Statement(search.Query{Where: filterCond(f, nil), Columns: []schema.AnyCol{schema.ResourcePoliciesID}})
}

func TestPolicyRelationSQL(t *testing.T) {
	name := "alice"
	no := false
	tests := []struct {
		name   string
		filter resourcepolicy.Filter
		want   string
	}{
		{"users some", resourcepolicy.Filter{Users: &query.Relation[resourcepolicy.UserFilter]{Some: &resourcepolicy.UserFilter{Username: &query.StringFilter{Equals: &name}}}},
			`EXISTS (SELECT 1 FROM "users" AS "r1" WHERE "r1"."resource_policy_id" = "resource_policies"."id" AND (("r1"."username" = $1) AND "r1"."state" = $2))`},
		{"users not exists", resourcepolicy.Filter{Users: &query.Relation[resourcepolicy.UserFilter]{Exists: &no}},
			`NOT (EXISTS (SELECT 1 FROM "users" AS "r1" WHERE "r1"."resource_policy_id" = "resource_policies"."id" AND "r1"."state" = $1))`},
		{"projects some", resourcepolicy.Filter{Projects: &query.Relation[resourcepolicy.ProjectFilter]{Some: &resourcepolicy.ProjectFilter{Name: &query.StringFilter{Equals: &name}}}},
			`EXISTS (SELECT 1 FROM "projects" AS "r1" WHERE "r1"."resource_policy_id" = "resource_policies"."id" AND (("r1"."name" = $1) AND "r1"."state" = $2))`},
		{"domains none", resourcepolicy.Filter{Domains: &query.Relation[resourcepolicy.DomainFilter]{None: &resourcepolicy.DomainFilter{Name: &query.StringFilter{Equals: &name}}}},
			`NOT (EXISTS (SELECT 1 FROM "domains" AS "r1" WHERE "r1"."resource_policy_id" = "resource_policies"."id" AND (("r1"."name" = $1) AND "r1"."state" = $2)))`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			st, err := statement(t, tc.filter)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(st.SQL, tc.want) {
				t.Errorf("sql = %s, want it to hold %s", st.SQL, tc.want)
			}
		})
	}
}

func TestPolicyRelationRejectsAnEmptyFilter(t *testing.T) {
	for name, f := range map[string]resourcepolicy.Filter{
		"users no mode":  {Users: &query.Relation[resourcepolicy.UserFilter]{}},
		"users empty":    {Users: &query.Relation[resourcepolicy.UserFilter]{Some: &resourcepolicy.UserFilter{}}},
		"projects empty": {Projects: &query.Relation[resourcepolicy.ProjectFilter]{Every: &resourcepolicy.ProjectFilter{}}},
		"domains empty":  {Domains: &query.Relation[resourcepolicy.DomainFilter]{None: &resourcepolicy.DomainFilter{}}},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := statement(t, f); err == nil {
				t.Fatal("want an error")
			}
		})
	}
}

func TestPolicyRelationLimitsTheRowsToTheReadableIDs(t *testing.T) {
	no := false
	f := resourcepolicy.Filter{Users: &query.Relation[resourcepolicy.UserFilter]{Exists: &no}}
	readable := []entity.UserID{entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))}
	st, err := policySpec(t).Statement(search.Query{Where: filterCond(f, &relatedLimit{users: &readable}), Columns: []schema.AnyCol{schema.ResourcePoliciesID}})
	if err != nil {
		t.Fatal(err)
	}
	want := `"r1"."id" = ANY(`
	if !strings.Contains(st.SQL, want) {
		t.Errorf("sql = %s, want it to hold %s", st.SQL, want)
	}
}

func TestUsedRelationsLooksIntoNestedFilters(t *testing.T) {
	yes := true
	nested := resourcepolicy.Filter{Or: []resourcepolicy.Filter{{Not: []resourcepolicy.Filter{{Projects: &query.Relation[resourcepolicy.ProjectFilter]{Exists: &yes}}}}}}
	if got := usedRelations(nested); got != (relationUse{projects: true}) {
		t.Errorf("used = %+v, want projects only", got)
	}
	if got := usedRelations(resourcepolicy.Filter{}); got != (relationUse{}) {
		t.Errorf("used = %+v, want none", got)
	}
}

func TestPolicyRelationKeepsTheLimitOfAModeThatNamesNoState(t *testing.T) {
	deleted := lifecycle.State("deleted")
	state := &query.EnumFilter[lifecycle.State]{Equals: &deleted}
	name := "a"
	f := resourcepolicy.Filter{Users: &query.Relation[resourcepolicy.UserFilter]{
		Some: &resourcepolicy.UserFilter{State: state},
		None: &resourcepolicy.UserFilter{Username: &query.StringFilter{Equals: &name}},
	}}
	st, err := statement(t, f)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(st.SQL, `"r1"."state" =`); n < 2 {
		t.Errorf("sql = %s, want the state of the some filter and the ready limit of the none filter", st.SQL)
	}
}

func TestPolicyDomainDescriptionFilterKeepsTheNullRows(t *testing.T) {
	text := "about"
	for name, c := range map[string]struct {
		filter query.StringFilter
		null   bool
	}{
		"equals":     {query.StringFilter{Equals: &text}, false},
		"not equals": {query.StringFilter{NotEquals: &text}, true},
	} {
		st, err := statement(t, resourcepolicy.Filter{Domains: &query.Relation[resourcepolicy.DomainFilter]{Some: &resourcepolicy.DomainFilter{Description: &c.filter}}})
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(st.SQL, `"description" IS NULL OR NOT`); got != c.null {
			t.Errorf("%s: matches NULL = %v, want %v: %s", name, got, c.null, st.SQL)
		}
	}
}
