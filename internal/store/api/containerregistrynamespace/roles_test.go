package namespacestore_test

import (
	"context"
	"net/netip"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/registrynamespace"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
)

// newUser inserts a user of the domain, with the policies the row refers to.
func (e env) newUser(t *testing.T, domain entity.DomainID) uuid.UUID {
	t.Helper()
	name := "u-" + suffix()
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
		VALUES ('p-'||$1::text, 0, 0, 0, 0)`, name); err != nil {
		t.Fatal(err)
	}
	var id uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `WITH rp AS (INSERT INTO resource_policies (name, default_for_unspecified) VALUES (gen_random_uuid()::text, 'UNLIMITED') RETURNING id),
		sp AS (INSERT INTO storage_policies (name) VALUES (gen_random_uuid()::text) RETURNING id)
		INSERT INTO users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id)
		SELECT $1::text, $1::text||'@example.com', $2, 'user', 'p-'||$1::text, false, rp.id, sp.id FROM rp, sp RETURNING id`, name, domain.UUID()).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// userReadingIn returns a user of the domain who holds the READ of the namespaces in the
// scope of the domain only, with its context. The user is not the superadmin.
func (e env) userReadingIn(t *testing.T, domain entity.DomainID) (context.Context, uuid.UUID) {
	t.Helper()
	var role uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `INSERT INTO roles (name, source, state, scope_type, scope_id) VALUES ($1, 'custom', 'ready', $2, $3) RETURNING id`,
		"role-"+suffix(), string(entity.DomainKind{}.Type()), domain.UUID()).Scan(&role); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, $2, $3, true)`,
		role, string(registrynamespace.Type()), int16(rbac.PermissionRead)); err != nil {
		t.Fatal(err)
	}
	user := e.newUser(t, domain)
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2)`, user, role); err != nil {
		t.Fatal(err)
	}
	ctx := requestctx.WithRequestID(context.Background(), "request-role")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	u := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](user), Role: rbac.User}
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u)), user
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

// A domain scope holds the domain relation only. The role of the domain governs its projects,
// so the same user may ask the project scope, which holds the project relation.
func TestADomainRoleReadsTheRelationOfTheScopeItAsks(t *testing.T) {
	e := newEnv(t)
	project, domain := e.newProjectIn(t)
	byDomain, byProject := e.newNamespace(t, "a.example.com"), e.newNamespace(t, "b.example.com")
	e.linkDomain(t, byDomain, domain)
	if _, err := e.store.Projects().Link(e.admin, registrynamespace.ProjectRelation{ProjectID: project, NamespaceID: byProject}); err != nil {
		t.Fatal(err)
	}
	user, _ := e.userReadingIn(t, domain)

	res, err := e.store.ScopedSearch(user, []registrynamespace.Scope{registrynamespace.DomainScope(domain)}, registrynamespace.SearchInput{})
	if err != nil {
		t.Fatal(err)
	}
	wantIDs(t, "the domain scope", res.Items, byDomain)
	res, err = e.store.ScopedSearch(user, []registrynamespace.Scope{registrynamespace.ProjectScope(project)}, registrynamespace.SearchInput{})
	if err != nil {
		t.Fatal(err)
	}
	wantIDs(t, "the project scope", res.Items, byProject)
}

func TestTheImagesConditionCountsThePersonalImagesOfTheUserOnly(t *testing.T) {
	e := newEnv(t)
	_, domain := e.newProjectIn(t)
	user, self := e.userReadingIn(t, domain)
	other := e.newUser(t, domain)
	others, mine := e.newNamespace(t, "a.example.com"), e.newNamespace(t, "b.example.com")
	e.linkDomain(t, others, domain)
	e.linkDomain(t, mine, domain)
	e.newCustomizedImage(t, others, "committed-by-another", other)
	e.newCustomizedImage(t, mine, "committed-by-the-user", self)
	yes := true
	scope := []registrynamespace.Scope{registrynamespace.DomainScope(domain)}

	for name, f := range map[string]registrynamespace.Filter{
		"some":   {Images: &registrynamespace.ImageRelationFilter{Some: &registrynamespace.ImageFilter{Customized: &yes}}},
		"exists": {Images: &registrynamespace.ImageRelationFilter{Exists: &yes}},
	} {
		own, err := e.store.ScopedSearch(user, scope, registrynamespace.SearchInput{Filter: f})
		if err != nil {
			t.Fatal(err)
		}
		wantIDs(t, name+" of the user", own.Items, mine)
		all, err := e.store.ScopedSearch(e.admin, scope, registrynamespace.SearchInput{Filter: f})
		if err != nil {
			t.Fatal(err)
		}
		wantIDs(t, name+" of the superadmin", all.Items, others, mine)
	}
}
