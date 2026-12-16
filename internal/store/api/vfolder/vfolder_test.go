package vfolderstore_test

import (
	"context"
	"errors"
	"net/netip"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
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

// adminCtx is the context of a request of a superadmin.
func adminCtx() context.Context {
	return ctxOf(requestctx.ActorUser{ID: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), Role: rbac.Superadmin})
}

func newStore(t *testing.T, pool *pgxpool.Pool) *vfolderstore.Store {
	t.Helper()
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	s, err := vfolderstore.New(vfolderstore.Deps{
		Pools:     db.NewPools(pool, nil, nil, ""),
		Gate:      rbacstore.NewGate(rbacstore.NewReader(), singletons),
		Audit:     audit.New(),
		Graph:     graph.New(),
		History:   history.New(),
		Positions: writepos.New(),
		Wakeup:    wake{},
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func codeOf(t *testing.T, err error) string {
	t.Helper()
	var ec *errcode.Error
	if !errors.As(err, &ec) {
		t.Fatalf("err = %v, want an errcode error", err)
	}
	return ec.Code()
}

// world is a domain with a general project, and the storage rows a create reads.
type world struct {
	pool    *pgxpool.Pool
	domain  uuid.UUID
	project entity.ProjectID
}

func newWorld(t *testing.T, pool *pgxpool.Pool) world {
	t.Helper()
	w := world{pool: pool}
	if err := pool.QueryRow(t.Context(), `INSERT INTO domains (name, state) VALUES ($1, 'ready') RETURNING id`, "home-"+suffix()).Scan(&w.domain); err != nil {
		t.Fatal(err)
	}
	w.project = w.addProject(t, "general", nil)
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
func (w world) addUser(t *testing.T) entity.UserID {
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
		SELECT 'u-'||gen_random_uuid()::text, gen_random_uuid()::text||'@example.com', $1, 'user', $2, false, rp.id, sp.id FROM rp, sp RETURNING id`, w.domain, policy).Scan(&id)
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

func TestCreateThenTheWorkerFinishesIt(t *testing.T) {
	pool := dbtest.New(t)
	w := newWorld(t, pool)
	s := newStore(t, pool)
	_, vol := w.addGroup(t)

	v, err := s.Create(adminCtx(), vfolder.CreateInput{Name: "data-" + suffix(), ProjectID: &w.project, StorageVolumeID: volumeID(vol)})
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
	if _, err := s.Create(adminCtx(), vfolder.CreateInput{Name: v.Name, ProjectID: &w.project, StorageVolumeID: volumeID(vol)}); codeOf(t, err) != "vfolder_create_conflict" {
		t.Errorf("the same name twice: %v", err)
	}
	if _, err := s.Create(adminCtx(), vfolder.CreateInput{Name: ".bashrc", ProjectID: &w.project, StorageVolumeID: volumeID(vol)}); err == nil {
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

	if _, err := s.Create(adminCtx(), vfolder.CreateInput{Name: "one", ProjectID: &w.project, StorageVolumeID: volumeID(volA)}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(adminCtx(), vfolder.CreateInput{Name: "two", ProjectID: &w.project, StorageVolumeID: volumeID(volA)}); codeOf(t, err) != "vfolder_create_conflict" {
		t.Errorf("a second vfolder on the group at its limit: %v", err)
	}
	if _, err := s.Create(adminCtx(), vfolder.CreateInput{Name: "two", ProjectID: &w.project, StorageVolumeID: volumeID(volB)}); err != nil {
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

	v, err := s.Create(adminCtx(), vfolder.CreateInput{Name: "ro-" + suffix(), ProjectID: &w.project, StorageVolumeID: volumeID(vol)})
	if err != nil {
		t.Fatal(err)
	}
	if v.DefaultMountPermission != vfolder.MountReadOnly {
		t.Errorf("default mount permission = %q, want ro", v.DefaultMountPermission)
	}
	rw := vfolder.MountReadWrite
	given, err := s.Create(adminCtx(), vfolder.CreateInput{Name: "rw-" + suffix(), ProjectID: &w.project, StorageVolumeID: volumeID(vol), DefaultMountPermission: &rw})
	if err != nil || given.DefaultMountPermission != vfolder.MountReadWrite {
		t.Errorf("a given permission = %+v, %v", given, err)
	}
}

// readyVFolder makes a ready vfolder of the project on the volume.
func (w world) readyVFolder(t *testing.T, project entity.ProjectID, volume uuid.UUID) entity.VFolderID {
	t.Helper()
	var id uuid.UUID
	err := w.pool.QueryRow(t.Context(), `INSERT INTO vfolders (name, project_id, storage_volume_id, quota_scope_id, default_mount_permission, state)
		VALUES ('v-'||$1::text, $2, $3, 'project:'||$2::text, 'rw', 'ready') RETURNING id`, suffix(), project.UUID(), volume).Scan(&id)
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
	if _, err := conn.Exec(t.Context(), `SET session_replication_role = replica`); err != nil {
		t.Fatal(err)
	}
	session, group := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	if _, err := conn.Exec(t.Context(), `INSERT INTO kernel_groups (id, session_id, role) VALUES ($1, $2, 'main')`, group, session); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(t.Context(), `INSERT INTO kernel_group_vfolder_mounts (kernel_group_id, vfolder_id, vfsubpath, mount_destination, mount_perm) VALUES ($1, $2, '.', '/home/work/d', 'rw')`, group, id); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(t.Context(), `INSERT INTO kernels (session_id, cluster_size, cluster_role, cluster_idx, local_rank, cluster_hostname, scaling_group, resource_group_id, domain_name, group_id, occupied_shares, repl_in_port, repl_out_port, stdin_port, stdout_port, use_host_network, state)
		VALUES ($1, 1, 'main', 0, 0, 'main', 'default', $2, 'home', $2, '{}', 0, 0, 0, 0, false, 'RUNNING')`, session, uuid.Must(uuid.NewV7())); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(t.Context(), `SET session_replication_role = DEFAULT`); err != nil {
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

	if _, err := s.SoftDelete(adminCtx(), id); codeOf(t, err) != "vfolder_soft-delete_conflict" {
		t.Errorf("delete of a mounted vfolder: %v", err)
	}
}

func TestSoftDeleteRestoreAndPurgeRequest(t *testing.T) {
	pool := dbtest.New(t)
	w := newWorld(t, pool)
	s := newStore(t, pool)
	_, vol := w.addGroup(t)
	id := w.readyVFolder(t, w.project, vol)

	if _, err := s.Purge(adminCtx(), id, vfolder.PurgeOptions{}); codeOf(t, err) != "vfolder_purge_conflict" {
		t.Errorf("purge of a ready vfolder: %v", err)
	}
	deleted, err := s.SoftDelete(adminCtx(), id)
	if err != nil || deleted.State != lifecycle.StateDeleted || deleted.DeletedAt == nil {
		t.Fatalf("soft delete = %+v, %v", deleted, err)
	}
	restored, err := s.Restore(adminCtx(), id)
	if err != nil || restored.State != lifecycle.StateReady || restored.DeletedAt != nil {
		t.Fatalf("restore = %+v, %v", restored, err)
	}
	if _, err := s.SoftDelete(adminCtx(), id); err != nil {
		t.Fatal(err)
	}
	requested, err := s.Purge(adminCtx(), id, vfolder.PurgeOptions{})
	if err != nil || requested.DesiredState != lifecycle.DesiredPurged {
		t.Fatalf("purge = %+v, %v", requested, err)
	}
	if _, err := s.Restore(adminCtx(), id); codeOf(t, err) != "vfolder_restore_conflict" {
		t.Errorf("restore after a purge request: %v", err)
	}
}

func TestAnotherUserCannotReadAPersonalVFolder(t *testing.T) {
	pool := dbtest.New(t)
	w := newWorld(t, pool)
	s := newStore(t, pool)
	_, vol := w.addGroup(t)
	owner, other := w.addUser(t), w.addUser(t)
	ownerID := owner.UUID()
	personal := w.addProject(t, "personal", &ownerID)
	id := w.readyVFolder(t, personal, vol)

	asOther := ctxOf(requestctx.ActorUser{ID: other, Role: rbac.User})
	if _, err := s.Get(asOther, id); err == nil {
		t.Error("another user read a vfolder of a personal project: want an error")
	}
	if _, err := s.Get(adminCtx(), id); err != nil {
		t.Errorf("a superadmin reads it: %v", err)
	}
}
