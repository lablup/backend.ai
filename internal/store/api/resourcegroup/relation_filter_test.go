package resourcegroupstore_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
	resourcegroupstore "github.com/lablup/backend.ai/internal/store/api/resourcegroup"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

func relationSQL(t *testing.T, f resourcegroup.Filter) (string, error) {
	t.Helper()
	spec, err := search.NewSpec(search.SpecOptions{
		Table: schema.ResourceGroups, Entity: resourcegroup.Type(), ID: schema.ResourceGroupsID, CreatedAt: schema.ResourceGroupsCreatedAt,
	})
	if err != nil {
		t.Fatal(err)
	}
	st, err := spec.Statement(search.Query{
		Columns: []schema.AnyCol{schema.ResourceGroupsID}, Where: resourcegroupstore.FilterCond(f),
	})
	return st.SQL, err
}

func TestFilterReadsTheRelationsOfAResourceGroup(t *testing.T) {
	id := uuid.Must(uuid.NewV7())
	byID := &query.UUIDFilter{Equals: &id}
	tests := []struct {
		name   string
		filter resourcegroup.Filter
		want   string
	}{
		{"domains", resourcegroup.Filter{Domains: &query.Relation[resourcegroup.RelationFilter[entity.DomainKind]]{
			Some: &resourcegroup.RelationFilter[entity.DomainKind]{ScopeID: byID}}}, "domain_resource_group_relations"},
		{"projects", resourcegroup.Filter{Projects: &query.Relation[resourcegroup.RelationFilter[entity.ProjectKind]]{
			Some: &resourcegroup.RelationFilter[entity.ProjectKind]{ScopeID: byID}}}, "project_resource_group_relations"},
		{"users", resourcegroup.Filter{Users: &query.Relation[resourcegroup.RelationFilter[entity.UserKind]]{
			None: &resourcegroup.RelationFilter[entity.UserKind]{ScopeID: byID}}}, "user_resource_group_relations"},
		{"sessions", resourcegroup.Filter{Sessions: &query.Relation[resourcegroup.SessionFilter]{Exists: new(true)}}, "sessions"},
		{"deployments", resourcegroup.Filter{Deployments: &query.Relation[resourcegroup.DeploymentFilter]{
			Some: &resourcegroup.DeploymentFilter{Name: &query.StringFilter{Contains: new("web")}}}}, "deployments"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sql, err := relationSQL(t, tt.filter)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(sql, "EXISTS") || !strings.Contains(sql, tt.want) {
				t.Errorf("sql = %s, want an EXISTS on %s", sql, tt.want)
			}
		})
	}
}

func TestFilterRelationNeedsACondition(t *testing.T) {
	_, err := relationSQL(t, resourcegroup.Filter{Sessions: &query.Relation[resourcegroup.SessionFilter]{Some: &resourcegroup.SessionFilter{}}})
	if !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("an empty some: %v, want invalid input", err)
	}
	_, err = relationSQL(t, resourcegroup.Filter{Deployments: &query.Relation[resourcegroup.DeploymentFilter]{}})
	if !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("no mode: %v, want invalid input", err)
	}
}

func (e *env) searchIDs(t *testing.T, f resourcegroup.Filter) []entity.ResourceGroupID {
	t.Helper()
	res, err := e.store.GlobalSearch(e.admin, resourcegroup.SearchInput{Filter: f})
	if err != nil {
		t.Fatalf("GlobalSearch() = %v", err)
	}
	out := make([]entity.ResourceGroupID, len(res.Items))
	for i, rg := range res.Items {
		out[i] = rg.ID
	}
	return out
}

// A filter on the projects keeps the resource groups the project is related to.
func TestSearchFiltersByTheProjectsOfTheGroup(t *testing.T) {
	e := newEnv(t)
	linked, other := e.create(t, "linked"), e.create(t, "other")
	p := e.addProject(t)
	if _, err := e.store.Projects().Link(e.admin, resourcegroup.ProjectRelation{ScopeID: p, ResourceGroupID: linked.ID}); err != nil {
		t.Fatal(err)
	}
	id := p.UUID()
	got := e.searchIDs(t, resourcegroup.Filter{Projects: &query.Relation[resourcegroup.RelationFilter[entity.ProjectKind]]{
		Some: &resourcegroup.RelationFilter[entity.ProjectKind]{ScopeID: &query.UUIDFilter{Equals: &id}},
	}})
	if len(got) != 1 || got[0] != linked.ID {
		t.Errorf("projects some = %v, want only %v", got, linked.ID)
	}
	got = e.searchIDs(t, resourcegroup.Filter{Projects: &query.Relation[resourcegroup.RelationFilter[entity.ProjectKind]]{
		None: &resourcegroup.RelationFilter[entity.ProjectKind]{ScopeID: &query.UUIDFilter{Equals: &id}},
	}})
	if len(got) != 1 || got[0] != other.ID {
		t.Errorf("projects none = %v, want only %v", got, other.ID)
	}
}

// A filter on the sessions keeps the resource groups that have a session.
func TestSearchFiltersBySessionsOfTheGroup(t *testing.T) {
	e := newEnv(t)
	busy, idle := e.create(t, "busy"), e.create(t, "idle")
	e.sessionIn(t, sessionSeed{"s1", 0, busy, e.addProject(t)})
	got := e.searchIDs(t, resourcegroup.Filter{Sessions: &query.Relation[resourcegroup.SessionFilter]{Exists: new(true)}})
	if len(got) != 1 || got[0] != busy.ID {
		t.Errorf("sessions exists = %v, want only %v", got, busy.ID)
	}
	got = e.searchIDs(t, resourcegroup.Filter{Sessions: &query.Relation[resourcegroup.SessionFilter]{Exists: new(false)}})
	if len(got) != 1 || got[0] != idle.ID {
		t.Errorf("sessions not exists = %v, want only %v", got, idle.ID)
	}
	got = e.searchIDs(t, resourcegroup.Filter{Sessions: &query.Relation[resourcegroup.SessionFilter]{
		Some: &resourcegroup.SessionFilter{Name: &query.StringFilter{Equals: new("s1")}},
	}})
	if len(got) != 1 || got[0] != busy.ID {
		t.Errorf("sessions some = %v, want only %v", got, busy.ID)
	}
}
