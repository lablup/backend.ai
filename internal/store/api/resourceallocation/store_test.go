package resourceallocationstore

import (
	"context"
	"errors"
	"math/big"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/resourceallocation"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/api/session/sessionstoretest"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

type noAudit struct{}

func (noAudit) Record(context.Context, pgx.Tx, audit.Entry) error { return nil }

// env is a store over two sessions of two users, projects and resource groups: the first user
// reads the first only. Each session has one kernel with an allocation of two slots; the cpu
// slot of the first is used and the one of the second is freed. The rows are real rows with
// their nodes in the permission graph.
type env struct {
	pool      *pgxpool.Pool
	f         *sessionstoretest.Fixture
	store     *Store
	user      context.Context
	admin     context.Context
	domain    entity.DomainID
	userID    entity.UserID
	otherUser entity.UserID
	project   entity.ProjectID
	other     entity.ProjectID
	mine      entity.SessionID
	theirs    entity.SessionID
	kernel    entity.KernelID
	groupA    uuid.UUID
	groupB    uuid.UUID
	cpuName   string
	memName   string
}

func newEnv(t *testing.T) *env {
	t.Helper()
	pool := dbtest.New(t)
	f := sessionstoretest.NewFixture(t, pool)
	e := &env{pool: pool, f: f, cpuName: "cpu", memName: "mem"}
	e.domain = f.Domain()
	e.userID, e.otherUser = f.User(e.domain), f.User(e.domain)
	e.project, e.other = f.Project(e.domain), f.Project(e.domain)
	groupA, groupB := f.Group("allocations-a"), f.Group("allocations-b")
	e.groupA, e.groupB = groupA.UUID(), groupB.UUID()
	for _, g := range []entity.ResourceGroupID{groupA, groupB} {
		f.Relate(e.domain.Runtime(), g)
		f.Relate(e.project.Runtime(), g)
	}
	f.Member(e.userID, e.project)
	var kernels [2]uuid.UUID
	for i, s := range []sessionstoretest.SessionSpec{
		{Project: e.project, User: e.userID, Group: groupA},
		{Project: e.other, User: e.otherUser, Group: groupB},
	} {
		session := f.Session(s)
		kernels[i], _ = f.Kernel(sessionstoretest.KernelSpec{Session: session})
		for _, st := range []struct {
			sql  string
			args []any
		}{
			{`INSERT INTO resource_allocations (kernel_id, resource_slot_type_id, requested, prereserved, reserved, used, freed_at)
			  VALUES ($1, $2, $3, 0, $3, $4, CASE WHEN $5 THEN now() END)`, []any{kernels[i], f.Slots["cpu"], 2 + i, 1 + i, i == 1}},
			{`INSERT INTO resource_allocations (kernel_id, resource_slot_type_id, requested, prereserved, reserved)
			  VALUES ($1, $2, 1073741824, 0, 1073741824)`, []any{kernels[i], f.Slots["mem"]}},
		} {
			if _, err := pool.Exec(t.Context(), st.sql, st.args...); err != nil {
				t.Fatalf("%s: %v", st.sql, err)
			}
		}
		if i == 0 {
			e.mine = session
		} else {
			e.theirs = session
		}
	}
	e.kernel = entity.NewFieldID[entity.KernelKind](kernels[0])
	f.Grant(e.userID, e.project.Runtime(), entity.SessionKind{}.Type(), rbac.PermissionRead)
	f.Grant(e.userID, e.domain.Runtime(), entity.ProjectKind{}.Type(), rbac.PermissionRead)
	s, err := New(Deps{Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: f.Gate(), Audit: noAudit{}, Positions: writepos.New()}})
	if err != nil {
		t.Fatal(err)
	}
	e.store = s
	e.user = sessionstoretest.Actor(e.userID, rbac.User)
	e.admin = sessionstoretest.Actor(e.userID, rbac.Superadmin)
	return e
}

func TestNewBuildsTheSearchSpecs(t *testing.T) {
	if _, err := New(Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(nil, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), rbacstore.Singletons{}), Audit: noAudit{}, Positions: writepos.New()},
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
	var freedAt time.Time
	if err := e.pool.QueryRow(t.Context(), `SELECT freed_at FROM resource_allocations WHERE freed_at IS NOT NULL`).Scan(&freedAt); err != nil {
		t.Fatal(err)
	}
	if got := res.Items[0].FreedAt; got == nil || !got.Equal(freedAt) || res.Items[1].FreedAt != nil {
		t.Fatalf("Search freedAt = %v, %v; want %v of the freed row and none of the row in use", got, res.Items[1].FreedAt, freedAt)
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

// The allocations of a session are the ones of its current kernels, the same ids as
// SearchOfKernel answers for the current kernel, and a kernel of an earlier run has none of them
// in the list.
func TestSearchOfSession(t *testing.T) {
	e := newEnv(t)
	earlier, _ := e.f.Kernel(sessionstoretest.KernelSpec{Session: e.mine, Earlier: true})
	e.f.Allocate(earlier, "cpu", 7)
	in := resourceallocation.SearchInput{Order: []query.Order[resourceallocation.OrderField]{{Field: resourceallocation.OrderCreatedAt, Direction: query.Asc}}}
	got, err := e.store.SearchOfSession(e.user, e.mine, in)
	if err != nil || got.Total != 2 {
		t.Fatalf("SearchOfSession = %+v, %v; want the 2 allocations of the current kernel", got, err)
	}
	kernel, err := e.store.SearchOfKernel(e.user, e.kernel, in)
	if err != nil || len(kernel.Items) != len(got.Items) {
		t.Fatalf("SearchOfKernel = %+v, %v; want the rows of SearchOfSession", kernel, err)
	}
	for i := range got.Items {
		if got.Items[i].ID != kernel.Items[i].ID {
			t.Errorf("row %d of the session is %v, of the kernel %v", i, got.Items[i].ID, kernel.Items[i].ID)
		}
	}
	if _, err := e.store.SearchOfSession(e.user, e.theirs, in); err == nil {
		t.Fatal("SearchOfSession of a session the user may not read passed")
	}
	if _, err := e.store.SearchOfSession(e.admin, e.theirs, in); err != nil {
		t.Fatalf("SearchOfSession by a superadmin = %v", err)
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
	// numeric(24,6) comes back with its scale ("5.000000"): compare the number, not the text.
	sum := res.Total.Decimals[resourceallocation.MeasureRequested].Sum
	if sum == nil {
		t.Fatal("Aggregate requested sum is NULL, want 5")
	}
	got, ok := new(big.Rat).SetString(string(*sum))
	if !ok || got.Cmp(big.NewRat(5, 1)) != 0 {
		t.Fatalf("Aggregate requested sum = %q, want 5", string(*sum))
	}
}

// replicaSpec is a replica of a deployment of its own, with an allocation of the cpu slot. A
// replica without runtime is one that runs as a session.
type replicaSpec struct {
	project entity.ProjectID
	user    entity.UserID
	group   uuid.UUID
	runtime *string
	cpu     int
}

func (e *env) replica(t *testing.T, r replicaSpec) {
	t.Helper()
	replica, dep := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	err := pgx.BeginFunc(t.Context(), e.pool, func(tx pgx.Tx) error {
		// The rows name a group and a revision that are not rows of the database.
		if _, err := tx.Exec(t.Context(), `SET LOCAL session_replication_role = replica`); err != nil {
			return err
		}
		if _, err := tx.Exec(t.Context(), `INSERT INTO deployments (id, name, project_id, domain_id, resource_group_id, owner_id, creator_id, state, desired_state, replica_count, state_changed_at, updated_at)
			VALUES ($1::uuid, $1::uuid::text, $2, $3, $4, $5, $5, 'ready', 'ready', 1, now(), now())`, dep, r.project.UUID(), e.domain.UUID(), r.group, r.user.UUID()); err != nil {
			return err
		}
		if _, err := tx.Exec(t.Context(), `INSERT INTO replicas (id, deployment_id, replica_group_id, revision_id, state, state_changed_at, traffic, runtime_id)
			VALUES ($1, $2, uuid_generate_v7(), uuid_generate_v7(), 'running', now(), 'active', $3)`, replica, dep, r.runtime); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), `INSERT INTO resource_allocations (replica_id, resource_slot_type_id, requested) VALUES ($1, $2, $3)`, replica, e.f.Slots["cpu"], r.cpu)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// requested is the requested cpu of a scoped aggregate under the filter.
func (e *env) requested(t *testing.T, scope resourceallocation.AggregateScope, filter resourceallocation.Filter) *big.Rat {
	t.Helper()
	filter.SlotName = &query.StringFilter{Equals: &e.cpuName}
	res, err := e.store.ScopedAggregates(e.admin, resourceallocation.ScopedAggregateInput{
		Scopes: []resourceallocation.AggregateScope{scope}, AggregateInput: resourceallocation.AggregateInput{Filter: filter},
	})
	if err != nil || len(res) != 1 || res[0].Err != nil {
		t.Fatalf("ScopedAggregates = %+v, %v", res, err)
	}
	got := new(big.Rat)
	if sum := res[0].Result.Total.Decimals[resourceallocation.MeasureRequested].Sum; sum != nil {
		got.SetString(string(*sum))
	}
	return got
}

// The sum of a user, a project and a domain has the replicas without a session of its
// deployments.
func TestScopedAggregatesSumTheReplicasOfTheScope(t *testing.T) {
	e := newEnv(t)
	pod := "pod"
	e.replica(t, replicaSpec{project: e.project, user: e.userID, group: e.groupA, runtime: &pod, cpu: 100})
	e.replica(t, replicaSpec{project: e.other, user: e.otherUser, group: e.groupB, runtime: &pod, cpu: 1000})
	e.replica(t, replicaSpec{project: e.project, user: e.userID, group: e.groupA, cpu: 10000})
	user, project, other, domain := e.userID, e.project, e.other, e.domain
	for name, tc := range map[string]struct {
		scope resourceallocation.AggregateScope
		want  int64
	}{
		"user":          {resourceallocation.AggregateScope{User: &user}, 102},
		"project":       {resourceallocation.AggregateScope{Project: &project}, 102},
		"other project": {resourceallocation.AggregateScope{Project: &other}, 1003},
		"domain":        {resourceallocation.AggregateScope{Domain: &domain}, 1105},
	} {
		if got := e.requested(t, tc.scope, resourceallocation.Filter{}); got.Cmp(big.NewRat(tc.want, 1)) != 0 {
			t.Errorf("%s: requested = %s, want %d", name, got, tc.want)
		}
	}
}

// The usage of a project is the sum of its sessions and its replicas, and a filter on the
// resource group or on the kernel treats the row of a replica as the others.
func TestAggregatesCountTheReplicas(t *testing.T) {
	e := newEnv(t)
	pod := "pod"
	e.replica(t, replicaSpec{project: e.project, user: e.userID, group: e.groupA, runtime: &pod, cpu: 100})
	project := e.project
	group, kernel := e.groupA, e.kernel.UUID()
	for name, tc := range map[string]struct {
		filter resourceallocation.Filter
		want   int64
	}{
		"all":               {resourceallocation.Filter{}, 102},
		"in the group":      {resourceallocation.Filter{ResourceGroupID: &query.UUIDFilter{Equals: &group}}, 102},
		"not in the group":  {resourceallocation.Filter{ResourceGroupID: &query.UUIDFilter{NotEquals: &group}}, 0},
		"of the kernel":     {resourceallocation.Filter{KernelID: &query.UUIDFilter{Equals: &kernel}}, 2},
		"not of the kernel": {resourceallocation.Filter{KernelID: &query.UUIDFilter{NotEquals: &kernel}}, 100},
	} {
		if got := e.requested(t, resourceallocation.AggregateScope{Project: &project}, tc.filter); got.Cmp(big.NewRat(tc.want, 1)) != 0 {
			t.Errorf("%s: requested = %s, want %d", name, got, tc.want)
		}
	}
}

// The allocations of a replica are in no search.
func TestTheAllocationsOfAReplicaAreNotSearched(t *testing.T) {
	e := newEnv(t)
	replica := uuid.Must(uuid.NewV7())
	err := pgx.BeginFunc(t.Context(), e.pool, func(tx pgx.Tx) error {
		// The replica names a deployment, a group and a revision that are not rows of the database.
		if _, err := tx.Exec(t.Context(), `SET LOCAL session_replication_role = replica`); err != nil {
			return err
		}
		if _, err := tx.Exec(t.Context(), `INSERT INTO replicas (id, deployment_id, replica_group_id, revision_id, state, state_changed_at, traffic, runtime_id, agent_id, reason, started_at)
			VALUES ($1, uuid_generate_v7(), uuid_generate_v7(), uuid_generate_v7(), 'running', now(), 'active', 'pod', uuid_generate_v7(), 'r', now())`, replica); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), `INSERT INTO resource_allocations (replica_id, resource_slot_type_id, requested) VALUES ($1, $2, 100)`, replica, e.f.Slots["cpu"])
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	res, err := e.store.Search(e.admin, resourceallocation.SearchInput{})
	if err != nil || res.Total != 4 || len(res.Items) != 4 {
		t.Fatalf("Search = %+v, %v; want the 4 rows of the kernels", res, err)
	}
	group := e.groupA
	res, err = e.store.Search(e.admin, resourceallocation.SearchInput{Filter: resourceallocation.Filter{
		Not: []resourceallocation.Filter{{ResourceGroupID: &query.UUIDFilter{Equals: &group}}},
	}})
	if err != nil || res.Total != 2 {
		t.Fatalf("Search outside a resource group = %+v, %v; want the 2 rows of the second kernel", res, err)
	}
	agg, err := e.store.Aggregate(e.admin, resourceallocation.AggregateInput{})
	if err != nil || agg.Total.Count != 5 {
		t.Fatalf("Aggregate = %+v, %v; want the 4 rows of the kernels and the row of the replica", agg, err)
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
	pool := dbtest.ReadOnly(t)
	store, err := New(Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), rbacstore.Singletons{}), Audit: noAudit{}, Positions: writepos.New()},
	})
	if err != nil {
		t.Fatal(err)
	}
	spec, orders := SpecOf(store)
	searchtest.CheckOrderIndexes(t, pool, spec, orders)
}

// The aggregate of a user, a project and a domain counts the rows of the kernels of their
// sessions, and a filter on the resource group narrows them.
func TestScopedAggregatesOfAUserProjectAndDomain(t *testing.T) {
	e := newEnv(t)
	user, other, project, domain := e.userID, e.otherUser, e.project, e.domain
	groupB := e.groupB
	for name, tc := range map[string]struct {
		scope  resourceallocation.AggregateScope
		filter resourceallocation.Filter
		want   int
	}{
		"user":                  {resourceallocation.AggregateScope{User: &user}, resourceallocation.Filter{}, 2},
		"other user":            {resourceallocation.AggregateScope{User: &other}, resourceallocation.Filter{}, 2},
		"project":               {resourceallocation.AggregateScope{Project: &project}, resourceallocation.Filter{}, 2},
		"domain":                {resourceallocation.AggregateScope{Domain: &domain}, resourceallocation.Filter{}, 4},
		"domain in group B":     {resourceallocation.AggregateScope{Domain: &domain}, resourceallocation.Filter{ResourceGroupID: &query.UUIDFilter{Equals: &groupB}}, 2},
		"project in group B":    {resourceallocation.AggregateScope{Project: &project}, resourceallocation.Filter{ResourceGroupID: &query.UUIDFilter{Equals: &groupB}}, 0},
		"domain not in group B": {resourceallocation.AggregateScope{Domain: &domain}, resourceallocation.Filter{ResourceGroupID: &query.UUIDFilter{NotEquals: &groupB}}, 2},
	} {
		res, err := e.store.ScopedAggregates(e.admin, resourceallocation.ScopedAggregateInput{
			Scopes: []resourceallocation.AggregateScope{tc.scope}, AggregateInput: resourceallocation.AggregateInput{Filter: tc.filter},
		})
		if err != nil || len(res) != 1 || res[0].Err != nil || res[0].Result.Total.Count != tc.want {
			t.Errorf("%s: ScopedAggregates = %+v, %v; want %d rows", name, res, err, tc.want)
		}
	}
}

// A user reads the aggregate of the project it holds the READ of the sessions in, and not the
// aggregate of the domain, which it holds no role in.
func TestScopedAggregatesAreGatedByTheScope(t *testing.T) {
	e := newEnv(t)
	project, domain := e.project, e.domain
	res, err := e.store.ScopedAggregates(e.user, resourceallocation.ScopedAggregateInput{
		Scopes: []resourceallocation.AggregateScope{{Project: &project}, {Domain: &domain}},
	})
	if err != nil || len(res) != 2 {
		t.Fatalf("ScopedAggregates = %+v, %v", res, err)
	}
	if res[0].Err != nil || res[0].Result.Total.Count != 2 {
		t.Errorf("the project = %+v, want 2 rows", res[0])
	}
	if !errors.Is(res[1].Err, errcode.Forbidden) {
		t.Errorf("the domain = %+v, want forbidden", res[1])
	}
}

// A slot name filter that selects more slot types than a page reads is refused, not cut.
func TestASlotNameFilterIsNotCut(t *testing.T) {
	e := newEnv(t)
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO resource_slot_types (slot_name, slot_type) SELECT 'bulk-' || g, 'count' FROM generate_series(1, $1::int) g`, search.DefaultMaxLimit+1); err != nil {
		t.Fatal(err)
	}
	prefix := "bulk-"
	if _, err := e.store.Search(e.admin, resourceallocation.SearchInput{Filter: resourceallocation.Filter{SlotName: &query.StringFilter{StartsWith: &prefix}}}); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("Search by a slot name prefix of too many slot types = %v, want invalid input", err)
	}
	name := "cpu"
	if _, err := e.store.Search(e.admin, resourceallocation.SearchInput{Filter: resourceallocation.Filter{SlotName: &query.StringFilter{Equals: &name}}}); err != nil {
		t.Fatalf("Search by one slot name: %v", err)
	}
}
