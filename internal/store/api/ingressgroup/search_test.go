package ingressgroupstore_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressgroup"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

func names(res query.Result[ingressgroup.IngressGroup]) []string {
	out := make([]string, len(res.Items))
	for i, v := range res.Items {
		out[i] = v.Name
	}
	return out
}

func TestSearch(t *testing.T) {
	e := newEnv(t)
	domain := seed.NewDomain(t, e.pool, seed.Domain{})
	project := seed.NewProject(t, e.pool, seed.Project{Domain: domain})
	other := seed.NewProject(t, e.pool, seed.Project{Domain: domain})
	member := seed.NewUser(t, e.pool, seed.User{Domain: domain})
	seed.NewRole(t, e.pool, seed.Role{Scope: project.Runtime(), Users: []entity.UserID{member},
		Grants: []seed.Grant{{On: entity.ProjectKind{}.Type(), Perm: rbac.PermissionRead}}})
	user := userCtx(member, rbac.User)

	create := func(name string, purpose ingressgroup.Purpose, holders ...entity.RuntimeID) {
		in := input(name)
		in.Purpose = purpose
		got, err := e.store.Create(e.admin, in)
		if err != nil {
			t.Fatal(err)
		}
		for _, holder := range holders {
			e.allow(t, allow{group: got.ID, holder: holder})
		}
	}
	create("a-both", ingressgroup.PurposeAuthenticated, domain.Runtime(), project.Runtime())
	create("b-both", ingressgroup.PurposePublic, domain.Runtime(), project.Runtime())
	create("domain-only", ingressgroup.PurposePublic, domain.Runtime())
	create("project-only", ingressgroup.PurposePublic, project.Runtime())
	create("other-project", ingressgroup.PurposePublic, domain.Runtime(), other.Runtime())

	byName := []query.Order[ingressgroup.OrderField]{{Field: ingressgroup.OrderName, Direction: query.Asc}}
	public := ingressgroup.PurposePublic
	publicOnly := ingressgroup.Filter{Purpose: &query.EnumFilter[ingressgroup.Purpose]{Equals: &public}}

	res, err := e.store.GlobalSearch(e.admin, ingressgroup.SearchInput{Filter: publicOnly, Order: byName})
	want := []string{"b-both", "default-public", "domain-only", "other-project", "project-only"}
	if err != nil || !slices.Equal(names(res), want) || res.Total != len(want) {
		t.Errorf("GlobalSearch of public = %v, %d, %v; want %v", names(res), res.Total, err, want)
	}
	if _, err := e.store.GlobalSearch(user, ingressgroup.SearchInput{}); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("GlobalSearch as a user = %v, want Forbidden", err)
	}

	for _, ctx := range []struct {
		who string
		res func() (query.Result[ingressgroup.IngressGroup], error)
	}{
		{"a member", func() (query.Result[ingressgroup.IngressGroup], error) {
			return e.store.SearchUsable(user, project, ingressgroup.SearchInput{Order: byName})
		}},
		{"a superadmin", func() (query.Result[ingressgroup.IngressGroup], error) {
			return e.store.SearchUsable(e.admin, project, ingressgroup.SearchInput{Order: byName})
		}},
	} {
		res, err := ctx.res()
		if err != nil || !slices.Equal(names(res), []string{"a-both", "b-both"}) || res.Total != 2 {
			t.Errorf("SearchUsable as %s = %v, %d, %v; want the groups of both", ctx.who, names(res), res.Total, err)
		}
	}

	res, err = e.store.SearchUsable(user, project, ingressgroup.SearchInput{Order: byName, Page: query.Page{Limit: new(1), Offset: new(1)}})
	if err != nil || !slices.Equal(names(res), []string{"b-both"}) || res.Total != 2 || res.HasNext || !res.HasPrevious {
		t.Errorf("the second page = %+v, %v; want b-both of 2", res, err)
	}
	res, err = e.store.SearchUsable(user, project, ingressgroup.SearchInput{Filter: publicOnly})
	if err != nil || !slices.Equal(names(res), []string{"b-both"}) {
		t.Errorf("SearchUsable of public = %v, %v; want b-both", names(res), err)
	}
	if _, err := e.store.SearchUsable(user, other, ingressgroup.SearchInput{}); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("SearchUsable of another project = %v, want Forbidden", err)
	}
}

// The allowed groups of a domain or a project are those linked to it itself, whether or not the
// other of the two is linked.
func TestSearchAllowed(t *testing.T) {
	e := newEnv(t)
	domain := seed.NewDomain(t, e.pool, seed.Domain{})
	project := seed.NewProject(t, e.pool, seed.Project{Domain: domain})
	member := seed.NewUser(t, e.pool, seed.User{Domain: domain})
	outsider := seed.NewUser(t, e.pool, seed.User{Domain: domain})
	seed.NewRole(t, e.pool, seed.Role{Scope: project.Runtime(), Users: []entity.UserID{member},
		Grants: []seed.Grant{{On: ingressgroup.Type(), Perm: rbac.PermissionRead}}})
	seed.NewRole(t, e.pool, seed.Role{Scope: domain.Runtime(), Users: []entity.UserID{member},
		Grants: []seed.Grant{{On: ingressgroup.Type(), Perm: rbac.PermissionRead}}})

	group := func(name string) ingressgroup.IngressGroup {
		got, err := e.store.Create(e.admin, input(name))
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	byDomain, byProject := group("domain-only"), group("project-only")
	onDomain := ingressgroup.DomainRelation{HolderID: domain, IngressGroupID: byDomain.ID}
	onProject := ingressgroup.ProjectRelation{HolderID: project, IngressGroupID: byProject.ID}
	if _, err := e.store.LinkDomain(e.admin, onDomain); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.LinkProject(e.admin, onProject); err != nil {
		t.Fatal(err)
	}

	check := func(ctx context.Context, what string, scope ingressgroup.Scope, want ...string) {
		t.Helper()
		res, err := e.store.SearchAllowed(ctx, scope, ingressgroup.SearchInput{})
		if err != nil || !slices.Equal(names(res), want) || res.Total != len(want) {
			t.Errorf("SearchAllowed of the %s = %v, %d, %v; want %v", what, names(res), res.Total, err, want)
		}
	}
	domainScope, projectScope := ingressgroup.DomainScope(domain), ingressgroup.ProjectScope(project)
	for _, ctx := range []context.Context{e.admin, userCtx(member, rbac.User)} {
		check(ctx, "domain", domainScope, "domain-only")
		check(ctx, "project", projectScope, "project-only")
	}
	check(userCtx(outsider, rbac.User), "domain as an outsider", domainScope)
	check(userCtx(outsider, rbac.User), "project as an outsider", projectScope)
	res, err := e.store.SearchUsable(e.admin, project, ingressgroup.SearchInput{})
	if err != nil || len(res.Items) != 0 {
		t.Errorf("SearchUsable = %v, %v; want none", names(res), err)
	}

	if _, err := e.store.UnlinkDomain(e.admin, onDomain); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.UnlinkProject(e.admin, onProject); err != nil {
		t.Fatal(err)
	}
	check(e.admin, "domain after the unlink", domainScope)
	check(e.admin, "project after the unlink", projectScope)
}
