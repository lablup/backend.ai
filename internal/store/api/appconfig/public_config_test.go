package appconfigstore_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/appconfig"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// scopeRole gives the user a role of the scope with the permissions on app config fragments. The
// scope gets its graph node.
func (e *env) scopeRole(t *testing.T, user entity.UserID, scope entity.RuntimeID, perms ...rbac.Permission) {
	t.Helper()
	tx, err := e.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	if err := graph.New().ProvisionGlobal(t.Context(), tx, scope); err != nil {
		t.Fatal(err)
	}
	var role uuid.UUID
	if err := tx.QueryRow(t.Context(), `INSERT INTO roles (name, source, state, scope_type, scope_id) VALUES ($1, 'custom', 'ready', $2, $3) RETURNING id`,
		"role-"+uuid.Must(uuid.NewV7()).String(), string(scope.Type), scope.UUID).Scan(&role); err != nil {
		t.Fatal(err)
	}
	for _, p := range perms {
		if _, err := tx.Exec(t.Context(), `INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, $2, $3, true)`,
			role, string(appconfig.FragmentType()), int16(p)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := tx.Exec(t.Context(), `INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2)`, user.UUID(), role); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// member makes a user of its own domain who reads app config fragments in its user scope.
func (e *env) member(t *testing.T) (context.Context, requestctx.ActorUser) {
	t.Helper()
	id := e.newUser(t)
	var domain uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `SELECT domain_id FROM users WHERE id = $1`, id.UUID()).Scan(&domain); err != nil {
		t.Fatal(err)
	}
	e.scopeRole(t, id, id.Runtime(), rbac.PermissionRead)
	u := requestctx.ActorUser{ID: id, Role: rbac.User, DomainID: entity.NewID[entity.DomainKind](domain)}
	return requestctx.WithActor(userCtx(rbac.User), requestctx.UserActor(u, u)), u
}

// publicConfig and its public allow list item come with the migrations.
func TestPublicConfigOfASystemAdminIsReadByEveryDomainAndRefusedToADomainAdmin(t *testing.T) {
	e := newEnv(t)
	name := "publicConfig"
	f, err := e.fragments.Create(e.admin, appconfig.FragmentCreateInput{Name: &name, Settings: []byte(`{"a":1}`)})
	if err != nil {
		t.Fatal(err)
	}
	firstCtx, first := e.member(t)
	secondCtx, second := e.member(t)
	if first.DomainID == second.DomainID {
		t.Fatal("the two users are of one domain")
	}
	for _, ctx := range []context.Context{firstCtx, secondCtx} {
		res, err := e.fragments.ReadMerged(ctx, []string{name})
		if err != nil || len(res) != 1 || string(res[0].Settings) != `{"a":1}` {
			t.Fatalf("ReadMerged = %+v, %v; want the value of the system admin", res, err)
		}
	}

	adminCtx, domainAdmin := e.member(t)
	domain := domainAdmin.DomainID.Runtime()
	e.scopeRole(t, domainAdmin.ID, domain, rbac.PermissionRead, rbac.PermissionCreate, rbac.PermissionUpdate)
	// The role works in its domain, so the refusals below are of the public scope.
	scoped := "domainConfig"
	defs, err := e.defs.GlobalSearch(e.admin, appconfig.DefinitionSearchInput{Filter: appconfig.DefinitionFilter{Name: eqString(scoped)}})
	if err != nil || len(defs.Items) != 1 {
		t.Fatalf("definition %s = %+v, %v", scoped, defs.Items, err)
	}
	if _, err := e.allow.Create(e.admin, appconfig.AllowListItemCreateInput{DefinitionID: defs.Items[0].ID, ScopeType: appconfig.ScopeDomain}); err != nil {
		t.Fatal(err)
	}
	in := appconfig.FragmentCreateInput{Name: &scoped, Scope: &appconfig.FragmentScope{Type: appconfig.ScopeDomain, ID: domain.UUID}, Settings: []byte(`{}`)}
	if _, err := e.fragments.CreateScoped(adminCtx, in); err != nil {
		t.Fatalf("create of a domain fragment by the domain admin = %v", err)
	}
	_, err = e.fragments.Create(adminCtx, appconfig.FragmentCreateInput{Name: &name, Settings: []byte(`{"a":2}`)})
	if kind, _ := errcode.KindOf(err); kind != errcode.Forbidden {
		t.Fatalf("create of the public fragment by a domain admin = %v, want Forbidden", err)
	}
	_, err = e.fragments.Update(adminCtx, f.ID, appconfig.FragmentUpdateInput{Set: []byte(`{"a":2}`)})
	if kind, _ := errcode.KindOf(err); kind != errcode.Forbidden {
		t.Fatalf("update of the public fragment by a domain admin = %v, want Forbidden", err)
	}
}
