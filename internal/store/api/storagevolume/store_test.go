package storagevolumestore_test

import (
	"context"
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
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	storagevolumestore "github.com/lablup/backend.ai/internal/store/api/storagevolume"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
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
		Pools:     db.NewPools(pool, nil, nil, ""),
		Gate:      rbacstore.NewGate(rbacstore.NewReader(), singletons),
		Audit:     dropAudit{},
		History:   history.New(),
		Positions: writepos.New(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return env{store: store, pool: pool, admin: userCtx(rbac.Superadmin), user: userCtx(rbac.User)}
}

// withoutForeignKeys runs the statements with the foreign keys off: the fixtures of the
// tables other entities own need no rows of their parents.
func (e env) withoutForeignKeys(t *testing.T, stmts ...string) {
	t.Helper()
	conn, err := e.pool.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err := conn.Exec(t.Context(), `SET session_replication_role = replica`); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := conn.Exec(t.Context(), `RESET session_replication_role`); err != nil {
			t.Error(err)
		}
	}()
	for _, s := range stmts {
		if _, err := conn.Exec(t.Context(), s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
}

func (e env) volume(t *testing.T, name string, group *uuid.UUID) entity.StorageVolumeID {
	t.Helper()
	var id uuid.UUID
	if err := e.pool.QueryRow(t.Context(),
		`INSERT INTO storage_volumes (name, storage_group_id) VALUES ($1, $2) RETURNING id`, name, group).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.StorageVolumeKind](id)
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
	userID, domainID := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	group, other, policy := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	inGroup := e.volume(t, "in-group", &group)
	e.volume(t, "other-group", &other)
	e.volume(t, "no-group", nil)
	e.withoutForeignKeys(t,
		`INSERT INTO storage_policies (id, name, permissions) VALUES ('`+policy.String()+`', 'p', '{create-vfolder,mount-in-session}')`,
		`INSERT INTO user_storage_group_assignments (user_id, storage_group_id, storage_policy_id) VALUES ('`+userID.String()+`', '`+group.String()+`', '`+policy.String()+`')`,
	)
	ctx := actorCtx(rbac.Superadmin, entity.NewID[entity.UserKind](userID), entity.NewID[entity.DomainKind](domainID))
	list, err := e.store.MyPermissions(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("MyPermissions() = %+v, %v", list, err)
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
