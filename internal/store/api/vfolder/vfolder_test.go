package vfolderstore_test

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/permission"
	"github.com/lablup/backend.ai/internal/domain/project"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	"github.com/lablup/backend.ai/internal/store/api/clientipmasking/clientipmaskingstoretest"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	vfolderstore "github.com/lablup/backend.ai/internal/store/api/vfolder"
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

func ctxOf(u requestctx.ActorUser) context.Context {
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

// countWake counts the wake-ups.
type countWake struct{ n *int }

func (c countWake) Notify(entity.Type) { *c.n++ }

func newStore(t *testing.T, pool *pgxpool.Pool) *vfolderstore.Store {
	t.Helper()
	return newStoreWith(t, pool, wake{})
}

func newStoreWith(t *testing.T, pool *pgxpool.Pool, wk interface{ Notify(entity.Type) }) *vfolderstore.Store {
	t.Helper()
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	s, err := vfolderstore.New(vfolderstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: clientipmaskingstoretest.Recorder(t), Positions: writepos.New()},
		Graph:    graph.New(),
		History:  history.New(),
		Wakeup:   wk,
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// world is a domain with a general project, and the storage rows a create reads.
type world struct {
	pool    *pgxpool.Pool
	domain  uuid.UUID
	project entity.ProjectID
	// policy is the storage policy of the domain, which holds create-vfolder.
	policy uuid.UUID
	// admin is the context of a request of a superadmin that has a row in users.
	admin context.Context
}

func newWorld(t *testing.T, pool *pgxpool.Pool) world {
	t.Helper()
	w := world{pool: pool}
	if err := pool.QueryRow(t.Context(), `INSERT INTO domains (name, state) VALUES ($1, 'ready') RETURNING id`, "home-"+suffix()).Scan(&w.domain); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(t.Context(), `WITH sp AS (INSERT INTO storage_policies (name, permissions) VALUES ('domain-'||$2::text, '{create-vfolder}') RETURNING id),
		d AS (UPDATE domains SET storage_policy_id = (SELECT id FROM sp) WHERE id = $1)
		SELECT id FROM sp`, w.domain, suffix()).Scan(&w.policy); err != nil {
		t.Fatal(err)
	}
	w.project = w.addProject(t, "general", nil)
	admin := w.addUserOf(t, "superadmin")
	w.admin = ctxOf(requestctx.ActorUser{ID: admin, Role: rbac.Superadmin})
	return w
}

// addProject makes a project of the domain and the graph nodes of the domain and the project.
func (w world) addProject(t *testing.T, kind string, creator *uuid.UUID) entity.ProjectID {
	t.Helper()
	policy := "pp" + suffix()
	if _, err := w.pool.Exec(t.Context(), `INSERT INTO project_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_network_count) VALUES ($1, 0, 0, 0)`, policy); err != nil {
		t.Fatal(err)
	}
	var id uuid.UUID
	err := w.pool.QueryRow(t.Context(), `INSERT INTO projects (domain_id, name, type, state, total_resource_slots, allowed_vfolder_hosts, resource_policy, creator_id)
		VALUES ($1, 'p-'||$2::text, $3, 'ready', '{}', '{}', $4, $5) RETURNING id`, w.domain, suffix(), kind, policy, creator).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	project := entity.NewID[entity.ProjectKind](id)
	tx, err := w.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	g := graph.New()
	if err := g.ProvisionGlobal(t.Context(), tx, entity.NewID[entity.DomainKind](w.domain).Runtime()); err != nil {
		t.Fatal(err)
	}
	if err := g.ProvisionGlobal(t.Context(), tx, project.Runtime()); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	return project
}

// addUser makes a user of the domain with the role user.
func (w world) addUser(t *testing.T) entity.UserID { return w.addUserOf(t, "user") }

// addUserOf makes a user of the domain with the role name.
func (w world) addUserOf(t *testing.T, role string) entity.UserID {
	t.Helper()
	policy := "up" + suffix()
	if _, err := w.pool.Exec(t.Context(), `INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
		VALUES ($1, 0, 0, 0, 0)`, policy); err != nil {
		t.Fatal(err)
	}
	var id uuid.UUID
	err := w.pool.QueryRow(t.Context(), `WITH rp AS (INSERT INTO resource_policies (name, default_for_unspecified) VALUES (gen_random_uuid()::text, 'UNLIMITED') RETURNING id),
		sp AS (INSERT INTO storage_policies (name) VALUES (gen_random_uuid()::text) RETURNING id)
		INSERT INTO users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id)
		SELECT 'u-'||gen_random_uuid()::text, gen_random_uuid()::text||'@example.com', $1, $3, $2, false, rp.id, sp.id FROM rp, sp RETURNING id`, w.domain, policy, role).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.UserKind](id)
}

// addGroup makes a storage group with one volume and returns the ids.
func (w world) addGroup(t *testing.T) (group, volume uuid.UUID) {
	t.Helper()
	if err := w.pool.QueryRow(t.Context(), `INSERT INTO storage_groups (name) VALUES ('g-'||$1::text) RETURNING id`, suffix()).Scan(&group); err != nil {
		t.Fatal(err)
	}
	if err := w.pool.QueryRow(t.Context(), `INSERT INTO storage_volumes (name, storage_group_id) VALUES ('v-'||$1::text, $2) RETURNING id`, suffix(), group).Scan(&volume); err != nil {
		t.Fatal(err)
	}
	return group, volume
}

func (w world) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := w.pool.Exec(t.Context(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

func volumeID(id uuid.UUID) *entity.StorageVolumeID {
	v := entity.NewID[entity.StorageVolumeKind](id)
	return &v
}

func TestCreateMakesACreatingVFolderWithItsFirstState(t *testing.T) {
	pool := dbtest.New(t)
	w := newWorld(t, pool)
	s := newStore(t, pool)
	_, vol := w.addGroup(t)

	v, err := s.Create(w.admin, vfolder.CreateInput{Name: "data-" + suffix(), ProjectID: &w.project, StorageVolumeID: volumeID(vol)})
	if err != nil {
		t.Fatal(err)
	}
	if v.State != vfolder.StateCreating || v.UsageMode != vfolder.UsageGeneral || v.QuotaScopeID != vfolder.QuotaScopeID(nil, w.project) {
		t.Fatalf("created = %+v", v)
	}
	var first string
	if err := pool.QueryRow(t.Context(), `SELECT to_state FROM transition_history WHERE target_id = $1 AND category = 'state' ORDER BY created_at, id LIMIT 1`, v.ID.UUID()).Scan(&first); err != nil || first != "creating" {
		t.Errorf("first state = %q, %v", first, err)
	}
	if _, err := s.Create(w.admin, vfolder.CreateInput{Name: v.Name, ProjectID: &w.project, StorageVolumeID: volumeID(vol)}); !errors.Is(err, errcode.Conflict) {
		t.Errorf("the same name twice: %v", err)
	}
	if _, err := s.Create(w.admin, vfolder.CreateInput{Name: ".bashrc", ProjectID: &w.project, StorageVolumeID: volumeID(vol)}); err == nil {
		t.Error("a reserved name: want an error")
	}
}

func TestCreateStopsAtTheLimitOfTheStorageGroup(t *testing.T) {
	pool := dbtest.New(t)
	w := newWorld(t, pool)
	s := newStore(t, pool)
	groupA, volA := w.addGroup(t)
	_, volB := w.addGroup(t)
	w.exec(t, `WITH sp AS (INSERT INTO storage_policies (name, max_vfolder_count) VALUES ('limit-'||$3::text, 1) RETURNING id)
		INSERT INTO project_storage_group_assignments (project_id, storage_group_id, storage_policy_id)
		SELECT $1, $2, sp.id FROM sp`, w.project, groupA, suffix())

	if _, err := s.Create(w.admin, vfolder.CreateInput{Name: "one", ProjectID: &w.project, StorageVolumeID: volumeID(volA)}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(w.admin, vfolder.CreateInput{Name: "two", ProjectID: &w.project, StorageVolumeID: volumeID(volA)}); !errors.Is(err, errcode.Conflict) {
		t.Errorf("a second vfolder on the group at its limit: %v", err)
	}
	if _, err := s.Create(w.admin, vfolder.CreateInput{Name: "two", ProjectID: &w.project, StorageVolumeID: volumeID(volB)}); err != nil {
		t.Errorf("a vfolder on a volume of another group: %v", err)
	}
}

func TestCreateTakesTheDefaultMountPermissionOfTheProfile(t *testing.T) {
	pool := dbtest.New(t)
	w := newWorld(t, pool)
	s := newStore(t, pool)
	_, vol := w.addGroup(t)
	w.exec(t, `WITH pr AS (INSERT INTO storage_profiles (name, default_mount_permission) VALUES ('profile-'||$2::text, 'ro') RETURNING id)
		UPDATE projects SET storage_profile_id = pr.id FROM pr WHERE projects.id = $1`, w.project, suffix())

	v, err := s.Create(w.admin, vfolder.CreateInput{Name: "ro-" + suffix(), ProjectID: &w.project, StorageVolumeID: volumeID(vol)})
	if err != nil {
		t.Fatal(err)
	}
	if v.DefaultMountPermission != vfolder.MountReadOnly {
		t.Errorf("default mount permission = %q, want ro", v.DefaultMountPermission)
	}
	rw := vfolder.MountReadWrite
	given, err := s.Create(w.admin, vfolder.CreateInput{Name: "rw-" + suffix(), ProjectID: &w.project, StorageVolumeID: volumeID(vol), DefaultMountPermission: &rw})
	if err != nil || given.DefaultMountPermission != vfolder.MountReadWrite {
		t.Errorf("a given permission = %+v, %v", given, err)
	}
}

// readyVFolder makes a ready vfolder of the project on the volume.
func (w world) readyVFolder(t *testing.T, project entity.ProjectID, volume uuid.UUID) entity.VFolderID {
	t.Helper()
	var id uuid.UUID
	err := w.pool.QueryRow(t.Context(), `INSERT INTO vfolders (name, project_id, storage_volume_id, quota_scope_id, default_mount_permission, state)
		VALUES ('v-'||$1::text, $2, $3, 'project:'||$2::uuid::text, 'rw', 'ready') RETURNING id`, suffix(), project.UUID(), volume).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.VFolderKind](id)
}

// mountInRunningSession mounts the vfolder in a kernel that is running.
func mountInRunningSession(t *testing.T, pool *pgxpool.Pool, id entity.VFolderID) {
	t.Helper()
	conn, err := pool.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	defer func() {
		if _, err := conn.Exec(t.Context(), `SET session_replication_role = DEFAULT`); err != nil {
			t.Error(err)
		}
	}()
	if _, err := conn.Exec(t.Context(), `SET session_replication_role = replica`); err != nil {
		t.Fatal(err)
	}
	session, group := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	if _, err := conn.Exec(t.Context(), `INSERT INTO kernel_groups (id, session_id, role, replica_count) VALUES ($1, $2, 'main', 1)`, group, session); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(t.Context(), `INSERT INTO kernel_group_vfolder_mounts (kernel_group_id, vfolder_id, subpath, mount_destination, mount_perm) VALUES ($1, $2, '.', '/home/work/d', 'rw')`, group, id); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(t.Context(), `INSERT INTO kernels (session_id, kernel_group_id, cluster_idx, local_rank, cluster_hostname, state, state_changed_at, updated_at)
		VALUES ($1, $2, 0, 0, 'main', 'running', now(), now())`, session, group); err != nil {
		t.Fatal(err)
	}
}

func TestSoftDeleteIsRefusedWhileASessionMountsTheVFolder(t *testing.T) {
	pool := dbtest.New(t)
	w := newWorld(t, pool)
	s := newStore(t, pool)
	_, vol := w.addGroup(t)
	id := w.readyVFolder(t, w.project, vol)

	mountInRunningSession(t, pool, id)

	if _, err := s.SoftDelete(w.admin, id); !errors.Is(err, errcode.Conflict) {
		t.Errorf("delete of a mounted vfolder: %v", err)
	}
}

func TestSoftDeleteIsRefusedWhileAReplicaMountsTheVFolder(t *testing.T) {
	pool := dbtest.New(t)
	w := newWorld(t, pool)
	s := newStore(t, pool)
	_, vol := w.addGroup(t)
	id := w.readyVFolder(t, w.project, vol)
	dep, revision := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	err := pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
		for _, st := range []struct {
			sql  string
			args []any
		}{
			// The rows name no deployment, revision or replica group.
			{`SET LOCAL session_replication_role = replica`, nil},
			{`INSERT INTO replicas (deployment_id, replica_group_id, revision_id, state, state_changed_at, traffic, runtime_id)
				VALUES ($1, gen_random_uuid(), $2, 'running', now(), 'active', 'pod')`, []any{dep, revision}},
			{`INSERT INTO deployment_revision_mounts (deployment_revision_id, vfolder_id, mount_destination, mount_permission)
				VALUES ($1, $2, '/data', 'ro')`, []any{revision, id.UUID()}},
		} {
			if _, err := tx.Exec(t.Context(), st.sql, st.args...); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := s.SoftDelete(w.admin, id); !errors.Is(err, errcode.Conflict) || !strings.Contains(err.Error(), dep.String()) {
		t.Errorf("delete of a vfolder a replica mounts = %v, want Conflict naming the deployment %s", err, dep)
	}
	if _, err := pool.Exec(t.Context(), `UPDATE replicas SET state = 'terminated', traffic = 'inactive' WHERE deployment_id = $1`, dep); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SoftDelete(w.admin, id); err != nil {
		t.Errorf("delete after the replica ended = %v", err)
	}
}

func TestSoftDeleteRestoreAndPurgeRequest(t *testing.T) {
	pool := dbtest.New(t)
	w := newWorld(t, pool)
	s := newStore(t, pool)
	_, vol := w.addGroup(t)
	id := w.readyVFolder(t, w.project, vol)

	if _, err := s.Purge(w.admin, id, vfolder.PurgeOptions{}); !errors.Is(err, errcode.Conflict) {
		t.Errorf("purge of a ready vfolder: %v", err)
	}
	deleted, err := s.SoftDelete(w.admin, id)
	if err != nil || deleted.State != lifecycle.StateDeleted || deleted.DeletedAt == nil {
		t.Fatalf("soft delete = %+v, %v", deleted, err)
	}
	restored, err := s.Restore(w.admin, id)
	if err != nil || restored.State != lifecycle.StateReady || restored.DeletedAt != nil {
		t.Fatalf("restore = %+v, %v", restored, err)
	}
	if _, err := s.SoftDelete(w.admin, id); err != nil {
		t.Fatal(err)
	}
	requested, err := s.Purge(w.admin, id, vfolder.PurgeOptions{})
	if err != nil || requested.DesiredState != lifecycle.DesiredPurged {
		t.Fatalf("purge = %+v, %v", requested, err)
	}
	if _, err := s.Restore(w.admin, id); !errors.Is(err, errcode.Conflict) {
		t.Errorf("restore after a purge request: %v", err)
	}
}

// userCtx is the context of a request of the user with the role user.
func userCtx(user entity.UserID) context.Context {
	return ctxOf(requestctx.ActorUser{ID: user, Role: rbac.User})
}

// grantIn gives the user a role of the scope that holds the permissions on the vfolders.
// It inserts one permissions row per bit (ck_permissions_single_bit).
func (w world) grantIn(t *testing.T, user entity.UserID, scope entity.RuntimeID, perms rbac.Permission) {
	t.Helper()
	var role uuid.UUID
	if err := w.pool.QueryRow(t.Context(), `INSERT INTO roles (name, source, state, scope_type, scope_id) VALUES ($1, 'custom', 'ready', $2, $3) RETURNING id`,
		"role-"+suffix(), string(scope.Type), scope.UUID).Scan(&role); err != nil {
		t.Fatal(err)
	}
	rest := perms
	for _, b := range permission.Bits() {
		if perms&b != 0 {
			w.exec(t, `INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, $2, $3, true)`, role, string(vfolder.Type()), int16(b))
			rest &^= b
		}
	}
	if rest != 0 {
		t.Fatalf("permission bits %b are not defined", rest)
	}
	w.exec(t, `INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2)`, user.UUID(), role)
}

// allowCreate lets the storage policy of the user create vfolders.
func (w world) allowCreate(t *testing.T, user entity.UserID) {
	t.Helper()
	w.exec(t, `UPDATE storage_policies SET permissions = '{create-vfolder}' WHERE id = (SELECT storage_policy_id FROM users WHERE id = $1)`, user.UUID())
}

func TestAnotherUserCannotReadAPersonalVFolder(t *testing.T) {
	pool := dbtest.New(t)
	w := newWorld(t, pool)
	s := newStore(t, pool)
	_, vol := w.addGroup(t)
	owner, other := w.addUser(t), w.addUser(t)
	ownerID := owner.UUID()
	personal := w.addProject(t, "personal", &ownerID)
	w.grantIn(t, owner, personal.Runtime(), rbac.PermissionRead)

	v, err := s.Create(w.admin, vfolder.CreateInput{Name: "mine-" + suffix(), ProjectID: &personal, StorageVolumeID: volumeID(vol)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(userCtx(owner), v.ID); err != nil {
		t.Errorf("the owner reads the vfolder of the personal project: %v", err)
	}
	if _, err := s.Get(userCtx(other), v.ID); err == nil {
		t.Error("another user read a vfolder of a personal project: want an error")
	}
}

// provisionGlobal gives the entity its permission graph node and its virtual entities, which a
// role of its scope needs.
func (w world) provisionGlobal(t *testing.T, id entity.RuntimeID) {
	t.Helper()
	tx, err := w.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	if err := graph.New().ProvisionGlobal(t.Context(), tx, id); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestListUnderAnswersTheRowsOfAParentTheUserMayRead(t *testing.T) {
	pool := dbtest.New(t)
	w := newWorld(t, pool)
	s := newStore(t, pool)
	_, vol := w.addGroup(t)
	owner, other := w.addUser(t), w.addUser(t)
	ownerID := owner.UUID()
	personal := w.addProject(t, "personal", &ownerID)
	w.grantIn(t, owner, personal.Runtime(), rbac.PermissionRead)
	w.provisionGlobal(t, owner.Runtime())
	w.grantIn(t, owner, owner.Runtime(), rbac.PermissionRead)
	// A search answers the ready vfolders, and Create makes one in the creating state.
	v := w.readyVFolder(t, personal, vol)

	byUser := vfolder.Scope{Users: []entity.UserID{owner}}
	res, err := s.ListUnder(userCtx(owner), byUser, vfolder.SearchInput{})
	if err != nil || len(res.Items) != 1 || res.Items[0].ID != v {
		t.Fatalf("ListUnder of the user scope as the owner = %+v, %v, want the vfolder of the personal project", res, err)
	}
	res, err = s.ListUnder(userCtx(owner), vfolder.Scope{Projects: []entity.ProjectID{personal}}, vfolder.SearchInput{})
	if err != nil || len(res.Items) != 1 {
		t.Fatalf("ListUnder of the project scope as the owner = %+v, %v, want the vfolder", res, err)
	}
	if _, err := s.ScopedSearch(userCtx(other), byUser, vfolder.SearchInput{}); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("ScopedSearch as another user = %v, want Forbidden", err)
	}
	res, err = s.ListUnder(userCtx(other), byUser, vfolder.SearchInput{})
	if err != nil || len(res.Items) != 0 || res.Total != 0 {
		t.Fatalf("ListUnder as another user = %+v, %v, want an empty page", res, err)
	}
	holder := w.addUser(t)
	w.grantIn(t, holder, personal.Runtime(), rbac.PermissionRead)
	res, err = s.ListUnder(userCtx(holder), vfolder.Scope{Projects: []entity.ProjectID{personal}}, vfolder.SearchInput{})
	if err != nil || len(res.Items) != 1 || res.Items[0].ID != v {
		t.Fatalf("ListUnder as a holder of READ in the project who is not the owner = %+v, %v, want the vfolder", res, err)
	}
	two := vfolder.Scope{Users: []entity.UserID{owner, other}}
	if _, err := s.ListUnder(w.admin, two, vfolder.SearchInput{}); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("ListUnder of two parents = %v, want InvalidInput", err)
	}
}

func TestCreateOnAVolumeNeedsAStoragePolicyPermission(t *testing.T) {
	pool := dbtest.New(t)
	w := newWorld(t, pool)
	s := newStore(t, pool)
	_, vol := w.addGroup(t)
	user := w.addUser(t)
	w.grantIn(t, user, w.project.Runtime(), rbac.PermissionCreate)
	w.exec(t, `UPDATE storage_policies SET permissions = '{}' WHERE id = $1`, w.policy)

	in := vfolder.CreateInput{Name: "policy-" + suffix(), ProjectID: &w.project, StorageVolumeID: volumeID(vol)}
	if _, err := s.Create(userCtx(user), in); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("create without the storage policy permission: %v, want forbidden", err)
	}
	w.allowCreate(t, user)
	if _, err := s.Create(userCtx(user), in); err != nil {
		t.Errorf("create with the storage policy permission: %v", err)
	}
}

func TestCloneReadsTheSourceAsAReference(t *testing.T) {
	pool := dbtest.New(t)
	w := newWorld(t, pool)
	s := newStore(t, pool)
	_, vol := w.addGroup(t)
	user := w.addUser(t)
	userID := user.UUID()
	personal := w.addProject(t, "personal", &userID)
	w.grantIn(t, user, personal.Runtime(), rbac.PermissionCreate)
	w.allowCreate(t, user)
	yes := true
	made, err := s.Create(w.admin, vfolder.CreateInput{Name: "source-" + suffix(), ProjectID: &w.project, StorageVolumeID: volumeID(vol), Cloneable: &yes})
	if err != nil {
		t.Fatal(err)
	}
	src := made.ID
	w.exec(t, `UPDATE vfolders SET state = 'ready' WHERE id = $1`, src.UUID())

	if _, err := s.Clone(userCtx(user), vfolder.CloneInput{SourceID: src, Name: "copy-" + suffix()}); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("clone of a source the user cannot read: %v, want forbidden", err)
	}
	w.grantIn(t, user, w.project.Runtime(), rbac.PermissionRead)
	if _, err := s.Clone(userCtx(user), vfolder.CloneInput{SourceID: src, Name: "copy-" + suffix()}); err != nil {
		t.Errorf("clone of a readable source: %v", err)
	}
}

func TestSearchOrdersAreServedByAnIndex(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	w := newWorld(t, pool)
	_, vol := w.addGroup(t)
	w.readyVFolder(t, w.project, vol)
	spec, orders := vfolderstore.SpecOf(s)
	searchtest.CheckOrderIndexes(t, pool, spec, orders)
}

// The purge request wakes the worker once: a repeated request, which changes nothing, does not.
func TestRepeatedPurgeRequestDoesNotWakeTheWorker(t *testing.T) {
	pool := dbtest.New(t)
	w := newWorld(t, pool)
	var n int
	s := newStoreWith(t, pool, countWake{n: &n})
	_, vol := w.addGroup(t)
	id := w.readyVFolder(t, w.project, vol)
	if _, err := s.SoftDelete(w.admin, id); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("wake-ups after the soft delete = %d, want 0", n)
	}
	if _, err := s.Purge(w.admin, id, vfolder.PurgeOptions{}); err != nil || n != 1 {
		t.Fatalf("first purge: wake-ups = %d, %v; want 1", n, err)
	}
	if _, err := s.Purge(w.admin, id, vfolder.PurgeOptions{}); err != nil || n != 1 {
		t.Fatalf("repeated purge: wake-ups = %d, %v; want still 1", n, err)
	}
	if _, err := s.Purge(w.admin, id, vfolder.PurgeOptions{Force: true}); err != nil || n != 2 {
		t.Fatalf("forced purge: wake-ups = %d, %v; want 2", n, err)
	}
	res, err := s.PartialBulkPurge(w.admin, []entity.VFolderID{id}, vfolder.PurgeOptions{Force: true})
	if err != nil || len(res.Successes) != 1 || n != 2 {
		t.Fatalf("repeated bulk purge: %+v, wake-ups = %d, %v; want still 2", res, n, err)
	}
}

func TestSessionOrdersAreServedByAnIndex(t *testing.T) {
	pool := dbtest.New(t)
	spec, orders := vfolderstore.SessionSpecOf(newStore(t, pool))
	searchtest.CheckOrderIndexes(t, pool, spec, orders)
}

func TestReadFillsTheOwnerEmailAndTheOwnerProjectName(t *testing.T) {
	pool := dbtest.New(t)
	w := newWorld(t, pool)
	s := newStore(t, pool)
	_, vol := w.addGroup(t)
	owner := w.addUser(t)
	ownerID := owner.UUID()
	var email, projectName string
	if err := pool.QueryRow(t.Context(), `SELECT email FROM users WHERE id = $1`, ownerID).Scan(&email); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(t.Context(), `SELECT name FROM projects WHERE id = $1`, w.project.UUID()).Scan(&projectName); err != nil {
		t.Fatal(err)
	}
	personal := w.addProject(t, "personal", &ownerID)
	mine, shared := w.readyVFolder(t, personal, vol), w.readyVFolder(t, w.project, vol)
	// The superadmin reads every vfolder. The share recipient case is the next test.

	got, err := s.Get(w.admin, mine)
	if err != nil || got.OwnerUserEmail == nil || *got.OwnerUserEmail != email || got.OwnerProjectName != nil || !isType(got, project.KindPersonal) {
		t.Fatalf("a personal vfolder = %+v, %v, want the owner email %q, no project name and the type personal", got, err, email)
	}
	got, err = s.Get(w.admin, shared)
	if err != nil || got.OwnerUserEmail != nil || got.OwnerProjectName == nil || *got.OwnerProjectName != projectName || !isType(got, project.KindGeneral) {
		t.Fatalf("a project vfolder = %+v, %v, want the project name %q, no email and the type general", got, err, projectName)
	}
	res, err := s.ListUnder(w.admin, vfolder.Scope{Projects: []entity.ProjectID{personal}}, vfolder.SearchInput{})
	if err != nil || len(res.Items) != 1 || res.Items[0].OwnerUserEmail == nil || *res.Items[0].OwnerUserEmail != email {
		t.Fatalf("a search = %+v, %v, want the owner email %q", res, err, email)
	}

	w.exec(t, `UPDATE projects SET creator_id = NULL WHERE id = $1`, personal.UUID())
	got, err = s.Get(w.admin, mine)
	if err != nil || got.OwnerUserEmail != nil || got.OwnerProjectName != nil || !isType(got, project.KindPersonal) {
		t.Fatalf("a vfolder whose owner is purged = %+v, %v, want no email, no project name and the type personal", got, err)
	}
}

func isType(v vfolder.VFolder, k project.Kind) bool {
	return v.OwnerProjectType != nil && *v.OwnerProjectType == string(k)
}

// sharing is a share of a vfolder of the sharer with the recipient, who finds it in its
// personal project.
type sharing struct {
	v                 entity.VFolderID
	recipientProject  entity.ProjectID
	sharer, recipient uuid.UUID
}

// share writes the accepted share and its edge of the permission graph, as the entity share
// store writes them on Accept.
func (w world) share(t *testing.T, in sharing) {
	t.Helper()
	w.exec(t, `INSERT INTO entity_shares (sharer_user_id, recipient_entity_type, recipient_entity_id, target_entity_type, target_entity_id, status)
		VALUES ($1, 'user', $2, 'vfolder', $3, 'accepted')`, in.sharer, in.recipient, in.v.UUID())
	tx, err := w.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	if err := graph.New().WidenShare(t.Context(), tx, graph.Link{Scope: in.recipientProject.Runtime(), Entity: in.v.Runtime()}, rbac.PermissionFull()); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestSharedPersonalVFolderShowsTheOwnerToTheRecipient(t *testing.T) {
	pool := dbtest.New(t)
	w := newWorld(t, pool)
	s := newStore(t, pool)
	_, vol := w.addGroup(t)
	owner, recipient := w.addUser(t), w.addUser(t)
	ownerID, recipientID := owner.UUID(), recipient.UUID()
	var email string
	if err := pool.QueryRow(t.Context(), `SELECT email FROM users WHERE id = $1`, ownerID).Scan(&email); err != nil {
		t.Fatal(err)
	}
	ownerProject := w.addProject(t, "personal", &ownerID)
	recipientProject := w.addProject(t, "personal", &recipientID)
	v := w.readyVFolder(t, ownerProject, vol)
	w.provisionGlobal(t, v.Runtime())
	w.provisionGlobal(t, recipient.Runtime())
	// The recipient searches the vfolders of its own personal project and has no role in the
	// project of the owner.
	w.grantIn(t, recipient, recipientProject.Runtime(), rbac.PermissionRead)

	w.share(t, sharing{v: v, recipientProject: recipientProject, sharer: ownerID, recipient: recipientID})

	res, err := s.MySearch(userCtx(recipient), vfolder.SearchInput{})
	if err != nil {
		t.Fatal(err)
	}
	var got *vfolder.VFolder
	for i := range res.Items {
		if res.Items[i].ID == v {
			got = &res.Items[i]
		}
	}
	if got == nil || got.OwnerUserEmail == nil || *got.OwnerUserEmail != email || got.OwnerProjectName != nil || !isType(*got, project.KindPersonal) || !got.Permissions.Covers(rbac.PermissionRead) {
		t.Fatalf("the shared vfolder in MySearch = %+v, want the owner email %q, no project name, the type personal and READ", got, email)
	}
}

// A folder a deployment that has not ended runs on is not purged without force: the folder is in
// the mounts of an ordinary revision or is the model folder of a model revision.
func TestPurgeOfAFolderADeploymentRunsOnIsAConflict(t *testing.T) {
	pool := dbtest.New(t)
	w := newWorld(t, pool)
	s := newStore(t, pool)
	_, vol := w.addGroup(t)
	uses := map[string]string{
		"a mount": `INSERT INTO deployment_revision_mounts (deployment_revision_id, vfolder_id, mount_destination, mount_permission)
			VALUES ($1, $2, '/data', 'ro')`,
		"a model folder": `INSERT INTO model_revisions (model_deployment_id, revision_number, deployment_revision_id, model_vfolder_id)
			VALUES (gen_random_uuid(), 1, $1, $2)`,
	}
	for name, use := range uses {
		t.Run(name, func(t *testing.T) {
			id := w.readyVFolder(t, w.project, vol)
			if _, err := s.SoftDelete(w.admin, id); err != nil {
				t.Fatal(err)
			}
			conn, err := pool.Acquire(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Release()
			exec := func(sql string, args ...any) {
				t.Helper()
				if _, err := conn.Exec(t.Context(), sql, args...); err != nil {
					t.Fatalf("%s: %v", sql, err)
				}
			}
			dep, revision := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
			// The rows name no owner, image or resource group.
			exec(`SET session_replication_role = replica`)
			defer exec(`RESET session_replication_role`)
			exec(`INSERT INTO deployments (id, name, owner_id, project_id, domain_id, resource_group_id, state, desired_state, state_changed_at, updated_at, replica_count)
				VALUES ($1, $2, gen_random_uuid(), gen_random_uuid(), gen_random_uuid(), gen_random_uuid(), 'ready', 'ready', now(), now(), 1)`, dep, "d-"+suffix())
			exec(`INSERT INTO deployment_revisions (id, deployment_id, revision_number) VALUES ($1, $2, 1)`, revision, dep)
			exec(use, revision, id.UUID())
			if _, err := s.Purge(w.admin, id, vfolder.PurgeOptions{}); !errors.Is(err, errcode.Conflict) {
				t.Errorf("purge of the folder of a deployment = %v, want Conflict", err)
			}
			exec(`UPDATE deployments SET state = 'terminated', terminated_at = now() WHERE id = $1`, dep)
			if _, err := s.Purge(w.admin, id, vfolder.PurgeOptions{}); err != nil {
				t.Errorf("purge of the folder of a terminated deployment = %v", err)
			}
		})
	}
}
