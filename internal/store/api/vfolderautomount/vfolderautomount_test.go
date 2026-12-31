package vfolderautomountstore_test

import (
	"context"
	"errors"
	"net/netip"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/vfolderautomount"
	"github.com/lablup/backend.ai/internal/store/api/clientipmasking/clientipmaskingstoretest"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	vfolderautomountstore "github.com/lablup/backend.ai/internal/store/api/vfolderautomount"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

type wake struct{}

func (wake) Notify(entity.Type) {}

func suffix() string {
	s := uuid.Must(uuid.NewV7()).String()
	return s[len(s)-8:]
}

// adminCtx is the context of a request of a superadmin.
func adminCtx() context.Context {
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	u := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), Role: rbac.Superadmin}
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

func userCtx() context.Context {
	ctx := requestctx.WithRequestID(context.Background(), "request-2")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	u := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), Role: rbac.User}
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

// newHolder makes a user that holds READ on the subject type in the scope through a role of the
// scope, and returns its request context.
func newHolder(t *testing.T, pool *pgxpool.Pool, scope entity.RuntimeID, subject entity.Type) context.Context {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	var role uuid.UUID
	if err := pool.QueryRow(t.Context(), `INSERT INTO roles (name, source, state, scope_type, scope_id) VALUES ($1, 'custom', 'ready', $2, $3) RETURNING id`,
		"role-"+suffix(), string(scope.Type), scope.UUID).Scan(&role); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, $2, $3, true)`, role, string(subject), int16(rbac.PermissionRead)); err != nil {
		t.Fatal(err)
	}
	// The gate reads the roles of the acting user from role_user_relations; the user row is not
	// read by the gate, so the foreign keys are off for the insert.
	if err := pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), `SET LOCAL session_replication_role = replica`); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), `INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2)`, id, role)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	ctx := requestctx.WithRequestID(context.Background(), "request-3")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	u := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](id), Role: rbac.User}
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

func newStore(t *testing.T, pool *pgxpool.Pool) *vfolderautomountstore.Store {
	t.Helper()
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	s, err := vfolderautomountstore.New(vfolderautomountstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: clientipmaskingstoretest.Recorder(t), Positions: writepos.New()},
		Graph:    graph.New(),
		History:  history.New(),
		Wakeup:   wake{},
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// newProject makes a domain, a project in it and the permission graph nodes of both.
func newProject(t *testing.T, pool *pgxpool.Pool) entity.ProjectID {
	t.Helper()
	var domain, project uuid.UUID
	if err := pool.QueryRow(t.Context(), `INSERT INTO domains (name, state) VALUES ($1, 'ready') RETURNING id`, "home-"+suffix()).Scan(&domain); err != nil {
		t.Fatal(err)
	}
	policy := "pp" + suffix()
	if _, err := pool.Exec(t.Context(), `INSERT INTO project_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_network_count) VALUES ($1, 0, 0, 0)`, policy); err != nil {
		t.Fatal(err)
	}
	err := pool.QueryRow(t.Context(), `INSERT INTO projects (domain_id, name, type, state, total_resource_slots, allowed_vfolder_hosts, resource_policy)
		VALUES ($1, 'p-'||$2::text, 'general', 'ready', '{}', '{}', $3) RETURNING id`, domain, suffix(), policy).Scan(&project)
	if err != nil {
		t.Fatal(err)
	}
	id := entity.NewID[entity.ProjectKind](project)
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	g := graph.New()
	if err := g.ProvisionGlobal(t.Context(), tx, entity.NewID[entity.DomainKind](domain).Runtime()); err != nil {
		t.Fatal(err)
	}
	if err := g.ProvisionGlobal(t.Context(), tx, id.Runtime()); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	return id
}

// newVFolder makes an unmanaged vfolder of the project in the state, with its graph node.
func newVFolder(t *testing.T, pool *pgxpool.Pool, project entity.ProjectID, state lifecycle.State) entity.VFolderID {
	t.Helper()
	var id uuid.UUID
	err := pool.QueryRow(t.Context(), `INSERT INTO vfolders (name, project_id, quota_scope_id, default_mount_permission, unmanaged_path, state, deleted_at)
		VALUES ('v-'||$1::text, $2, 'project:'||$2::uuid::text, 'rw', '/data', $3, CASE WHEN $3::varchar IN ('deleted', 'purging') THEN now() END) RETURNING id`,
		suffix(), project.UUID(), string(state)).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.VFolderKind](id)
}

func codeOf(t *testing.T, err error) string {
	t.Helper()
	var ec *errcode.Error
	if !errors.As(err, &ec) {
		t.Fatalf("err = %v, want an errcode error", err)
	}
	return ec.Code()
}

func input(project entity.ProjectID, vfolder entity.VFolderID, destination string) vfolderautomount.CreateInput {
	return vfolderautomount.CreateInput{
		ProjectID: &project, VFolderID: vfolder, MountDestination: destination, MountPermission: vfolderautomount.MountReadWrite,
	}
}

func TestCreateAndLifetime(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	project := newProject(t, pool)
	vf := newVFolder(t, pool, project, lifecycle.StateReady)

	m, err := s.Create(adminCtx(), input(project, vf, "data"))
	if err != nil {
		t.Fatal(err)
	}
	if m.State != lifecycle.StateReady || m.Subpath != vfolderautomount.DefaultSubpath || m.ProjectID == nil || m.UserID != nil {
		t.Fatalf("created = %+v", m)
	}
	if _, err := s.Create(adminCtx(), input(project, vf, "other")); codeOf(t, err) != "vfolder-auto-mount_create_conflict" {
		t.Errorf("the same vfolder twice: %v", err)
	}
	if _, err := s.Purge(adminCtx(), m.ID); codeOf(t, err) != "vfolder-auto-mount_purge_conflict" {
		t.Errorf("purge of a ready auto mount: %v", err)
	}
	deleted, err := s.SoftDelete(adminCtx(), m.ID)
	if err != nil || deleted.State != lifecycle.StateDeleted || deleted.DeletedAt == nil {
		t.Fatalf("soft delete = %+v, %v", deleted, err)
	}
	if _, err := s.Update(adminCtx(), m.ID, vfolderautomount.UpdateInput{}); err == nil {
		t.Error("an empty update: want an error")
	}
	again, err := s.Create(adminCtx(), input(project, vf, "data"))
	if err != nil {
		t.Fatalf("create after a soft delete: %v", err)
	}
	if _, err := s.Restore(adminCtx(), m.ID); codeOf(t, err) != "vfolder-auto-mount_restore_conflict" {
		t.Errorf("restore beside a ready auto mount of the same vfolder: %v", err)
	}
	if _, err := s.SoftDelete(adminCtx(), again.ID); err != nil {
		t.Fatal(err)
	}
	restored, err := s.Restore(adminCtx(), m.ID)
	if err != nil || restored.State != lifecycle.StateReady || restored.DeletedAt != nil {
		t.Fatalf("restore = %+v, %v", restored, err)
	}
	if _, err := s.SoftDelete(adminCtx(), m.ID); err != nil {
		t.Fatal(err)
	}
	purged, err := s.Purge(adminCtx(), m.ID)
	if err != nil || purged.ID != m.ID {
		t.Fatalf("purge = %+v, %v", purged, err)
	}
	if _, err := s.Get(adminCtx(), m.ID); codeOf(t, err) != "vfolder-auto-mount_read_not-found" {
		t.Errorf("get after a purge: %v", err)
	}
}

func TestCreateRejectsAVFolderOutsideTheScopeOrNotReady(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	project, other := newProject(t, pool), newProject(t, pool)
	foreign := newVFolder(t, pool, other, lifecycle.StateReady)
	failed := newVFolder(t, pool, project, lifecycle.State("failed"))
	if _, err := s.Create(adminCtx(), input(project, foreign, "data")); codeOf(t, err) != "vfolder-auto-mount_create_conflict" {
		t.Errorf("a vfolder of another project: %v", err)
	}
	if _, err := s.Create(adminCtx(), input(project, failed, "data")); codeOf(t, err) != "vfolder-auto-mount_create_conflict" {
		t.Errorf("a vfolder that is not ready: %v", err)
	}
	missing := entity.NewID[entity.VFolderKind](uuid.Must(uuid.NewV7()))
	if _, err := s.Create(adminCtx(), input(project, missing, "data")); codeOf(t, err) != "vfolder-auto-mount_create_not-found" {
		t.Errorf("a vfolder that does not exist: %v", err)
	}
}

func TestPartialBulkCreateAnswersEachItem(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	project := newProject(t, pool)
	vf := newVFolder(t, pool, project, lifecycle.StateReady)
	res, err := s.PartialBulkCreate(adminCtx(), []vfolderautomount.CreateInput{
		input(project, vf, ".ssh"),
		input(project, vf, "data"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Successes) != 1 || len(res.Failed) != 1 || res.Failed[0].ID != 0 {
		t.Fatalf("result = %+v, want the first item failed and the second created", res)
	}
}

func TestScopedSearchAndTheDefaultState(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	project := newProject(t, pool)
	var kept, dropped vfolderautomount.AutoMount
	for i, dest := range []string{"kept", "dropped"} {
		vf := newVFolder(t, pool, project, lifecycle.StateReady)
		m, err := s.Create(adminCtx(), input(project, vf, dest))
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			kept = m
		} else {
			dropped = m
		}
	}
	if _, err := s.SoftDelete(adminCtx(), dropped.ID); err != nil {
		t.Fatal(err)
	}
	res, err := s.ScopedSearch(adminCtx(), vfolderautomount.Scope{Projects: []entity.ProjectID{project}}, vfolderautomount.SearchInput{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 1 || res.Items[0].ID != kept.ID {
		t.Fatalf("items = %+v, want the ready auto mount only", res.Items)
	}
	if _, err := s.ScopedSearch(adminCtx(), vfolderautomount.Scope{}, vfolderautomount.SearchInput{}); err == nil {
		t.Error("an empty scope: want an error")
	}
}

func TestListUnderLeavesOutAParentTheUserMayNotRead(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	project := newProject(t, pool)
	vf := newVFolder(t, pool, project, lifecycle.StateReady)
	m, err := s.Create(adminCtx(), input(project, vf, "data"))
	if err != nil {
		t.Fatal(err)
	}
	scope := vfolderautomount.Scope{Projects: []entity.ProjectID{project}}
	res, err := s.ListUnder(adminCtx(), scope, vfolderautomount.SearchInput{})
	if err != nil || len(res.Items) != 1 || res.Items[0].ID != m.ID {
		t.Fatalf("ListUnder as a superadmin = %+v, %v, want the auto mount", res, err)
	}
	if _, err := s.ScopedSearch(userCtx(), scope, vfolderautomount.SearchInput{}); codeOf(t, err) != "vfolder-auto-mount_search_forbidden" {
		t.Fatalf("ScopedSearch as a user with no permission: %v, want forbidden", err)
	}
	res, err = s.ListUnder(userCtx(), scope, vfolderautomount.SearchInput{})
	if err != nil {
		t.Fatalf("ListUnder as a user with no permission: %v, want no error", err)
	}
	if len(res.Items) != 0 || res.Total != 0 {
		t.Fatalf("ListUnder as a user with no permission = %+v, want an empty page", res)
	}
	holder := newHolder(t, pool, project.Runtime(), vfolderautomount.Type())
	res, err = s.ListUnder(holder, scope, vfolderautomount.SearchInput{})
	if err != nil || len(res.Items) != 1 || res.Items[0].ID != m.ID {
		t.Fatalf("ListUnder as a holder of READ in the project = %+v, %v, want the auto mount", res, err)
	}
	two := vfolderautomount.Scope{Projects: []entity.ProjectID{project}, VFolders: []entity.VFolderID{vf}}
	if _, err := s.ListUnder(adminCtx(), two, vfolderautomount.SearchInput{}); codeOf(t, err) != "vfolder-auto-mount_search_bad-request" {
		t.Errorf("two parents: %v, want invalid input", err)
	}
}

func TestOrdersUseAnIndex(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	spec, orders := vfolderautomountstore.SpecOf(s)
	searchtest.CheckOrderIndexes(t, pool, spec, orders)
}
