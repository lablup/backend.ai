package ingressgatewaygroupstore_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgatewaygroupid "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
)

// relationEnv is an env with a group and a domain and a project of it to link.
type relationEnv struct {
	*env
	group   ingressgatewaygroupid.IngressGatewayGroupID
	domain  entity.DomainID
	project entity.ProjectID
}

func newRelationEnv(t *testing.T) relationEnv {
	t.Helper()
	e := newEnv(t)
	domain := seed.NewDomain(t, e.pool, seed.Domain{})
	g, err := e.store.Create(e.admin, input("linked"))
	if err != nil {
		t.Fatal(err)
	}
	return relationEnv{env: e, group: g.ID, domain: domain, project: seed.NewProject(t, e.pool, seed.Project{Domain: domain})}
}

func (e relationEnv) domainPair() ingressgatewaygroup.DomainRelation {
	return ingressgatewaygroup.DomainRelation{HolderID: e.domain, IngressGatewayGroupID: e.group}
}

func (e relationEnv) projectPair() ingressgatewaygroup.ProjectRelation {
	return ingressgatewaygroup.ProjectRelation{HolderID: e.project, IngressGatewayGroupID: e.group}
}

// writes is the four writes of the relations.
func (e relationEnv) writes(ctx context.Context) map[string]func() error {
	return map[string]func() error{
		"link domain":    func() error { _, err := e.store.LinkDomain(ctx, e.domainPair()); return err },
		"unlink domain":  func() error { _, err := e.store.UnlinkDomain(ctx, e.domainPair()); return err },
		"link project":   func() error { _, err := e.store.LinkProject(ctx, e.projectPair()); return err },
		"unlink project": func() error { _, err := e.store.UnlinkProject(ctx, e.projectPair()); return err },
	}
}

// member makes a user with a role of the scope that holds each permission on each type.
func (e relationEnv) member(t *testing.T, scope entity.RuntimeID, perms []rbac.Permission, types ...entity.Type) context.Context {
	t.Helper()
	user := seed.NewUser(t, e.pool, seed.User{Domain: e.domain})
	var grants []seed.Grant
	for _, on := range types {
		for _, perm := range perms {
			grants = append(grants, seed.Grant{On: on, Perm: perm})
		}
	}
	seed.NewRole(t, e.pool, seed.Role{Scope: scope, Users: []entity.UserID{user}, Grants: grants})
	return userCtx(user, rbac.User)
}

func TestRelationWritesAreRefusedWithoutTheGlobalPermission(t *testing.T) {
	t.Parallel()
	e := newRelationEnv(t)
	all := []rbac.Permission{rbac.PermissionRead, rbac.PermissionUpdate, rbac.PermissionCreate, rbac.PermissionSoftDelete, rbac.PermissionHardDelete}
	types := []entity.Type{ingressgatewaygroup.Type(), entity.DomainKind{}.Type(), entity.ProjectKind{}.Type()}
	monitor := userCtx(seed.NewUser(t, e.pool, seed.User{Domain: e.domain}), rbac.Monitor)
	for who, ctx := range map[string]context.Context{
		// Roles that hold every bit on both ends of a pair.
		"domain admin":  e.member(t, e.domain.Runtime(), all, types...),
		"project admin": e.member(t, e.project.Runtime(), all, types...),
		"monitor":       monitor,
	} {
		for name, write := range e.writes(ctx) {
			if err := write(); !errors.Is(err, errcode.Forbidden) {
				t.Errorf("%s, %s: err = %v, want Forbidden", who, name, err)
			}
		}
	}
	if n := e.count(t, `SELECT count(*) FROM entity_ingress_gateway_group_relations`); n != 0 {
		t.Errorf("relations = %d, want 0", n)
	}
}

func TestALinkAgainChangesNothing(t *testing.T) {
	t.Parallel()
	e := newRelationEnv(t)
	actor := seed.NewUser(t, e.pool, seed.User{Domain: e.domain})
	admin := userCtx(actor, rbac.Superadmin)
	position := func() uint64 {
		t.Helper()
		p, err := writepos.New().Read(t.Context(), e.pool, actor)
		if err != nil {
			t.Fatal(err)
		}
		return p.Permission
	}
	const graphRows = `SELECT (SELECT count(*) FROM entity_ingress_gateway_group_relations)
		+ (SELECT count(*) FROM entity_memberships) + (SELECT count(*) FROM entity_membership_caps)
		+ (SELECT count(*) FROM scope_bindings)`
	before := e.count(t, graphRows)
	for _, name := range []string{"link domain", "link project"} {
		start := position()
		if err := e.writes(admin)[name](); err != nil {
			t.Fatal(name, err)
		}
		linked, moved := e.count(t, graphRows), position()
		if moved <= start || linked <= before {
			t.Fatalf("%s: position %d to %d, rows %d to %d, want both to grow", name, start, moved, before, linked)
		}
		if err := e.writes(admin)[name](); err != nil {
			t.Fatal(name, "again", err)
		}
		if n, p := e.count(t, graphRows), position(); n != linked || p != moved {
			t.Errorf("%s again: rows %d to %d, position %d to %d, want no change", name, linked, n, moved, p)
		}
		if want := []entity.RuntimeID{e.group.Runtime()}; !slices.Contains(e.audit.last, want[0]) || len(e.audit.last) != 2 {
			t.Errorf("%s: audit targets = %v, want the two ends", name, e.audit.last)
		}
	}
	for _, name := range []string{"unlink domain", "unlink project"} {
		start := position()
		if err := e.writes(admin)[name](); err != nil {
			t.Fatal(name, err)
		}
		if position() <= start {
			t.Errorf("%s did not move the permission position", name)
		}
		if err := e.writes(admin)[name](); !errors.Is(err, errcode.NotFound) {
			t.Errorf("%s again: err = %v, want NotFound", name, err)
		}
	}
	if n := e.count(t, graphRows); n != before {
		t.Errorf("rows = %d after the unlinks, want %d", n, before)
	}
}

func TestTheReadOfAGroupFollowsTheRemainingRelations(t *testing.T) {
	t.Parallel()
	e := newRelationEnv(t)
	ofDomain := e.member(t, e.domain.Runtime(), []rbac.Permission{rbac.PermissionRead}, ingressgatewaygroup.Type())
	ofProject := e.member(t, e.project.Runtime(), []rbac.Permission{rbac.PermissionRead}, ingressgatewaygroup.Type())
	reads := func(step string, domain, project bool) {
		t.Helper()
		for who, c := range map[string]struct {
			ctx  context.Context
			want bool
		}{"domain": {ofDomain, domain}, "project": {ofProject, project}} {
			_, err := e.store.Get(c.ctx, e.group)
			if c.want && err != nil || !c.want && !errors.Is(err, errcode.Forbidden) {
				t.Errorf("%s, the user of the %s: err = %v, want read = %v", step, who, err, c.want)
			}
		}
	}
	run := func(name string) {
		t.Helper()
		if err := e.writes(e.admin)[name](); err != nil {
			t.Fatal(name, err)
		}
	}
	reads("before", false, false)
	run("link domain")
	run("link project")
	reads("linked", true, true)
	run("unlink project")
	reads("project unlinked", true, false)
	run("link project")
	run("unlink domain")
	reads("domain unlinked", false, true)
}

func TestRelationWritesOfAMissingOrPurgedEnd(t *testing.T) {
	t.Parallel()
	e := newRelationEnv(t)
	missing := uuid.Must(uuid.NewV7())
	noGroup := ingressgatewaygroup.DomainRelation{HolderID: e.domain, IngressGatewayGroupID: entity.NewID[ingressgatewaygroupid.Kind](missing)}
	noDomain := ingressgatewaygroup.DomainRelation{HolderID: entity.NewID[entity.DomainKind](missing), IngressGatewayGroupID: e.group}
	noProject := ingressgatewaygroup.ProjectRelation{HolderID: entity.NewID[entity.ProjectKind](missing), IngressGatewayGroupID: e.group}
	_, groupErr := e.store.LinkDomain(e.admin, noGroup)
	_, domainErr := e.store.LinkDomain(e.admin, noDomain)
	_, projectErr := e.store.UnlinkProject(e.admin, noProject)
	for name, err := range map[string]error{"group": groupErr, "domain": domainErr, "project": projectErr} {
		if !errors.Is(err, errcode.NotFound) {
			t.Errorf("a missing %s: err = %v, want NotFound", name, err)
		}
	}
	if _, err := e.pool.Exec(t.Context(), `UPDATE projects SET desired_state = 'purged' WHERE id = $1`, e.project.UUID()); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"link project", "unlink project"} {
		if err := e.writes(e.admin)[name](); !errors.Is(err, errcode.Conflict) {
			t.Errorf("%s under a purge: err = %v, want Conflict", name, err)
		}
	}
}

// A role of the global scope with the permission on ingress gateway groups writes the relations, as it
// creates a group.
func TestARoleOfTheGlobalScopeWritesRelations(t *testing.T) {
	t.Parallel()
	e := newRelationEnv(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), e.pool)
	if err != nil {
		t.Fatal(err)
	}
	ctx := e.member(t, singletons.Global, []rbac.Permission{rbac.PermissionCreate, rbac.PermissionSoftDelete}, ingressgatewaygroup.Type())
	for _, name := range []string{"link domain", "unlink domain"} {
		if err := e.writes(ctx)[name](); err != nil {
			t.Error(name, err)
		}
	}
}
