package namespacestore_test

import (
	"context"
	"net/netip"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/registrynamespace"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
)

// userReadingIn returns the context of a user who holds the READ of the namespaces in the
// scope only. The user is not the superadmin.
func (e env) userReadingIn(t *testing.T, scopeType entity.Type, scope uuid.UUID) context.Context {
	t.Helper()
	var role uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `INSERT INTO roles (name, source, state, scope_type, scope_id) VALUES ($1, 'custom', 'ready', $2, $3) RETURNING id`,
		"role-"+suffix(), string(scopeType), scope).Scan(&role); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, $2, $3, true)`,
		role, string(registrynamespace.Type()), int16(rbac.PermissionRead)); err != nil {
		t.Fatal(err)
	}
	user := uuid.Must(uuid.NewV7())
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2)`, user, role); err != nil {
		t.Fatal(err)
	}
	ctx := requestctx.WithRequestID(context.Background(), "request-role")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	u := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](user), Role: rbac.User}
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

// newCustomizedImage inserts a ready image of the namespace that the creator committed.
func (e env) newCustomizedImage(t *testing.T, ns entity.ContainerRegistryNamespaceID, name string, creator uuid.UUID) {
	t.Helper()
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO images
		(name, registry, project, image, tag, namespace_id, architecture, config_digest, size_bytes, type, labels, customized, creator_id)
		VALUES ($1, 'registry.example.com', 'lib', $1, 'latest', $2, 'x86_64', repeat('a', 72), 1, 'COMPUTE', '{}'::json, true, $3)`, name, ns.UUID(), creator); err != nil {
		t.Fatal(err)
	}
}

func TestADomainRoleReadsTheDomainRelationOnly(t *testing.T) {
	e := newEnv(t)
	project, domain := e.newProjectIn(t)
	byDomain, byProject := e.newNamespace(t, "a.example.com"), e.newNamespace(t, "b.example.com")
	e.linkDomain(t, byDomain, domain)
	if _, err := e.store.Projects().Link(e.admin, registrynamespace.ProjectRelation{ProjectID: project, NamespaceID: byProject}); err != nil {
		t.Fatal(err)
	}
	user := e.userReadingIn(t, entity.DomainKind{}.Type(), domain.UUID())

	res, err := e.store.ScopedSearch(user, []registrynamespace.Scope{registrynamespace.DomainScope(domain)}, registrynamespace.SearchInput{})
	if err != nil {
		t.Fatal(err)
	}
	wantIDs(t, "the domain scope of the user", res.Items, byDomain)
	_, err = e.store.ScopedSearch(user, []registrynamespace.Scope{registrynamespace.ProjectScope(project)}, registrynamespace.SearchInput{})
	wantKind(t, "the project scope of a user who holds the domain scope only", err, errcode.Forbidden)
}

func TestTheImagesConditionSkipsThePersonalImagesOfOthers(t *testing.T) {
	e := newEnv(t)
	_, domain := e.newProjectIn(t)
	ns := e.newNamespace(t, "a.example.com")
	e.linkDomain(t, ns, domain)
	e.newCustomizedImage(t, ns, "committed", uuid.Must(uuid.NewV7()))
	user := e.userReadingIn(t, entity.DomainKind{}.Type(), domain.UUID())
	yes := true
	some := registrynamespace.Filter{Images: &registrynamespace.ImageRelationFilter{Some: &registrynamespace.ImageFilter{Customized: &yes}}}
	exists := registrynamespace.Filter{Images: &registrynamespace.ImageRelationFilter{Exists: &yes}}
	scope := []registrynamespace.Scope{registrynamespace.DomainScope(domain)}

	for name, f := range map[string]registrynamespace.Filter{"some": some, "exists": exists} {
		own, err := e.store.ScopedSearch(user, scope, registrynamespace.SearchInput{Filter: f})
		if err != nil {
			t.Fatal(err)
		}
		wantIDs(t, name+" of a user who did not commit the image", own.Items)
		all, err := e.store.ScopedSearch(e.admin, scope, registrynamespace.SearchInput{Filter: f})
		if err != nil {
			t.Fatal(err)
		}
		wantIDs(t, name+" of the superadmin", all.Items, ns)
	}
}
