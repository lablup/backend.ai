package resourceallocationstore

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
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/resourceallocation"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

type noAudit struct{}

func (noAudit) Record(context.Context, pgx.Tx, audit.Entry) error { return nil }

// ownedGrants gives the bits it names on the entities.
type ownedGrants struct {
	owned map[entity.RuntimeID]rbac.Permission
}

func (g ownedGrants) Owned(_ context.Context, _ pgx.Tx, _ requestctx.ActorUser, ids []entity.RuntimeID) (map[entity.RuntimeID]rbac.Permission, error) {
	out := make(map[entity.RuntimeID]rbac.Permission, len(ids))
	for _, id := range ids {
		out[id] = g.owned[id]
	}
	return out, nil
}

func (ownedGrants) Governed(_ context.Context, _ pgx.Tx, _ requestctx.ActorUser, q rbacstore.ScopeQuery) (map[entity.RuntimeID]rbac.Permission, error) {
	return make(map[entity.RuntimeID]rbac.Permission, len(q.Scopes)), nil
}

// env is a store over two sessions in two resource groups: the user reads the first only.
// Each session has one kernel with an allocation of two slots; the cpu slot of the first is
// used and the one of the second is freed.
type env struct {
	pool    *pgxpool.Pool
	store   *Store
	user    context.Context
	admin   context.Context
	mine    entity.SessionID
	theirs  entity.SessionID
	kernel  entity.KernelID
	groupA  uuid.UUID
	cpuName string
	memName string
}

func newEnv(t *testing.T) *env {
	t.Helper()
	pool := dbtest.New(t)
	e := &env{pool: pool, groupA: uuid.Must(uuid.NewV7())}
	suffix := uuid.Must(uuid.NewV7()).String()
	e.cpuName, e.memName = "ratest-cpu-"+suffix, "ratest-mem-"+suffix
	sessions := [2]uuid.UUID{uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())}
	groups := [2]uuid.UUID{e.groupA, uuid.Must(uuid.NewV7())}
	kernels := [2]uuid.UUID{uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())}
	err := pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), `SET LOCAL session_replication_role = replica`); err != nil {
			return err
		}
		var cpu, mem uuid.UUID
		if err := tx.QueryRow(t.Context(), `INSERT INTO resource_slot_types (slot_name, slot_type) VALUES ($1, 'count') RETURNING id`, e.cpuName).Scan(&cpu); err != nil {
			return err
		}
		if err := tx.QueryRow(t.Context(), `INSERT INTO resource_slot_types (slot_name, slot_type) VALUES ($1, 'bytes') RETURNING id`, e.memName).Scan(&mem); err != nil {
			return err
		}
		for i := range sessions {
			group := uuid.Must(uuid.NewV7())
			for _, st := range []struct {
				sql  string
				args []any
			}{
				{`INSERT INTO sessions (id, name, session_type, tier, cluster_size, resource_group_id, project_id, state, agent_selection_policy, handler_options, desired_state, state_changed_at, updated_at)
				  VALUES ($1, gen_random_uuid()::text, 'interactive', 0, 1, $2, $3, 'running', 'strict', '{}', 'running', now(), now())`, []any{sessions[i], groups[i], uuid.Must(uuid.NewV7())}},
				{`INSERT INTO kernel_groups (id, session_id, role, replica_count) VALUES ($1, $2, 'main', 1)`, []any{group, sessions[i]}},
				{`INSERT INTO kernels (id, session_id, kernel_group_id, cluster_idx, local_rank, cluster_hostname, state, is_current, state_changed_at, updated_at)
				  VALUES ($1, $2, $3, 1, 0, 'main1', 'running', true, now(), now())`, []any{kernels[i], sessions[i], group}},
				{`INSERT INTO resource_allocations (kernel_id, resource_slot_type_id, requested, prereserved, reserved, used, freed_at)
				  VALUES ($1, $2, $3, 0, $3, $4, CASE WHEN $5 THEN now() END)`, []any{kernels[i], cpu, 2 + i, 1 + i, i == 1}},
				{`INSERT INTO resource_allocations (kernel_id, resource_slot_type_id, requested, prereserved, reserved)
				  VALUES ($1, $2, 1073741824, 0, 1073741824)`, []any{kernels[i], mem}},
			} {
				if _, err := tx.Exec(t.Context(), st.sql, st.args...); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	e.mine = entity.NewID[entity.SessionKind](sessions[0])
	e.theirs = entity.NewID[entity.SessionKind](sessions[1])
	e.kernel = entity.NewFieldID[entity.KernelKind](kernels[0])
	global := entity.RuntimeID{Type: rbacstore.GlobalType, UUID: uuid.Must(uuid.NewV7())}
	grants := ownedGrants{owned: map[entity.RuntimeID]rbac.Permission{e.mine.Runtime(): rbac.PermissionRead}}
	s, err := New(Deps{
		Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(grants, rbacstore.Singletons{Global: global}),
		Audit: noAudit{}, Positions: writepos.New(),
	})
	if err != nil {
		t.Fatal(err)
	}
	e.store = s
	ctx := requestctx.WithClientIP(requestctx.WithRequestID(t.Context(), "request-1"), netip.MustParseAddr("192.0.2.7"))
	user := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), Role: rbac.User}
	admin := requestctx.ActorUser{ID: user.ID, Role: rbac.Superadmin}
	e.user = requestctx.WithActor(ctx, requestctx.UserActor(user, user))
	e.admin = requestctx.WithActor(ctx, requestctx.UserActor(admin, admin))
	return e
}

func TestNewBuildsTheSearchSpecs(t *testing.T) {
	if _, err := New(Deps{
		Pools: db.NewPools(nil, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), rbacstore.Singletons{}),
		Audit: noAudit{}, Positions: writepos.New(),
	}); err != nil {
		t.Fatal(err)
	}
}

func TestSearchFiltersAndOrders(t *testing.T) {
	e := newEnv(t)
	name := e.cpuName
	res, err := e.store.Search(e.admin, resourceallocation.SearchInput{
		Filter: resourceallocation.Filter{SlotName: &query.StringFilter{Equals: &name}},
		Order:  []query.Order[resourceallocation.OrderField]{{Field: resourceallocation.OrderRequested, Direction: query.Desc}},
	})
	if err != nil || res.Total != 2 || res.Items[0].Requested != "3" || res.Items[1].Requested != "2" {
		t.Fatalf("Search by slot name = %+v, %v; want the cpu rows, requested 3 then 2", res, err)
	}
	if res.Items[0].Used == nil || *res.Items[0].Used != "2" {
		t.Fatalf("Search used = %v, want 2", res.Items[0].Used)
	}
	group := e.groupA
	res, err = e.store.Search(e.admin, resourceallocation.SearchInput{
		Filter: resourceallocation.Filter{ResourceGroupID: &query.UUIDFilter{Equals: &group}, SlotName: &query.StringFilter{Equals: &name}},
	})
	if err != nil || res.Total != 1 || res.Items[0].KernelID != e.kernel {
		t.Fatalf("Search by resource group = %+v, %v; want the row of the first kernel", res, err)
	}
	mem := e.memName
	res, err = e.store.Search(e.admin, resourceallocation.SearchInput{Filter: resourceallocation.Filter{
		Or:  []resourceallocation.Filter{{SlotName: &query.StringFilter{Equals: &name}}, {SlotName: &query.StringFilter{Equals: &mem}}},
		Not: []resourceallocation.Filter{{ResourceGroupID: &query.UUIDFilter{Equals: &group}}},
	}})
	if err != nil || res.Total != 2 {
		t.Fatalf("Search with or and not = %+v, %v; want the 2 rows of the second session", res, err)
	}
}

// A user without the global READ cannot search every row, and the scoped search reads the
// sessions it may read.
func TestSearchIsGated(t *testing.T) {
	e := newEnv(t)
	if _, err := e.store.Search(e.user, resourceallocation.SearchInput{}); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("Search as a user = %v, want forbidden", err)
	}
	res, err := e.store.ScopedSearch(e.user, resourceallocation.ScopedSearchInput{Sessions: []entity.SessionID{e.mine}})
	if err != nil || res.Total != 2 {
		t.Fatalf("ScopedSearch of the session the user reads = %+v, %v; want 2", res, err)
	}
	if _, err := e.store.ScopedSearch(e.user, resourceallocation.ScopedSearchInput{Sessions: []entity.SessionID{e.mine, e.theirs}}); err == nil {
		t.Fatal("ScopedSearch with a session the user may not read passed")
	}
	if res, err := e.store.ScopedSearch(e.admin, resourceallocation.ScopedSearchInput{Sessions: []entity.SessionID{e.theirs}}); err != nil || res.Total != 2 {
		t.Fatalf("ScopedSearch as a superadmin = %+v, %v; want 2", res, err)
	}
	if _, err := e.store.ScopedSearch(e.user, resourceallocation.ScopedSearchInput{}); err == nil {
		t.Fatal("ScopedSearch with no session passed")
	}
}

func TestSearchOfKernel(t *testing.T) {
	e := newEnv(t)
	res, err := e.store.SearchOfKernel(e.user, e.kernel, resourceallocation.SearchInput{})
	if err != nil || res.Total != 2 {
		t.Fatalf("SearchOfKernel = %+v, %v; want 2", res, err)
	}
	missing := entity.NewFieldID[entity.KernelKind](uuid.Must(uuid.NewV7()))
	if _, err := e.store.SearchOfKernel(e.user, missing, resourceallocation.SearchInput{}); err == nil {
		t.Fatal("SearchOfKernel of a missing kernel passed")
	}
}

func TestAggregateByTheSlotName(t *testing.T) {
	e := newEnv(t)
	slot := resourceallocation.GroupSlotName
	res, err := e.store.Aggregate(e.admin, resourceallocation.AggregateInput{
		Filter:  resourceallocation.Filter{SlotName: &query.StringFilter{Equals: &e.cpuName}},
		GroupBy: []query.Group[resourceallocation.GroupField]{{Field: slot}},
	})
	if err != nil || res.Total.Count != 2 || len(res.Groups) != 1 || res.Groups[0].Keys[0].Text == nil || *res.Groups[0].Keys[0].Text != e.cpuName {
		t.Fatalf("Aggregate = %+v, %v; want one group named after the cpu slot", res, err)
	}
	if sum := res.Total.Decimals[resourceallocation.MeasureRequested].Sum; sum == nil || *sum != "5" {
		t.Fatalf("Aggregate requested sum = %v, want 5", sum)
	}
}

// A scope the user may not read has the reason in its entry, and the other is answered.
func TestScopedAggregatesAnswerEachScope(t *testing.T) {
	e := newEnv(t)
	mine, theirs := e.mine, e.theirs
	res, err := e.store.ScopedAggregates(e.user, resourceallocation.ScopedAggregateInput{
		Scopes: []resourceallocation.AggregateScope{{Session: &mine}, {Session: &theirs}},
	})
	if err != nil || len(res) != 2 {
		t.Fatalf("ScopedAggregates = %+v, %v", res, err)
	}
	if res[0].Err != nil || res[0].Result.Total.Count != 2 {
		t.Fatalf("the session the user reads = %+v, want 2 rows and no error", res[0])
	}
	if res[1].Err == nil {
		t.Fatal("the session the user may not read has no error")
	}
	if _, err := e.store.ScopedAggregates(e.user, resourceallocation.ScopedAggregateInput{}); err == nil {
		t.Fatal("ScopedAggregates with no scope passed")
	}
}

func TestOrderIndexes(t *testing.T) {
	e := newEnv(t)
	spec, orders := SpecOf(e.store)
	searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
}
