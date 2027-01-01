package storagevolumestore_test

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/storagevolume"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	storagevolumestore "github.com/lablup/backend.ai/internal/store/api/storagevolume"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

type dropAudit struct{}

func (dropAudit) Record(context.Context, pgx.Tx, audit.Entry) error { return nil }

func actorCtx(role rbac.SystemRole, user entity.UserID, domain entity.DomainID) context.Context {
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	u := requestctx.ActorUser{ID: user, Role: role, DomainID: domain}
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

func userCtx(role rbac.SystemRole) context.Context {
	return actorCtx(role, entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), entity.NewID[entity.DomainKind](uuid.Must(uuid.NewV7())))
}

type env struct {
	store       *storagevolumestore.Store
	global      entity.RuntimeID
	pool        *pgxpool.Pool
	admin, user context.Context
}

func newEnv(t *testing.T) env {
	t.Helper()
	pool := dbtest.New(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	store, err := storagevolumestore.New(storagevolumestore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: dropAudit{}, Positions: writepos.New()},
		History:  history.New(),
		Graph:    graph.New(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return env{store: store, global: singletons.Global, pool: pool, admin: userCtx(rbac.Superadmin), user: userCtx(rbac.User)}
}

// inReplica runs fn in a transaction with the foreign keys off: the fixtures of the tables
// other entities own need no rows of their parents. The transaction is committed.
func (e env) inReplica(t *testing.T, fn func(tx pgx.Tx)) {
	t.Helper()
	tx, err := e.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(t.Context())) }()
	if _, err := tx.Exec(t.Context(), `SET LOCAL session_replication_role = replica`); err != nil {
		t.Fatal(err)
	}
	fn(tx)
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func mustExec(t *testing.T, tx pgx.Tx, sql string, args ...any) {
	t.Helper()
	if _, err := tx.Exec(t.Context(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func (e env) group(t *testing.T) uuid.UUID {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO storage_groups (id, name) VALUES ($1, $2)`, id, id.String()); err != nil {
		t.Fatal(err)
	}
	if err := dbtest.InTx(t, e.pool, func(tx pgx.Tx) error {
		return graph.New().ProvisionGlobal(t.Context(), tx, entity.NewID[entity.StorageGroupKind](id).Runtime())
	}); err != nil {
		t.Fatal(err)
	}
	return id
}

func (e env) policy(t *testing.T, permissions ...string) uuid.UUID {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	if permissions == nil {
		permissions = []string{}
	}
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO storage_policies (id, name, permissions) VALUES ($1, $2, $3)`, id, id.String(), permissions); err != nil {
		t.Fatal(err)
	}
	return id
}

// world is a user in a project of a domain.
type world struct {
	user, project, domain uuid.UUID
}

// worldPolicies are the storage policies of the user, the project and the domain. The user
// always has one; a nil policy of the project or the domain is null.
type worldPolicies struct {
	user            uuid.UUID
	project, domain *uuid.UUID
	projectDeleted  bool
}

func (e env) world(t *testing.T, p worldPolicies) world {
	t.Helper()
	w := world{user: uuid.Must(uuid.NewV7()), project: uuid.Must(uuid.NewV7()), domain: uuid.Must(uuid.NewV7())}
	userNode, projectNode := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	state := "ready"
	if p.projectDeleted {
		state = "deleted"
	}
	e.inReplica(t, func(tx pgx.Tx) {
		mustExec(t, tx, `INSERT INTO domains (id, name, state, storage_policy_id) VALUES ($1, 'd-'||gen_random_uuid()::text, 'ready', $2)`, w.domain, p.domain)
		mustExec(t, tx, `INSERT INTO users (id, username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id)
			VALUES ($1, 'u-'||gen_random_uuid()::text, gen_random_uuid()::text||'@example.com', $2, 'user', 'p', false, gen_random_uuid(), $3)`, w.user, w.domain, p.user)
		mustExec(t, tx, `INSERT INTO projects (id, domain_id, name, type, state, deleted_at, total_resource_slots, allowed_vfolder_hosts, resource_policy, storage_policy_id)
			VALUES ($1, $2, 'g-'||gen_random_uuid()::text, 'general', $3::varchar, CASE WHEN $3::varchar = 'ready' THEN NULL ELSE now() END, '{}', '{}', 'p', $4)`, w.project, w.domain, state, p.project)
		mustExec(t, tx, `INSERT INTO virtual_entities (id, entity_type, entity_id) VALUES ($1, 'user', $2)`, userNode, w.user)
		mustExec(t, tx, `INSERT INTO virtual_entities (id, entity_type, entity_id) VALUES ($1, 'project', $2)`, projectNode, w.project)
		mustExec(t, tx, `INSERT INTO entity_memberships (virtual_entity_id, member_entity_id, capped) VALUES ($1, $2, false)`, projectNode, userNode)
	})
	return w
}

func (w world) ctx() context.Context {
	return actorCtx(rbac.Superadmin, entity.NewID[entity.UserKind](w.user), entity.NewID[entity.DomainKind](w.domain))
}

// assignee is the user, the project or the domain that holds a storage group assignment.
type assignee struct {
	insert string // of the assignment: the holder, the group and the policy
	id     uuid.UUID
}

func (w world) asUser() assignee {
	return assignee{"INSERT INTO user_storage_group_assignments (user_id, storage_group_id, storage_policy_id) VALUES ($1, $2, $3)", w.user}
}

func (w world) asProject() assignee {
	return assignee{"INSERT INTO project_storage_group_assignments (project_id, storage_group_id, storage_policy_id) VALUES ($1, $2, $3)", w.project}
}

func (w world) asDomain() assignee {
	return assignee{"INSERT INTO domain_storage_group_assignments (domain_id, storage_group_id, storage_policy_id) VALUES ($1, $2, $3)", w.domain}
}

func (e env) assign(t *testing.T, to assignee, group, policy uuid.UUID) {
	t.Helper()
	e.inReplica(t, func(tx pgx.Tx) {
		mustExec(t, tx, to.insert, to.id, group, policy)
	})
}

// permissionsByName returns the permissions MyPermissions gives per volume name.
func (e env) permissionsByName(t *testing.T, w world) map[string][]string {
	t.Helper()
	list, err := e.store.MyPermissions(w.ctx())
	if err != nil {
		t.Fatal(err)
	}
	got := make(map[string][]string, len(list))
	for _, item := range list {
		names := make([]string, len(item.Permissions))
		for i, p := range item.Permissions {
			names[i] = p.Name()
		}
		slices.Sort(names)
		got[item.Name] = names
	}
	return got
}

func (e env) volume(t *testing.T, name string, group *uuid.UUID) entity.StorageVolumeID {
	t.Helper()
	var id uuid.UUID
	if err := e.pool.QueryRow(t.Context(),
		`INSERT INTO storage_volumes (name, storage_group_id) VALUES ($1, $2) RETURNING id`, name, group).Scan(&id); err != nil {
		t.Fatal(err)
	}
	vid := entity.NewID[entity.StorageVolumeKind](id)
	if err := dbtest.InTx(t, e.pool, func(tx pgx.Tx) error {
		scopes := []entity.RuntimeID{e.global}
		if group != nil {
			scopes = append(scopes, entity.NewID[entity.StorageGroupKind](*group).Runtime())
		}
		return graph.New().ProvisionIn(t.Context(), tx, vid.Runtime(), scopes)
	}); err != nil {
		t.Fatal(err)
	}
	return vid
}

func TestGetUpdateAndSearch(t *testing.T) {
	e := newEnv(t)
	s, admin, user := e.store, e.admin, e.user
	id := e.volume(t, "vol", nil)
	got, err := s.Get(admin, id)
	if err != nil || got.Name != "vol" || got.State != lifecycle.StateReady {
		t.Fatalf("Get() = %+v, %v", got, err)
	}
	upd, err := s.Update(admin, id, storagevolume.UpdateInput{
		StatusStaleAfterSeconds: patch.Set(120),
		UsageExposure:           patch.Set([]storagevolume.UsageField{storagevolume.UsageUsedBytes}),
	})
	if err != nil || int(upd.StatusStaleAfter.Seconds()) != 120 || !slices.Equal(upd.UsageExposure, []storagevolume.UsageField{storagevolume.UsageUsedBytes}) {
		t.Fatalf("Update() = %+v, %v", upd, err)
	}
	if _, err := s.Update(user, id, storagevolume.UpdateInput{StatusStaleAfterSeconds: patch.Set(1)}); err == nil {
		t.Error("a user with no permission cannot update")
	}
	if _, err := s.Update(admin, id, storagevolume.UpdateInput{StatusStaleAfterSeconds: patch.Set(0)}); err == nil {
		t.Error("a stale after under one second is invalid input")
	}
	res, err := s.GlobalSearch(admin, storagevolume.SearchInput{})
	if err != nil || res.Total != 1 {
		t.Errorf("GlobalSearch() = %+v, %v", res, err)
	}
}

func TestListUnderStorageGroups(t *testing.T) {
	e := newEnv(t)
	one, two := e.group(t), e.group(t)
	e.volume(t, "in-one-a", &one)
	e.volume(t, "in-one-b", &one)
	e.volume(t, "in-two", &two)
	e.volume(t, "no-group", nil)
	lists, err := e.store.ListUnderStorageGroups(e.admin, storagevolume.GroupListInput{
		Groups: []entity.StorageGroupID{entity.NewID[entity.StorageGroupKind](one), entity.NewID[entity.StorageGroupKind](two)},
	})
	if err != nil || len(lists) != 2 {
		t.Fatalf("ListUnderStorageGroups() = %+v, %v", lists, err)
	}
	if lists[0].Page.Total != 2 || len(lists[0].Page.Items) != 2 || lists[1].Page.Total != 1 || len(lists[1].Page.Items) != 1 {
		t.Errorf("the pages of the groups = %+v", lists)
	}
	if _, err := e.store.ListUnderStorageGroups(e.admin, storagevolume.GroupListInput{
		Groups: []entity.StorageGroupID{entity.NewID[entity.StorageGroupKind](one), entity.NewID[entity.StorageGroupKind](one)},
	}); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("a group named twice = %v, want InvalidInput", err)
	}
}

func TestListUnderStorageGroupsAsksTheReadOfEachGroup(t *testing.T) {
	e := newEnv(t)
	allowed, other := e.group(t), e.group(t)
	e.volume(t, "in-allowed", &allowed)
	e.volume(t, "in-other", &other)
	user := e.userWithReadIn(t, entity.NewID[entity.StorageGroupKind](allowed).Runtime())
	lists, err := e.store.ListUnderStorageGroups(user, storagevolume.GroupListInput{
		Groups: []entity.StorageGroupID{entity.NewID[entity.StorageGroupKind](allowed), entity.NewID[entity.StorageGroupKind](other)},
	})
	if err != nil || len(lists) != 2 {
		t.Fatalf("ListUnderStorageGroups() = %+v, %v", lists, err)
	}
	if len(lists[0].Page.Items) != 1 || lists[0].Page.Items[0].Name != "in-allowed" {
		t.Errorf("the allowed group = %+v", lists[0])
	}
	if len(lists[1].Page.Items) != 0 || lists[1].Page.Total != 0 {
		t.Errorf("a group in which the user may not read has an empty page, got %+v", lists[1])
	}
}

// userWithReadIn is a user who holds READ on the storage volumes of one scope and is not a
// superadmin.
func (e env) userWithReadIn(t *testing.T, scope entity.RuntimeID) context.Context {
	t.Helper()
	return e.userWithReadOfTypeIn(t, scope, storagevolume.Type())
}

// userWithReadOfTypeIn is a user who holds READ on the entities of a type in one scope and is
// not a superadmin.
func (e env) userWithReadOfTypeIn(t *testing.T, scope entity.RuntimeID, typ entity.Type) context.Context {
	t.Helper()
	w := e.world(t, worldPolicies{user: e.policy(t)})
	var role uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `INSERT INTO roles (name, source, state, scope_type, scope_id) VALUES ($1, 'custom', 'ready', $2, $3) RETURNING id`,
		"role-"+uuid.Must(uuid.NewV7()).String(), string(scope.Type), scope.UUID).Scan(&role); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, $2, $3, true)`,
		role, string(typ), int16(rbac.PermissionRead)); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2)`, w.user, role); err != nil {
		t.Fatal(err)
	}
	u := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](w.user), Role: rbac.User}
	ctx := requestctx.WithRequestID(context.Background(), "request-3")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

// userWithUpdate is a user who holds UPDATE on every storage volume and is not a superadmin.
func (e env) userWithUpdate(t *testing.T) context.Context {
	t.Helper()
	singletons, err := rbacstore.LoadSingletons(t.Context(), e.pool)
	if err != nil {
		t.Fatal(err)
	}
	w := e.world(t, worldPolicies{user: e.policy(t)})
	var role uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `INSERT INTO roles (name, source, state, scope_type, scope_id) VALUES ($1, 'custom', 'ready', $2, $3) RETURNING id`,
		"role-"+uuid.Must(uuid.NewV7()).String(), string(singletons.Global.Type), singletons.Global.UUID).Scan(&role); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, $2, $3, true)`,
		role, string(storagevolume.Type()), int16(rbac.PermissionUpdate)); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2)`, w.user, role); err != nil {
		t.Fatal(err)
	}
	u := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](w.user), Role: rbac.User}
	ctx := requestctx.WithRequestID(context.Background(), "request-2")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

func TestStorageGroupChangeNeedsTheSuperadmin(t *testing.T) {
	e := newEnv(t)
	user := e.userWithUpdate(t)
	group := e.group(t)
	gated, plain := e.volume(t, "gated", nil), e.volume(t, "plain", nil)
	if _, err := e.store.Update(user, gated, storagevolume.UpdateInput{StorageGroupID: patch.Set(entity.NewID[entity.StorageGroupKind](group))}); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("a user sets the storage group: %v, want forbidden", err)
	}
	if _, err := e.store.Update(user, plain, storagevolume.UpdateInput{StatusStaleAfterSeconds: patch.Set(60)}); err != nil {
		t.Errorf("a user edits another field: %v", err)
	}
	items := []storagevolume.UpdateItem{
		{ID: gated, Input: storagevolume.UpdateInput{StorageGroupID: patch.Set(entity.NewID[entity.StorageGroupKind](group))}},
		{ID: plain, Input: storagevolume.UpdateInput{StatusStaleAfterSeconds: patch.Set(90)}},
	}
	res, err := e.store.PartialBulkUpdate(user, items)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Successes) != 1 || res.Successes[0].ID != plain || len(res.Failed) != 1 ||
		res.Failed[0].ID != gated || !errors.Is(res.Failed[0].Err, errcode.Forbidden) {
		t.Errorf("bulk update by a user: %+v", res)
	}
	if got, err := e.store.Get(e.admin, gated); err != nil || got.StorageGroupID != nil {
		t.Errorf("after the refusal the storage group = %v, %v, want none", got.StorageGroupID, err)
	}
	res, err = e.store.PartialBulkUpdate(e.admin, items)
	if err != nil || len(res.Successes) != 2 || len(res.Failed) != 0 || res.Successes[0].ID != gated {
		t.Errorf("bulk update by the superadmin: %+v, %v", res, err)
	}
	twice := []storagevolume.UpdateItem{items[0], {ID: gated, Input: storagevolume.UpdateInput{StatusStaleAfterSeconds: patch.Set(30)}}}
	if _, err := e.store.PartialBulkUpdate(e.admin, twice); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("a volume named twice: %v, want invalid input", err)
	}
}

func TestSoftDeleteAndRestore(t *testing.T) {
	e := newEnv(t)
	s, admin := e.store, e.admin
	id := e.volume(t, "vol", nil)
	v, err := s.SoftDelete(admin, id)
	if err != nil || v.State != lifecycle.StateDeleted || v.DeletedAt == nil {
		t.Fatalf("SoftDelete() = %+v, %v", v, err)
	}
	ready, err := s.GlobalSearch(admin, storagevolume.SearchInput{})
	if err != nil || ready.Total != 0 {
		t.Errorf("a search with no state returns the ready volumes: %+v, %v", ready, err)
	}
	deleted := storagevolume.Filter{State: &query.EnumFilter[lifecycle.State]{Equals: new(lifecycle.StateDeleted)}}
	all, err := s.GlobalSearch(admin, storagevolume.SearchInput{Filter: deleted})
	if err != nil || all.Total != 1 {
		t.Errorf("a search for the deleted state = %+v, %v", all, err)
	}
	r, err := s.Restore(admin, id)
	if err != nil || r.State != lifecycle.StateReady || r.DeletedAt != nil {
		t.Fatalf("Restore() = %+v, %v", r, err)
	}
	if _, err := s.Get(admin, entity.NewID[entity.StorageVolumeKind](uuid.Must(uuid.NewV7()))); err == nil {
		t.Error("a volume that does not exist is not found")
	} else if k, ok := errcode.KindOf(err); !ok || k != errcode.NotFound {
		t.Errorf("kind = %v, want NotFound", k)
	}
}

func TestMyPermissions(t *testing.T) {
	e := newEnv(t)
	group, other := e.group(t), e.group(t)
	policy := e.policy(t, "create-vfolder", "mount-in-session")
	w := e.world(t, worldPolicies{user: e.policy(t)})
	inGroup := e.volume(t, "in-group", &group)
	e.volume(t, "other-group", &other)
	e.volume(t, "no-group", nil)
	e.assign(t, w.asUser(), group, policy)
	list, err := e.store.MyPermissions(w.ctx())
	if err != nil || len(list) != 1 {
		t.Fatalf("MyPermissions() = %+v, %v; a volume with no permission is not listed", list, err)
	}
	if list[0].VolumeID != inGroup || list[0].Name != "in-group" {
		t.Errorf("volume = %+v, want the volume of the assigned storage group", list[0])
	}
	want := []storagevolume.Permission{storagevolume.PermissionCreate, storagevolume.PermissionMountInSession}
	got := slices.Clone(list[0].Permissions)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("permissions = %v, want %v", got, want)
	}
}

func TestMyPermissionsFollowTheStoragePolicyOfTheOwners(t *testing.T) {
	e := newEnv(t)
	group := e.group(t)
	read := e.policy(t, "download-file")
	write := e.policy(t, "upload-file")
	invite := e.policy(t, "invite-others")
	cases := []struct {
		name   string
		build  func(t *testing.T) world
		volume *uuid.UUID
		want   []string
	}{
		{"policy of the user", func(t *testing.T) world { return e.world(t, worldPolicies{user: read}) }, nil, []string{"download_file"}},
		{"policy of the project", func(t *testing.T) world {
			return e.world(t, worldPolicies{user: e.policy(t), project: &write})
		}, nil, []string{"upload_file"}},
		{"policy of the domain", func(t *testing.T) world {
			return e.world(t, worldPolicies{user: e.policy(t), domain: &invite})
		}, nil, []string{"invite_others"}},
		{"policy of a deleted project is not counted", func(t *testing.T) world {
			return e.world(t, worldPolicies{user: e.policy(t), project: &write, projectDeleted: true})
		}, nil, nil},
		{"union of the policies of the user, the project and the domain", func(t *testing.T) world {
			return e.world(t, worldPolicies{user: read, project: &write, domain: &invite})
		}, &group, []string{"download_file", "invite_others", "upload_file"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := c.build(t)
			name := "vol-" + uuid.Must(uuid.NewV7()).String()
			e.volume(t, name, c.volume)
			got := e.permissionsByName(t, w)[name]
			if !slices.Equal(got, c.want) {
				t.Errorf("permissions = %v, want %v", got, c.want)
			}
		})
	}
}

func TestMyPermissionsFollowTheGroupAssignments(t *testing.T) {
	e := newEnv(t)
	group, other := e.group(t), e.group(t)
	w := e.world(t, worldPolicies{user: e.policy(t)})
	e.volume(t, "in", &group)
	e.volume(t, "out", &other)
	e.assign(t, w.asProject(), group, e.policy(t, "modify-vfolder"))
	e.assign(t, w.asDomain(), group, e.policy(t, "delete-vfolder"))
	e.assign(t, w.asUser(), group, e.policy(t, "create-vfolder"))
	got := e.permissionsByName(t, w)
	if want := []string{"create", "delete", "modify"}; !slices.Equal(got["in"], want) {
		t.Errorf("permissions of the volume in the group = %v, want %v", got["in"], want)
	}
	if _, ok := got["out"]; ok {
		t.Errorf("the volume of another group is listed: %v", got["out"])
	}
}

func TestMyPermissionsAreEmptyWithoutAssignments(t *testing.T) {
	e := newEnv(t)
	e.volume(t, "vol", nil)
	list, err := e.store.MyPermissions(e.admin)
	if err != nil || len(list) != 0 {
		t.Errorf("MyPermissions() = %+v, %v; a user with no assignment has no volume", list, err)
	}
}

func TestSearchOrdersAreServedByAnIndex(t *testing.T) {
	e := newEnv(t)
	spec, orders := storagevolumestore.SpecOf(e.store)
	searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
}

// plainCtx is a context of the user of the world who is not a superadmin and holds READ on
// the user entity itself.
func (e env) plainCtx(t *testing.T, w world) context.Context {
	t.Helper()
	var node uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `SELECT id FROM virtual_entities WHERE entity_type = 'user' AND entity_id = $1`, w.user).Scan(&node); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO entity_memberships (virtual_entity_id, member_entity_id, capped) VALUES ($1, $1, false) ON CONFLICT DO NOTHING`,
		`INSERT INTO scope_bindings (virtual_entity_id, scope_entity_id, permission_cap) VALUES ($1, $1, NULL) ON CONFLICT DO NOTHING`,
	} {
		if _, err := e.pool.Exec(t.Context(), q, node); err != nil {
			t.Fatal(err)
		}
	}
	var role uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `INSERT INTO roles (name, source, state, scope_type, scope_id) VALUES ($1, 'custom', 'ready', 'user', $2) RETURNING id`,
		"role-"+uuid.Must(uuid.NewV7()).String(), w.user).Scan(&role); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, 'user', $2, true)`, role, int16(rbac.PermissionRead)); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2)`, w.user, role); err != nil {
		t.Fatal(err)
	}
	return actorCtx(rbac.User, entity.NewID[entity.UserKind](w.user), entity.NewID[entity.DomainKind](w.domain))
}

func TestBulkGetUsableReadsTheVolumesTheUserMayUse(t *testing.T) {
	e := newEnv(t)
	group := e.group(t)
	inGroup, free := e.volume(t, "in-group", &group), e.volume(t, "no-group", nil)
	ids := []entity.StorageVolumeID{inGroup, free}

	column := e.world(t, worldPolicies{user: e.policy(t, "download-file")})
	res, err := e.store.BulkGetUsable(e.plainCtx(t, column), ids)
	if err != nil || len(res.Successes) != 2 || len(res.Failed) != 0 {
		t.Errorf("a user with a policy column = %+v, %v, want both volumes, with and without a group", res, err)
	}

	none := e.world(t, worldPolicies{user: e.policy(t)})
	res, err = e.store.BulkGetUsable(e.plainCtx(t, none), ids)
	if err != nil || len(res.Successes) != 0 || len(res.Failed) != 2 {
		t.Errorf("a user that may use no volume = %+v, %v, want both in Failed", res, err)
	}

	assigned := e.world(t, worldPolicies{user: e.policy(t)})
	e.assign(t, assigned.asProject(), group, e.policy(t, "modify-vfolder"))
	res, err = e.store.BulkGetUsable(e.plainCtx(t, assigned), ids)
	if err != nil || len(res.Successes) != 1 || res.Successes[0].ID != inGroup || len(res.Failed) != 1 || res.Failed[0].ID != free {
		t.Errorf("a user with a group assignment = %+v, %v, want the volume of the group only", res, err)
	}

	res, err = e.store.BulkGetUsable(e.admin, ids)
	if err != nil || len(res.Successes) != 2 || len(res.Failed) != 0 {
		t.Errorf("the superadmin = %+v, %v, want both", res, err)
	}
	if _, err := e.store.BulkGetUsable(e.admin, nil); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("no volume named: %v, want invalid input", err)
	}
}

// groupOwns reports whether the node of the storage group owns the node of the volume.
func (e env) groupOwns(t *testing.T, group uuid.UUID, volume entity.StorageVolumeID) bool {
	t.Helper()
	var n int
	if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM entity_memberships em
		JOIN virtual_entities s ON s.id = em.virtual_entity_id AND s.entity_type = 'storage_group' AND s.entity_id = $1
		JOIN virtual_entities m ON m.id = em.member_entity_id AND m.entity_type = 'storage_volume' AND m.entity_id = $2`,
		group, volume.UUID()).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n > 0
}

func TestUpdateMovesTheVolumeBetweenStorageGroups(t *testing.T) {
	e := newEnv(t)
	one, two := e.group(t), e.group(t)
	id := e.volume(t, "vol", &one)
	if !e.groupOwns(t, one, id) {
		t.Fatal("the group of the fixture does not own the volume")
	}
	if _, err := e.store.Update(e.admin, id, storagevolume.UpdateInput{StorageGroupID: patch.Set(entity.NewID[entity.StorageGroupKind](two))}); err != nil {
		t.Fatal(err)
	}
	if e.groupOwns(t, one, id) || !e.groupOwns(t, two, id) {
		t.Errorf("after the move: owned by the old group %v, by the new group %v", e.groupOwns(t, one, id), e.groupOwns(t, two, id))
	}
	if _, err := e.store.Update(e.admin, id, storagevolume.UpdateInput{StorageGroupID: patch.Null[entity.StorageGroupID]()}); err != nil {
		t.Fatal(err)
	}
	if e.groupOwns(t, two, id) {
		t.Error("a detached volume stays owned by its old group")
	}
}

func TestBulkGetUsableFollowsEachPolicyColumnAndTheState(t *testing.T) {
	e := newEnv(t)
	vol := e.volume(t, "vol", nil)
	ids := []entity.StorageVolumeID{vol}
	read := e.policy(t, "download-file")

	byProject := e.world(t, worldPolicies{user: e.policy(t), project: &read})
	byDomain := e.world(t, worldPolicies{user: e.policy(t), domain: &read})
	for name, w := range map[string]world{"project column": byProject, "domain column": byDomain} {
		res, err := e.store.BulkGetUsable(e.plainCtx(t, w), ids)
		if err != nil || len(res.Successes) != 1 || len(res.Failed) != 0 {
			t.Errorf("a user with only the %s = %+v, %v, want the volume", name, res, err)
		}
	}

	monitor := actorCtx(rbac.Monitor, entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), entity.NewID[entity.DomainKind](uuid.Must(uuid.NewV7())))
	if res, err := e.store.BulkGetUsable(monitor, ids); err != nil || len(res.Successes) != 1 {
		t.Errorf("a monitor = %+v, %v, want the volume", res, err)
	}

	if _, err := e.store.SoftDelete(e.admin, vol); err != nil {
		t.Fatal(err)
	}
	res, err := e.store.BulkGetUsable(e.plainCtx(t, byProject), ids)
	if err != nil || len(res.Successes) != 0 || len(res.Failed) != 1 {
		t.Errorf("a user reads a deleted volume = %+v, %v, want Failed", res, err)
	}
	for name, ctx := range map[string]context.Context{"superadmin": e.admin, "monitor": monitor} {
		if res, err := e.store.BulkGetUsable(ctx, ids); err != nil || len(res.Successes) != 1 {
			t.Errorf("the %s reads a deleted volume = %+v, %v, want the volume", name, res, err)
		}
	}
}
