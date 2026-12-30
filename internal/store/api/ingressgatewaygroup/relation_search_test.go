package ingressgatewaygroupstore_test

import (
	"bytes"
	"context"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

func holders[K ingressgatewaygroup.HolderKind](res query.Result[ingressgatewaygroup.Relation[K]]) []uuid.UUID {
	out := make([]uuid.UUID, len(res.Items))
	for i, v := range res.Items {
		out[i] = v.HolderID.UUID()
	}
	return out
}

func sortedIDs(ids ...uuid.UUID) []uuid.UUID {
	slices.SortFunc(ids, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	return ids
}

// The domains and projects of a group are those linked to it, in the order of their ids. Only
// the global READ of domains or projects shows them.
func TestSearchHolders(t *testing.T) {
	e := newEnv(t)
	first := seed.NewDomain(t, e.pool, seed.Domain{})
	second := seed.NewDomain(t, e.pool, seed.Domain{})
	p1 := seed.NewProject(t, e.pool, seed.Project{Domain: first})
	p2 := seed.NewProject(t, e.pool, seed.Project{Domain: second})
	unlinked := seed.NewProject(t, e.pool, seed.Project{Domain: first})
	member := seed.NewUser(t, e.pool, seed.User{Domain: first})
	seed.NewRole(t, e.pool, seed.Role{Scope: first.Runtime(), Users: []entity.UserID{member}, Grants: []seed.Grant{
		{On: entity.DomainKind{}.Type(), Perm: rbac.PermissionRead},
		{On: entity.ProjectKind{}.Type(), Perm: rbac.PermissionRead},
		{On: ingressgatewaygroup.Type(), Perm: rbac.PermissionRead},
	}})

	group, err := e.store.Create(e.admin, input("web"))
	if err != nil {
		t.Fatal(err)
	}
	other, err := e.store.Create(e.admin, input("other"))
	if err != nil {
		t.Fatal(err)
	}
	e.allow(t, allow{group: group.ID, holder: first.Runtime()})
	e.allow(t, allow{group: group.ID, holder: second.Runtime()})
	e.allow(t, allow{group: group.ID, holder: p1.Runtime()})
	e.allow(t, allow{group: group.ID, holder: p2.Runtime()})
	e.allow(t, allow{group: other.ID, holder: unlinked.Runtime()})

	domains := sortedIDs(first.UUID(), second.UUID())
	projects := sortedIDs(p1.UUID(), p2.UUID())
	for _, ctx := range []context.Context{e.admin, userCtx(member, rbac.Monitor)} {
		res, err := e.store.SearchDomains(ctx, group.ID, ingressgatewaygroup.RelationSearchInput{})
		if err != nil || !slices.Equal(holders(res), domains) || res.Total != 2 {
			t.Errorf("SearchDomains = %v, %d, %v; want %v", holders(res), res.Total, err, domains)
		}
		ps, err := e.store.SearchProjects(ctx, group.ID, ingressgatewaygroup.RelationSearchInput{})
		if err != nil || !slices.Equal(holders(ps), projects) || ps.Total != 2 {
			t.Errorf("SearchProjects = %v, %d, %v; want %v", holders(ps), ps.Total, err, projects)
		}
	}

	page := ingressgatewaygroup.RelationSearchInput{Page: query.Page{Limit: new(1), Offset: new(1)}}
	ps, err := e.store.SearchProjects(e.admin, group.ID, page)
	if err != nil || !slices.Equal(holders(ps), projects[1:]) || ps.Total != 2 || ps.HasNext || !ps.HasPrevious {
		t.Errorf("the second page = %v, %+v, %v; want %v", holders(ps), ps, err, projects[1:])
	}
	one := first.UUID()
	res, err := e.store.SearchDomains(e.admin, group.ID, ingressgatewaygroup.RelationSearchInput{Filter: ingressgatewaygroup.RelationFilter{
		HolderID: &query.UUIDFilter{NotEquals: &one},
	}})
	if err != nil || !slices.Equal(holders(res), []uuid.UUID{second.UUID()}) || res.Total != 1 {
		t.Errorf("SearchDomains without the first = %v, %d, %v", holders(res), res.Total, err)
	}

	// A role of a domain with the READ of the domain, its projects and ingress gateway groups has no
	// global READ.
	user := userCtx(member, rbac.User)
	res, err = e.store.SearchDomains(user, group.ID, ingressgatewaygroup.RelationSearchInput{})
	if err != nil || len(res.Items) != 0 || res.Total != 0 {
		t.Errorf("SearchDomains as a domain user = %v, %d, %v; want an empty page", holders(res), res.Total, err)
	}
	ps, err = e.store.SearchProjects(user, group.ID, ingressgatewaygroup.RelationSearchInput{})
	if err != nil || len(ps.Items) != 0 || ps.Total != 0 {
		t.Errorf("SearchProjects as a domain user = %v, %d, %v; want an empty page", holders(ps), ps.Total, err)
	}

	if _, err := e.store.UnlinkProject(e.admin, ingressgatewaygroup.ProjectRelation{HolderID: p1, IngressGatewayGroupID: group.ID}); err != nil {
		t.Fatal(err)
	}
	ps, err = e.store.SearchProjects(e.admin, group.ID, ingressgatewaygroup.RelationSearchInput{})
	if err != nil || !slices.Equal(holders(ps), []uuid.UUID{p2.UUID()}) || ps.Total != 1 {
		t.Errorf("SearchProjects after the unlink = %v, %d, %v", holders(ps), ps.Total, err)
	}
}
