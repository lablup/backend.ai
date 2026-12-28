package app_test

import (
	"encoding/json/v2"
	"io/fs"
	"net/http"
	"testing"
	"testing/fstest"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/manager/app"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/session/sessionstoretest"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/migrate"
	"github.com/lablup/backend.ai/migrations"
)

// migrationsBefore returns the migration files whose names sort before end.
func migrationsBefore(t *testing.T, end string) fs.FS {
	t.Helper()
	names, err := fs.Glob(migrations.Files, "*.sql")
	require.NoError(t, err)
	out := fstest.MapFS{}
	for _, name := range names {
		if name >= end {
			continue
		}
		data, err := fs.ReadFile(migrations.Files, name)
		require.NoError(t, err)
		out[name] = &fstest.MapFile{Data: data}
	}
	return out
}

// The images of a public namespace are read and used by a member of a project that the
// namespace is not linked to, and only read: for a namespace stored before the migration, for
// one made after it and after each change of is_global.
func TestServerReadsTheImagesOfAPublicNamespace(t *testing.T) {
	pool := dbtest.NewFrom(t, migrationsBefore(t, "0106"))
	w := sessionstoretest.New(t, pool)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	require.NoError(t, err)
	user := entity.NewID[entity.UserKind](w.User)
	admin := entity.NewID[entity.UserKind](w.NewUser(t))
	project := entity.NewID[entity.ProjectKind](w.Project)
	inTx := func(fn func(g *graph.Writer, tx pgx.Tx) error) {
		require.NoError(t, pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error { return fn(graph.New(), tx) }))
	}
	node := func(id entity.RuntimeID, in ...entity.RuntimeID) {
		inTx(func(g *graph.Writer, tx pgx.Tx) error { return g.ProvisionIn(t.Context(), tx, id, in) })
	}
	node(entity.NewID[entity.ResourceGroupKind](w.Group).Runtime(), project.Runtime())
	w.Agent(t, w.Group, "x86_64", map[uuid.UUID]string{w.CPU: "8", w.Mem: "549755813888"})
	seed.NewRole(t, pool, seed.Role{Scope: project.Runtime(), Users: []entity.UserID{user}, Grants: []seed.Grant{
		{On: session.Type(), Perm: rbac.PermissionCreate}, {On: session.Type(), Perm: rbac.PermissionRead},
		{On: entity.ResourceGroupKind{}.Type(), Perm: rbac.PermissionRead},
	}})
	// A public role that asks every bit, so the test sees what the link itself bounds.
	var grants []seed.Grant
	for _, on := range []entity.Type{entity.ImageKind{}.Type(), entity.ContainerRegistryNamespaceKind{}.Type()} {
		for _, p := range []rbac.Permission{
			rbac.PermissionRead, rbac.PermissionUpdate, rbac.PermissionCreate,
			rbac.PermissionSoftDelete, rbac.PermissionHardDelete,
		} {
			grants = append(grants, seed.Grant{On: on, Perm: p})
		}
	}
	seed.NewRole(t, pool, seed.Role{Scope: singletons.Public, Users: []entity.UserID{user}, Grants: grants})

	var registry uuid.UUID
	w.Scan(t, &registry, `INSERT INTO container_registries (registry_name, url, type) VALUES ('pub', 'https://pub.example.com', 'docker') RETURNING id`)
	row := func(namespace uuid.UUID, name string) uuid.UUID {
		var id uuid.UUID
		w.Scan(t, &id, `INSERT INTO images (name, registry, project, image, tag, namespace_id, architecture, config_digest, size_bytes, type, labels)
			VALUES (@name, 'pub', 'lib', @name, 'latest', @ns, 'x86_64', repeat('a', 72), 1, 'COMPUTE', '{}'::json) RETURNING id`,
			pgx.NamedArgs{"name": name, "ns": namespace})
		return id
	}
	image := func(namespace uuid.UUID, name string) uuid.UUID {
		id := row(namespace, name)
		node(entity.NewID[entity.ImageKind](id).Runtime(), entity.NewID[entity.ContainerRegistryNamespaceKind](namespace).Runtime())
		return id
	}
	// The namespaces as they were stored before the migration.
	old := func(name string, isGlobal bool) (uuid.UUID, uuid.UUID) {
		var id uuid.UUID
		w.Scan(t, &id, `INSERT INTO container_registry_namespaces (registry_id, namespace, is_global) VALUES (@r, @n, @g) RETURNING id`,
			pgx.NamedArgs{"r": registry, "n": name, "g": isGlobal})
		node(entity.NewID[entity.ContainerRegistryNamespaceKind](id).Runtime(), singletons.Global)
		return id, image(id, name)
	}
	_, storedPublic := old("stored-public", true)
	_, storedPrivate := old("stored-private", false)
	mainNamespace, mainImage := old("stored-main", true)
	// main wrote the public rows on the namespace and on its images, and a change of is_global
	// left them.
	staleNamespace, staleImage := old("stored-stale", false)
	for _, id := range []entity.RuntimeID{
		entity.NewID[entity.ContainerRegistryNamespaceKind](staleNamespace).Runtime(),
		entity.NewID[entity.ImageKind](staleImage).Runtime(),
		entity.NewID[entity.ContainerRegistryNamespaceKind](mainNamespace).Runtime(),
		entity.NewID[entity.ImageKind](mainImage).Runtime(),
	} {
		inTx(func(g *graph.Writer, tx pgx.Tx) error {
			return g.CreatedIn(t.Context(), tx, id, []entity.RuntimeID{singletons.Public})
		})
	}

	// Images the namespace does not own: one with no node, and one that only the public rows
	// of main hold.
	openNamespace, _ := old("unowned-public", true)
	closedNamespace, _ := old("unowned-private", false)
	unowned := row(openNamespace, "unowned")
	unownedPrivate := row(closedNamespace, "unowned-closed")
	held := row(openNamespace, "unowned-held")
	heldNode := entity.NewID[entity.ImageKind](held).Runtime()
	// A namespace and its image with no node, as a row inserted by hand.
	var bareNamespace uuid.UUID
	w.Scan(t, &bareNamespace, `INSERT INTO container_registry_namespaces (registry_id, namespace, is_global) VALUES (@r, 'bare', true) RETURNING id`,
		pgx.NamedArgs{"r": registry})
	bare := row(bareNamespace, "bare")
	inTx(func(g *graph.Writer, tx pgx.Tx) error {
		if err := g.ProvisionGlobal(t.Context(), tx, heldNode); err != nil {
			return err
		}
		return g.CreatedIn(t.Context(), tx, heldNode, []entity.RuntimeID{singletons.Public})
	})

	sqlDB := stdlib.OpenDBFromPool(pool)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, migrate.UpFS(t.Context(), sqlDB, migrationsBefore(t, "0107")))
	// The file applied again on the linked database changes no row.
	rows := func() string {
		var out string
		require.NoError(t, pool.QueryRow(t.Context(), `SELECT
			(SELECT string_agg(virtual_entity_id::text || member_entity_id::text || capped::text, ',' ORDER BY virtual_entity_id, member_entity_id)
				FROM entity_memberships) || ';' ||
			(SELECT string_agg(virtual_entity_id::text || scope_entity_id::text || coalesce(permission_cap, 0)::text, ',' ORDER BY virtual_entity_id, scope_entity_id)
				FROM scope_bindings)`).Scan(&out))
		return out
	}
	applied := rows()
	file, err := fs.ReadFile(migrations.Files, "0106_public_namespace_relations.sql")
	require.NoError(t, err)
	_, err = sqlDB.ExecContext(t.Context(), string(file))
	require.NoError(t, err)
	require.Equal(t, applied, rows())
	require.NoError(t, migrate.UpFS(t.Context(), sqlDB, migrations.Files))

	base := startedServerAs(t, pool, bearerAuth{admin: admin, user: user})
	gql := func(token, query string, variables map[string]any) (map[string]any, string) {
		b, err := json.Marshal(map[string]any{"query": query, "variables": variables})
		require.NoError(t, err)
		r := as(t, token).do(http.MethodPost, base+app.APIPrefix+"/admin/gql", string(b))
		wantStatus(t, query, r, http.StatusOK)
		text, err := json.Marshal(r.body, json.Deterministic(true))
		require.NoError(t, err)
		data, _ := r.body["data"].(map[string]any)
		return data, string(text)
	}
	reads := func(step string, id uuid.UUID, want bool) {
		t.Helper()
		data, text := gql("user", `query ($id: UUID!) { image(id: $id) { entityId } }`, map[string]any{"id": id})
		if !want {
			require.Contains(t, text, "image_read_forbidden", step)
			return
		}
		require.NotContains(t, text, "errors", step)
		require.Equal(t, id.String(), data["image"].(map[string]any)["entityId"], step)
	}
	creates := func(step string, id uuid.UUID) {
		t.Helper()
		data, text := gql("user", `mutation ($input: CreateSessionInput!) { createSession(input: $input) { entityId } }`,
			map[string]any{"input": map[string]any{
				"projectId": w.Project, "name": step, "imageId": id, "resourceGroupId": w.Group,
				"resources": []any{map[string]any{"slotName": "cpu", "quantity": "1"}},
			}})
		require.NotContains(t, text, "errors", step)
		require.NotEmpty(t, data["createSession"].(map[string]any)["entityId"], step)
	}

	setGlobal := func(namespace uuid.UUID, isGlobal bool) {
		_, text := gql("admin", `mutation ($id: UUID!, $input: UpdateContainerRegistryNamespaceIsGlobalInput!) {
			updateContainerRegistryNamespaceIsGlobal(id: $id, input: $input) { isGlobal } }`,
			map[string]any{"id": namespace, "input": map[string]any{"isGlobal": isGlobal}})
		require.NotContains(t, text, "errors")
	}
	reads("stored public", storedPublic, true)
	reads("stored private", storedPrivate, false)
	reads("stored private with the rows of main", staleImage, false)
	creates("stored", storedPublic)

	for name, c := range map[string]struct{ namespace, image uuid.UUID }{
		"no node":           {openNamespace, unowned},
		"main rows":         {openNamespace, held},
		"no namespace node": {bareNamespace, bare},
	} {
		reads("unowned "+name, c.image, true)
		setGlobal(c.namespace, false)
		reads("unowned off "+name, c.image, false)
		setGlobal(c.namespace, true)
		reads("unowned on again "+name, c.image, true)
	}
	reads("unowned private", unownedPrivate, false)
	setGlobal(closedNamespace, true)
	reads("unowned private turned public", unownedPrivate, true)

	made, text := gql("admin", `mutation ($input: CreateContainerRegistryNamespaceInput!) { adminCreateContainerRegistryNamespace(input: $input) { entityId } }`,
		map[string]any{"input": map[string]any{"registryId": registry, "namespace": "made"}})
	require.NotContains(t, text, "errors")
	namespace := uuid.MustParse(made["adminCreateContainerRegistryNamespace"].(map[string]any)["entityId"].(string))
	madeImage := image(namespace, "made")
	creates("made", madeImage)

	// The link gives READ and nothing else, whatever the public role holds.
	actor := requestctx.ActorUser{ID: user, Role: rbac.User}
	granted := func() map[entity.RuntimeID]rbac.Permission {
		var out map[entity.RuntimeID]rbac.Permission
		require.NoError(t, pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
			var err error
			out, err = rbacstore.NewReader().Owned(t.Context(), tx, actor, []entity.RuntimeID{
				entity.NewID[entity.ImageKind](madeImage).Runtime(), entity.NewID[entity.ContainerRegistryNamespaceKind](namespace).Runtime(),
			})
			return err
		}))
		return out
	}
	require.Equal(t, map[entity.RuntimeID]rbac.Permission{
		entity.NewID[entity.ImageKind](madeImage).Runtime():                      rbac.PermissionRead,
		entity.NewID[entity.ContainerRegistryNamespaceKind](namespace).Runtime(): rbac.PermissionRead,
	}, granted())

	// A member of a project the namespace is linked to keeps the read when it is not public.
	linked := entity.NewID[entity.ContainerRegistryNamespaceKind](namespace).Runtime()
	reads("stored with the rows of main", mainImage, true)
	setGlobal(mainNamespace, false)
	reads("stored with the rows of main, off", mainImage, false)

	setGlobal(namespace, false)
	reads("off", madeImage, false)
	require.Empty(t, granted())
	setGlobal(namespace, true)
	reads("on again", madeImage, true)
	inTx(func(g *graph.Writer, tx pgx.Tx) error {
		return g.Govern(t.Context(), tx, graph.Link{Scope: project.Runtime(), Entity: linked}, rbac.PermissionRead)
	})
	seed.NewRole(t, pool, seed.Role{Scope: project.Runtime(), Users: []entity.UserID{user}, Grants: []seed.Grant{
		{On: entity.ImageKind{}.Type(), Perm: rbac.PermissionRead},
	}})
	setGlobal(namespace, false)
	reads("off and linked", madeImage, true)
}
