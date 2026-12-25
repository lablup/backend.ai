package resourcegroupstore_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
	resourcegroupstore "github.com/lablup/backend.ai/internal/store/api/resourcegroup"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// domainOf returns the domain of the project.
func (e *env) domainOf(t *testing.T, p entity.ProjectID) entity.DomainID {
	t.Helper()
	var id uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `SELECT domain_id FROM projects WHERE id = $1`, p.UUID()).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.DomainKind](id)
}

func (e *env) linkProject(t *testing.T, p entity.ProjectID, rg resourcegroup.ResourceGroup) {
	t.Helper()
	if _, err := e.store.Projects().Link(e.admin, resourcegroup.ProjectRelation{ScopeID: p, ResourceGroupID: rg.ID}); err != nil {
		t.Fatal(err)
	}
}

func (e *env) linkDomain(t *testing.T, d entity.DomainID, rg resourcegroup.ResourceGroup) {
	t.Helper()
	if _, err := e.store.Domains().Link(e.admin, domainPair(d, rg)); err != nil {
		t.Fatal(err)
	}
}

func namesOf(items []resourcegroup.ResourceGroup) []string {
	out := make([]string, len(items))
	for i, rg := range items {
		out[i] = rg.Name
	}
	slices.Sort(out)
	return out
}

// A member of the project reads the active groups assigned to both the project and its domain:
// a group of the project only, a group of the domain only and an inactive group are left out.
func TestSearchUsableReturnsTheActiveGroupsOfTheProjectAndItsDomain(t *testing.T) {
	e := newEnv(t)
	p := e.addProject(t)
	d := e.domainOf(t, p)
	usable, other := e.create(t, "usable-a"), e.create(t, "usable-b")
	projectOnly, domainOnly, inactive, unlinked := e.create(t, "project-only"), e.create(t, "domain-only"), e.create(t, "inactive"), e.create(t, "unlinked")
	for _, rg := range []resourcegroup.ResourceGroup{usable, other, projectOnly, inactive} {
		e.linkProject(t, p, rg)
	}
	for _, rg := range []resourcegroup.ResourceGroup{usable, other, domainOnly, inactive} {
		e.linkDomain(t, d, rg)
	}
	off := false
	if _, err := e.store.Update(e.admin, inactive.ID, resourcegroup.UpdateInput{IsActive: &off}); err != nil {
		t.Fatal(err)
	}
	cluster := e.addCluster(t, "shared")
	if _, err := e.store.Update(e.admin, usable.ID, clusterInput(cluster, "b", "a")); err != nil {
		t.Fatal(err)
	}
	// A group of another project of another domain does not count.
	e.linkProject(t, e.addProject(t), unlinked)

	_, userID := e.addUser(t)
	member := e.userWithRole(t, userID, roleGrant{ScopeType: entity.ProjectKind{}.Type(), ScopeID: p.UUID(), On: entity.ProjectKind{}.Type(), Perm: rbac.PermissionRead})

	res, err := e.store.SearchUsable(member, p, resourcegroup.SearchInput{})
	if err != nil || res.Total != 2 || !slices.Equal(namesOf(res.Items), []string{"usable-a", "usable-b"}) {
		t.Fatalf("SearchUsable = %v (total %d), %v, want usable-a and usable-b", namesOf(res.Items), res.Total, err)
	}
	for _, rg := range res.Items {
		if rg.ID == usable.ID {
			checkCluster(t, rg, &cluster, "b", "a")
		} else {
			checkCluster(t, rg, nil)
		}
	}
}

// The group of a project that is not assigned to the domain of the project is not usable, even
// when another domain has it.
func TestSearchUsableLeavesOutTheGroupOfAnotherDomain(t *testing.T) {
	e := newEnv(t)
	p := e.addProject(t)
	rg := e.create(t, "other-domain")
	e.linkProject(t, p, rg)
	e.linkDomain(t, e.addDomain(t), rg)

	res, err := e.store.SearchUsable(e.admin, p, resourcegroup.SearchInput{})
	if err != nil || res.Total != 0 || len(res.Items) != 0 {
		t.Fatalf("SearchUsable = %v, %v, want none", namesOf(res.Items), err)
	}
}

func TestSearchUsableTakesTheFilterAndTheOrder(t *testing.T) {
	e := newEnv(t)
	p := e.addProject(t)
	d := e.domainOf(t, p)
	for _, name := range []string{"cpu-b", "cpu-a", "gpu"} {
		rg := e.create(t, name)
		e.linkProject(t, p, rg)
		e.linkDomain(t, d, rg)
	}
	prefix := "cpu"
	res, err := e.store.SearchUsable(e.admin, p, resourcegroup.SearchInput{
		Filter: resourcegroup.Filter{Name: &query.StringFilter{StartsWith: &prefix}},
		Order:  []query.Order[resourcegroup.OrderField]{{Field: resourcegroup.OrderName, Direction: query.Asc}},
	})
	if err != nil || res.Total != 2 || len(res.Items) != 2 || res.Items[0].Name != "cpu-a" || res.Items[1].Name != "cpu-b" {
		t.Fatalf("SearchUsable = %v (total %d), %v, want cpu-a, cpu-b", namesOf(res.Items), res.Total, err)
	}
}

// A user who cannot read the project is refused.
func TestSearchUsableNeedsTheReadOfTheProject(t *testing.T) {
	e := newEnv(t)
	p := e.addProject(t)
	if _, err := e.store.SearchUsable(e.user, p, resourcegroup.SearchInput{}); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("SearchUsable = %v, want Forbidden", err)
	}
}

// The condition reads the relations of the project and of the domain of the project, and the
// active flag, in one statement.
func TestUsableCondReadsTheProjectTheDomainOfTheProjectAndTheActiveFlag(t *testing.T) {
	spec, err := search.NewSpec(search.SpecOptions{
		Table: schema.ResourceGroups, Entity: resourcegroup.Type(), ID: schema.ResourceGroupsID, CreatedAt: schema.ResourceGroupsCreatedAt,
	})
	if err != nil {
		t.Fatal(err)
	}
	st, err := spec.Statement(search.Query{
		Columns: []schema.AnyCol{schema.ResourceGroupsID},
		Where:   resourcegroupstore.UsableCond(entity.NewID[entity.ProjectKind](uuid.Must(uuid.NewV7()))),
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"project_resource_group_relations", "domain_resource_group_relations", "projects", "is_active"} {
		if !strings.Contains(st.SQL, want) {
			t.Errorf("statement lacks %q: %s", want, st.SQL)
		}
	}
}

// A member with the roles of the project_member preset in the project scope (the READ of the
// project and of the resource group) reads the usable groups and then their Info.
func TestSearchUsableThenInfoPassForAProjectMember(t *testing.T) {
	e := newEnv(t)
	p := e.addProject(t)
	rg := e.create(t, "member-usable")
	e.linkProject(t, p, rg)
	e.linkDomain(t, e.domainOf(t, p), rg)
	_, userID := e.addUser(t)
	scope := entity.ProjectKind{}.Type()
	e.userWithRole(t, userID, roleGrant{ScopeType: scope, ScopeID: p.UUID(), On: resourcegroup.Type(), Perm: rbac.PermissionRead})
	member := e.userWithRole(t, userID, roleGrant{ScopeType: scope, ScopeID: p.UUID(), On: scope, Perm: rbac.PermissionRead})

	res, err := e.store.SearchUsable(member, p, resourcegroup.SearchInput{})
	if err != nil || len(res.Items) != 1 || res.Items[0].ID != rg.ID {
		t.Fatalf("SearchUsable = %v, %v, want member-usable", namesOf(res.Items), err)
	}
	infos, err := e.store.Info(member, []entity.ResourceGroupID{res.Items[0].ID})
	if err != nil || len(infos.Failed) != 0 || len(infos.Successes) != 1 {
		t.Fatalf("Info = %+v, %v, want the info of the group", infos, err)
	}
}
