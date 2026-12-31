package kernelgroupstore

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/kernelgroup"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/api/session/sessionstoretest"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

type noAudit struct{}

func (noAudit) Record(context.Context, pgx.Tx, audit.Entry) error { return nil }

// env is a store over two sessions of two projects: the user reads the first only.
type env struct {
	pool   *pgxpool.Pool
	store  *Store
	user   context.Context
	admin  context.Context
	mine   entity.KernelGroupID
	theirs entity.KernelGroupID
	vf     uuid.UUID
}

func newEnv(t *testing.T) *env {
	t.Helper()
	pool := dbtest.New(t)
	f := sessionstoretest.NewFixture(t, pool)
	slot := f.Slot("kgtest-" + uuid.Must(uuid.NewV7()).String())
	domain := f.Domain()
	user, group := f.User(domain), f.Group("kernel-groups")
	mine, theirs := f.Project(domain), f.Project(domain)
	e := &env{pool: pool, vf: f.VFolder(mine)}
	var groups [2]uuid.UUID
	for i, project := range []entity.ProjectID{mine, theirs} {
		session := f.Session(sessionstoretest.SessionSpec{Project: project, User: user, Group: group, State: "pending"})
		_, groups[i] = f.Kernel(sessionstoretest.KernelSpec{Session: session, State: "pending"})
		for _, st := range []struct {
			sql  string
			args []any
		}{
			{`INSERT INTO kernel_group_environ (kernel_group_id, key, value) VALUES ($1, 'A', 'a'), ($1, 'B', 'b')`, []any{groups[i]}},
			{`INSERT INTO kernel_group_resource_slots (kernel_group_id, resource_slot_type_id, quantity) VALUES ($1, $2, 1.500000)`, []any{groups[i], slot}},
			{`INSERT INTO kernel_group_vfolder_mounts (kernel_group_id, vfolder_id, subpath, mount_destination, mount_perm) VALUES ($1, $2, '.', '/home/work/a', 'ro'), ($1, $2, '.', '/home/work/b', 'rw')`, []any{groups[i], e.vf}},
		} {
			if _, err := pool.Exec(t.Context(), st.sql, st.args...); err != nil {
				t.Fatalf("%s: %v", st.sql, err)
			}
		}
	}
	e.mine = entity.NewFieldID[entity.KernelGroupKind](groups[0])
	e.theirs = entity.NewFieldID[entity.KernelGroupKind](groups[1])
	f.Grant(user, mine.Runtime(), entity.SessionKind{}.Type(), rbac.PermissionRead)
	s, err := New(Deps{Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: f.Gate(), Audit: noAudit{}, Positions: writepos.New()}})
	if err != nil {
		t.Fatal(err)
	}
	e.store = s
	e.user = sessionstoretest.Actor(user, rbac.User)
	e.admin = sessionstoretest.Actor(user, rbac.Superadmin)
	return e
}

func TestNewBuildsTheSearchSpecs(t *testing.T) {
	if _, err := New(Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(nil, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), rbacstore.Singletons{}), Audit: noAudit{}, Positions: writepos.New()},
	}); err != nil {
		t.Fatal(err)
	}
}

func TestSearchEnvirons(t *testing.T) {
	e := newEnv(t)
	res, err := e.store.SearchEnvirons(e.user, e.mine, kernelgroup.EnvironSearchInput{
		Order: []query.Order[kernelgroup.EnvironOrderField]{{Field: kernelgroup.EnvironOrderKey, Direction: query.Desc}},
	})
	if err != nil || res.Total != 2 || len(res.Items) != 2 || res.Items[0].Key != "B" || res.Items[1].Value != "a" {
		t.Fatalf("SearchEnvirons = %+v, %v; want B then A", res, err)
	}
	eq := "A"
	res, err = e.store.SearchEnvirons(e.user, e.mine, kernelgroup.EnvironSearchInput{Filter: kernelgroup.EnvironFilter{Key: &query.StringFilter{Equals: &eq}}})
	if err != nil || res.Total != 1 || res.Items[0].Key != "A" {
		t.Fatalf("SearchEnvirons key = A: %+v, %v", res, err)
	}
}

func TestSearchResourceSlots(t *testing.T) {
	e := newEnv(t)
	res, err := e.store.SearchResourceSlots(e.user, e.mine, kernelgroup.ResourceSlotSearchInput{})
	if err != nil || res.Total != 1 || res.Items[0].Quantity != "1.5" {
		t.Fatalf("SearchResourceSlots = %+v, %v; want one slot of 1.5", res, err)
	}
	prefix := "kgtest-"
	res, err = e.store.SearchResourceSlots(e.user, e.mine, kernelgroup.ResourceSlotSearchInput{Filter: kernelgroup.ResourceSlotFilter{SlotName: &query.StringFilter{StartsWith: &prefix}}})
	if err != nil || res.Total != 1 {
		t.Fatalf("SearchResourceSlots by slot name prefix = %+v, %v", res, err)
	}
	other := "other-"
	res, err = e.store.SearchResourceSlots(e.user, e.mine, kernelgroup.ResourceSlotSearchInput{Filter: kernelgroup.ResourceSlotFilter{SlotName: &query.StringFilter{StartsWith: &other}}})
	if err != nil || res.Total != 0 {
		t.Fatalf("SearchResourceSlots by another prefix = %+v, %v; want none", res, err)
	}
}

func TestSearchVFolderMounts(t *testing.T) {
	e := newEnv(t)
	res, err := e.store.SearchVFolderMounts(e.user, e.mine, kernelgroup.VFolderMountSearchInput{})
	if err != nil || res.Total != 2 || res.Items[0].MountDestination != "/home/work/a" || res.Items[1].Permission != kernelgroup.PermissionReadWrite {
		t.Fatalf("SearchVFolderMounts = %+v, %v", res, err)
	}
	id := e.vf
	res, err = e.store.SearchVFolderMounts(e.user, e.mine, kernelgroup.VFolderMountSearchInput{Filter: kernelgroup.VFolderMountFilter{VFolderID: &query.UUIDFilter{Equals: &id}}})
	if err != nil || res.Total != 2 {
		t.Fatalf("SearchVFolderMounts by vfolder = %+v, %v", res, err)
	}
}

// The rows are read under the READ of the session: another user's kernel group and a missing
// one fail the same way, and a superadmin reads every group.
func TestSearchIsGatedByTheSession(t *testing.T) {
	e := newEnv(t)
	missing := entity.NewFieldID[entity.KernelGroupKind](uuid.Must(uuid.NewV7()))
	_, theirs := e.store.SearchEnvirons(e.user, e.theirs, kernelgroup.EnvironSearchInput{})
	_, none := e.store.SearchEnvirons(e.user, missing, kernelgroup.EnvironSearchInput{})
	if theirs == nil || none == nil || errors.Is(theirs, errcode.NotFound) != errors.Is(none, errcode.NotFound) {
		t.Fatalf("another user's group = %v, a missing one = %v; want the same kind of failure", theirs, none)
	}
	if res, err := e.store.SearchEnvirons(e.admin, e.theirs, kernelgroup.EnvironSearchInput{}); err != nil || res.Total != 2 {
		t.Fatalf("superadmin read = %+v, %v; want 2", res, err)
	}
}

func TestOrderIndexes(t *testing.T) {
	e := newEnv(t)
	spec, orders := EnvironSpecOf(e.store)
	searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
	slotSpec, slotOrders := SlotSpecOf(e.store)
	searchtest.CheckOrderIndexes(t, e.pool, slotSpec, slotOrders)
	mountSpec, mountOrders := MountSpecOf(e.store)
	searchtest.CheckOrderIndexes(t, e.pool, mountSpec, mountOrders)
}
