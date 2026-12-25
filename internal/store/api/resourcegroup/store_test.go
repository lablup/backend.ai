package resourcegroupstore_test

import (
	"context"
	"errors"
	"maps"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	resourcegroupstore "github.com/lablup/backend.ai/internal/store/api/resourcegroup"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/groupcluster"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
)

// recorder keeps the audit entries in memory.
type recorder struct {
	mu      sync.Mutex
	results []audit.Result
}

func (r *recorder) Record(_ context.Context, _ pgx.Tx, e audit.Entry) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.results = append(r.results, e.Result)
	return nil
}

// last returns the result of the last entry, or false when there is none.
func (r *recorder) last() (audit.Result, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.results) == 0 {
		return 0, false
	}
	return r.results[len(r.results)-1], true
}

type env struct {
	pool    *pgxpool.Pool
	store   *resourcegroupstore.Store
	admin   context.Context
	user    context.Context
	profile entity.SchedulingProfileID
	audits  *recorder
}

func userCtx(role rbac.SystemRole) context.Context {
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	u := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), Role: role}
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

// storeParts are the parts of a store a test chooses.
type storeParts struct {
	singletons rbacstore.Singletons
	audit      audit.Recorder
	wakeup     standard.Waker
}

// buildStore builds the store on the pool; a nil pool is a store that only declares.
func buildStore(t *testing.T, pool *pgxpool.Pool, p storeParts) *resourcegroupstore.Store {
	t.Helper()
	store, err := resourcegroupstore.New(resourcegroupstore.Deps{
		Pools:     db.NewPools(pool, nil, nil, ""),
		Gate:      rbacstore.NewGate(rbacstore.NewReader(), p.singletons),
		Audit:     p.audit,
		Graph:     graph.New(),
		History:   history.New(),
		Positions: writepos.New(),
		Wakeup:    p.wakeup,
	})
	if err != nil {
		t.Fatal(err)
	}
	return store
}

// declaringStore is a store with no database, for the Specs and the filter declarations.
func declaringStore(t *testing.T, pool *pgxpool.Pool) *resourcegroupstore.Store {
	t.Helper()
	return buildStore(t, pool, storeParts{audit: &recorder{}, wakeup: dropWake{}})
}

type dropWake struct{}

func (dropWake) Notify(entity.Type) {}

func newEnv(t *testing.T) *env {
	t.Helper()
	pool := dbtest.New(t)
	ctx := t.Context()
	singletons, err := rbacstore.LoadSingletons(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	rec := &recorder{}
	wake, err := wakeup.New(pool, wakeup.Options{})
	if err != nil {
		t.Fatal(err)
	}
	store := buildStore(t, pool, storeParts{singletons: singletons, audit: rec, wakeup: wake})
	e := &env{pool: pool, store: store, admin: userCtx(rbac.Superadmin), user: userCtx(rbac.User), audits: rec}
	var profile uuid.UUID
	err = pool.QueryRow(ctx, `SELECT id FROM scheduling_profiles WHERE is_default`).Scan(&profile)
	if errors.Is(err, pgx.ErrNoRows) {
		err = pool.QueryRow(ctx, `INSERT INTO scheduling_profiles (name, is_default, scheduler, handler_options)
			VALUES ('test-default', true, 'fifo', '{}') RETURNING id`).Scan(&profile)
	}
	if err != nil {
		t.Fatal(err)
	}
	e.profile = entity.NewID[entity.SchedulingProfileKind](profile)
	return e
}

func (e *env) create(t *testing.T, name string) resourcegroup.ResourceGroup {
	t.Helper()
	rg, err := e.store.Create(e.admin, resourcegroup.CreateInput{Name: name})
	if err != nil {
		t.Fatalf("create %s: %v", name, err)
	}
	return rg
}

func TestCreateTakesTheDefaultsAndTheDefaultSchedulingProfile(t *testing.T) {
	e := newEnv(t)
	rg := e.create(t, "gpu")
	if rg.SchedulingProfileID != e.profile || !rg.IsActive || !rg.IsPublic || rg.IsDefault || rg.UseHostNetwork ||
		rg.SessionProfileID != nil || len(rg.AllowedSessionTypes) != 3 {
		t.Errorf("resource group = %+v", rg)
	}
	got, err := e.store.Get(e.admin, rg.ID)
	if err != nil || got.Name != "gpu" {
		t.Errorf("get = %+v, %v", got, err)
	}
}

func TestCreateErrors(t *testing.T) {
	e := newEnv(t)
	e.create(t, "taken")
	if _, err := e.store.Create(e.admin, resourcegroup.CreateInput{Name: "taken"}); !errors.Is(err, errcode.Conflict) {
		t.Errorf("a name in use: %v, want a conflict", err)
	}
	yes := true
	if _, err := e.store.Create(e.admin, resourcegroup.CreateInput{Name: "first", IsDefault: &yes}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Create(e.admin, resourcegroup.CreateInput{Name: "second", IsDefault: &yes}); !errors.Is(err, errcode.Conflict) {
		t.Errorf("a second default: %v, want a conflict", err)
	}
	if _, err := e.store.Create(e.user, resourcegroup.CreateInput{Name: "denied"}); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("a user: %v, want forbidden", err)
	}
}

func TestUpdateChangesTheFieldsSent(t *testing.T) {
	e := newEnv(t)
	rg, err := e.store.Create(e.admin, resourcegroup.CreateInput{Name: "edit", Description: new("old")})
	if err != nil {
		t.Fatal(err)
	}
	off := false
	got, err := e.store.Update(e.admin, rg.ID, resourcegroup.UpdateInput{IsActive: &off, Description: patch.Null[string]()})
	if err != nil {
		t.Fatal(err)
	}
	if got.IsActive || got.Description != nil || got.Name != "edit" || !got.UpdatedAt.After(rg.UpdatedAt) {
		t.Errorf("updated = %+v", got)
	}
	if _, err := e.store.Update(e.admin, entity.NewID[entity.ResourceGroupKind](uuid.Must(uuid.NewV7())), resourcegroup.UpdateInput{IsActive: &off}); !errors.Is(err, errcode.NotFound) {
		t.Errorf("a missing resource group: %v, want not found", err)
	}
}

func TestNetworkDriverIsSetChangedAndCleared(t *testing.T) {
	e := newEnv(t)
	rg, err := e.store.Create(e.admin, resourcegroup.CreateInput{Name: "net", NetworkDriver: new("kubernetes")})
	if err != nil {
		t.Fatal(err)
	}
	if rg.NetworkDriver == nil || *rg.NetworkDriver != "kubernetes" {
		t.Fatalf("created driver = %v, want kubernetes", rg.NetworkDriver)
	}
	off := false
	got, err := e.store.Update(e.admin, rg.ID, resourcegroup.UpdateInput{IsActive: &off})
	if err != nil || got.NetworkDriver == nil || *got.NetworkDriver != "kubernetes" {
		t.Errorf("an update that leaves it out = %v, %v, want kubernetes", got.NetworkDriver, err)
	}
	got, err = e.store.Update(e.admin, rg.ID, resourcegroup.UpdateInput{NetworkDriver: patch.Set("other")})
	if err != nil || got.NetworkDriver == nil || *got.NetworkDriver != "other" {
		t.Errorf("an update that sets it = %v, %v, want other", got.NetworkDriver, err)
	}
	got, err = e.store.Update(e.admin, rg.ID, resourcegroup.UpdateInput{NetworkDriver: patch.Null[string]()})
	if err != nil || got.NetworkDriver != nil {
		t.Errorf("an update that sends null = %v, %v, want none", got.NetworkDriver, err)
	}
	if _, err := e.store.Update(e.admin, rg.ID, resourcegroup.UpdateInput{NetworkDriver: patch.Set("")}); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("an empty driver: %v, want invalid input", err)
	}
	if _, err := e.store.Create(e.admin, resourcegroup.CreateInput{Name: "long", NetworkDriver: new(strings.Repeat("d", 65))}); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("a driver over 64 characters: %v, want invalid input", err)
	}
	none := e.create(t, "none")
	if none.NetworkDriver != nil {
		t.Errorf("a create with no driver = %v, want none", none.NetworkDriver)
	}
}

func TestPurgeDeletesAndAnAgentBlocksIt(t *testing.T) {
	e := newEnv(t)
	free := e.create(t, "free")
	used := e.create(t, "used")
	e.addAgent(t, used, "a1", agentKind{schedulable: true, alive: true})
	if _, err := e.store.Purge(e.admin, used.ID); !errors.Is(err, errcode.Conflict) {
		t.Errorf("purge of a resource group with an agent: %v, want a conflict", err)
	}
	if got, err := e.store.Purge(e.admin, free.ID); err != nil || got.ID != free.ID {
		t.Errorf("purge = %+v, %v", got, err)
	}
	if _, err := e.store.Get(e.admin, free.ID); !errors.Is(err, errcode.NotFound) {
		t.Errorf("get after purge: %v, want not found", err)
	}
	res, err := e.store.PartialBulkPurge(e.admin, []entity.ResourceGroupID{used.ID, free.ID})
	if err != nil || len(res.Successes) != 0 || len(res.Failed) != 2 {
		t.Errorf("bulk purge = %+v, %v", res, err)
	}
}

func TestSearchAndAggregate(t *testing.T) {
	e := newEnv(t)
	e.create(t, "alpha")
	e.create(t, "beta")
	res, err := e.store.GlobalSearch(e.admin, resourcegroup.SearchInput{
		Filter: resourcegroup.Filter{Name: &query.StringFilter{StartsWith: new("al")}},
	})
	if err != nil || res.Total != 1 || res.Items[0].Name != "alpha" {
		t.Errorf("search = %+v, %v", res, err)
	}
	agg, err := e.store.GlobalAggregate(e.admin, resourcegroup.AggregateInput{
		GroupBy: []query.Group[resourcegroup.GroupField]{{Field: resourcegroup.GroupSchedulingProfile}},
	})
	if err != nil || agg.Total.Count != 2 || len(agg.Groups) != 1 || agg.Groups[0].Values.Count != 2 {
		t.Errorf("aggregate = %+v, %v", agg, err)
	}
	if _, err := e.store.GlobalSearch(e.user, resourcegroup.SearchInput{}); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("a user search: %v, want forbidden", err)
	}
}

func TestAggregateGroupsByTheBooleanFields(t *testing.T) {
	e := newEnv(t)
	e.create(t, "on-a")
	e.create(t, "on-b")
	off, err := e.store.Create(e.admin, resourcegroup.CreateInput{Name: "off"})
	if err != nil {
		t.Fatal(err)
	}
	no := false
	if _, err := e.store.Update(e.admin, off.ID, resourcegroup.UpdateInput{IsActive: &no}); err != nil {
		t.Fatal(err)
	}
	agg, err := e.store.GlobalAggregate(e.admin, resourcegroup.AggregateInput{
		GroupBy: []query.Group[resourcegroup.GroupField]{{Field: resourcegroup.GroupIsActive}},
		Order:   []query.Order[resourcegroup.AggregatePart]{{Field: resourcegroup.PartIsActive, Direction: query.Desc}},
	})
	if err != nil || agg.Total.Count != 3 || len(agg.Groups) != 2 {
		t.Fatalf("aggregate = %+v, %v", agg, err)
	}
	if k := agg.Groups[0].Keys[0].Bool; k == nil || !*k || agg.Groups[0].Values.Count != 2 {
		t.Errorf("first group = %+v, want active x 2", agg.Groups[0])
	}
	if k := agg.Groups[1].Keys[0].Bool; k == nil || *k || agg.Groups[1].Values.Count != 1 {
		t.Errorf("second group = %+v, want inactive x 1", agg.Groups[1])
	}
	byPublic, err := e.store.GlobalAggregate(e.admin, resourcegroup.AggregateInput{
		GroupBy: []query.Group[resourcegroup.GroupField]{{Field: resourcegroup.GroupIsPublic}},
	})
	if err != nil || byPublic.Total.Count != 3 || len(byPublic.Groups) == 0 {
		t.Errorf("by is_public = %+v, %v", byPublic, err)
	}
	if _, err := e.store.GlobalAggregate(e.admin, resourcegroup.AggregateInput{
		GroupBy: []query.Group[resourcegroup.GroupField]{{Field: resourcegroup.GroupIsPublic}},
		Order:   []query.Order[resourcegroup.AggregatePart]{{Field: resourcegroup.PartIsActive}},
	}); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("an order by a field not in groupBy: %v, want invalid input", err)
	}
}

func TestSearchNotInKeepsTheGroupsWithoutADescription(t *testing.T) {
	e := newEnv(t)
	e.create(t, "alpha")
	e.create(t, "beta")
	if _, err := e.store.Create(e.admin, resourcegroup.CreateInput{Name: "gamma", Description: new("has one")}); err != nil {
		t.Fatal(err)
	}
	// alpha and beta have a NULL description: a not operator matches them too.
	res, err := e.store.GlobalSearch(e.admin, resourcegroup.SearchInput{
		Filter: resourcegroup.Filter{Description: &query.StringFilter{NotIn: []string{"has one"}}},
	})
	if err != nil || res.Total != 2 {
		t.Errorf("description not in = %+v, %v", res, err)
	}
}

// addDeploymentRevision inserts a deployment revision of the resource group. The deployment
// and the runtime variant it names are not created: the foreign keys are off for the insert,
// because the purge check reads only the column of the resource group.
func (e *env) addDeploymentRevision(t *testing.T, rg resourcegroup.ResourceGroup) {
	t.Helper()
	ctx := t.Context()
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SET LOCAL session_replication_role = replica`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO deployment_revisions (deployment_id, revision_number, resource_group_id, runtime_variant_id)
		VALUES ($1, 1, $2, $3)`, uuid.Must(uuid.NewV7()), rg.ID.UUID(), uuid.Must(uuid.NewV7())); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestPurgeIsBlockedByADeploymentRevision(t *testing.T) {
	e := newEnv(t)
	rg := e.create(t, "revisioned")
	e.addDeploymentRevision(t, rg)
	if _, err := e.store.Purge(e.admin, rg.ID); !errors.Is(err, errcode.Conflict) {
		t.Errorf("purge with a deployment revision: %v, want a conflict", err)
	}
}

func TestPurgeIsBlockedByTheExecutionEnvironmentTheGroupBelongsTo(t *testing.T) {
	e := newEnv(t)
	rg, old := e.create(t, "clustered"), e.create(t, "old-column")
	var id uuid.UUID
	err := e.pool.QueryRow(t.Context(), `INSERT INTO execution_environments (name, kind, resource_group_id) VALUES ('cluster-a', 'fake', $1) RETURNING id`, old.ID.UUID()).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	selection := groupcluster.Selection{Group: rg.ID, Cluster: entity.NewID[entity.ExecutionEnvironmentKind](id)}
	if err := dbtest.InTx(t, e.pool, func(tx pgx.Tx) error { return groupcluster.New().Set(t.Context(), tx, selection, errcode.Update) }); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Purge(e.admin, rg.ID); !errors.Is(err, errcode.Conflict) {
		t.Errorf("purge of a group of an execution environment: %v, want a conflict", err)
	}
}

// agentKind is the state of an agent a test adds.
type agentKind struct{ schedulable, alive bool }

// slotSpec is a slot of an agent: its rank, capacity and used quantity.
type slotSpec struct {
	name           string
	rank           int
	capacity, used int
}

// addAgent inserts an agent of the resource group, alive or not and schedulable or not, and
// returns its id.
func (e *env) addAgent(t *testing.T, rg resourcegroup.ResourceGroup, name string, a agentKind) uuid.UUID {
	t.Helper()
	ctx := t.Context()
	var id uuid.UUID
	if err := e.pool.QueryRow(ctx, `INSERT INTO agents (name, resource_group_id, schedulable, version, architecture)
		VALUES ($1, $2, $3, '1', 'x86_64') RETURNING id`, name, rg.ID.UUID(), a.schedulable).Scan(&id); err != nil {
		t.Fatal(err)
	}
	state := "lost"
	if a.alive {
		state = "alive"
	}
	if _, err := e.pool.Exec(ctx, `INSERT INTO runtime_objects (external_kind, external_id, target_type, target_id, observed_state)
		VALUES ('node', $1, 'agent', $2, $3)`, name, id, state); err != nil {
		t.Fatal(err)
	}
	return id
}

// addSlot gives the agent a slot with the capacity and the used quantity. The slot type is
// created on first use, ranked by rank.
func (e *env) addSlot(t *testing.T, agent uuid.UUID, sl slotSpec) {
	t.Helper()
	ctx := t.Context()
	var typeID uuid.UUID
	if err := e.pool.QueryRow(ctx, `INSERT INTO resource_slot_types (slot_name, slot_type, rank) VALUES ($1, 'count', $2)
		ON CONFLICT (slot_name) DO UPDATE SET rank = EXCLUDED.rank RETURNING id`, sl.name, sl.rank).Scan(&typeID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, `INSERT INTO agent_resources (agent_id, resource_slot_type_id, capacity, used) VALUES ($1, $2, $3, $4)`,
		agent, typeID, sl.capacity, sl.used); err != nil {
		t.Fatal(err)
	}
}

func slotValues(t *testing.T, slots []resourcegroup.Slot) map[string]float64 {
	t.Helper()
	out := make(map[string]float64, len(slots))
	for _, s := range slots {
		v, err := strconv.ParseFloat(s.Quantity, 64)
		if err != nil {
			t.Fatalf("slot %s: %v", s.Name, err)
		}
		out[s.Name] = v
	}
	return out
}

func TestInfoSumsTheAgentsOfTheGroup(t *testing.T) {
	e := newEnv(t)
	rg := e.create(t, "info")
	infos, err := e.store.Info(e.admin, []entity.ResourceGroupID{rg.ID})
	if err != nil || len(infos.Successes) != 1 || len(infos.Successes[0].Capacity) != 0 {
		t.Fatalf("a group with no agent has empty lists: %+v, %v", infos, err)
	}

	missing := entity.NewID[entity.ResourceGroupKind](uuid.Must(uuid.NewV7()))
	mixed, err := e.store.Info(e.admin, []entity.ResourceGroupID{rg.ID, missing})
	if err != nil || len(mixed.Successes) != 1 || mixed.Successes[0].ID != rg.ID || len(mixed.Successes[0].Capacity) != 0 ||
		len(mixed.Failed) != 1 || mixed.Failed[0].ID != missing || !errors.Is(mixed.Failed[0].Err, errcode.NotFound) {
		t.Fatalf("a group with no agent and an id that names no group: %+v, %v", mixed, err)
	}

	a := e.addAgent(t, rg, "info-a", agentKind{schedulable: true, alive: true})
	e.addSlot(t, a, slotSpec{"t-cpu", 1, 8, 2})
	e.addSlot(t, a, slotSpec{"t-mem", 2, 16, 4})
	b := e.addAgent(t, rg, "info-b", agentKind{schedulable: true, alive: true})
	e.addSlot(t, b, slotSpec{"t-cpu", 1, 4, 4})
	c := e.addAgent(t, rg, "info-c", agentKind{alive: true})
	e.addSlot(t, c, slotSpec{"t-cpu", 1, 2, 1})
	e.addSlot(t, c, slotSpec{"t-gpu", 3, 1, 0})
	lost := e.addAgent(t, rg, "info-lost", agentKind{schedulable: true})
	e.addSlot(t, lost, slotSpec{"t-cpu", 1, 100, 0})
	relabeled := e.addAgent(t, rg, "info-relabeled", agentKind{schedulable: true, alive: true})
	e.addSlot(t, relabeled, slotSpec{"t-cpu", 1, 200, 0})
	if _, err := e.pool.Exec(t.Context(), `UPDATE agents SET node_label_value = 'unselected' WHERE id = $1`, relabeled); err != nil {
		t.Fatal(err)
	}

	infos, err = e.store.Info(e.admin, []entity.ResourceGroupID{rg.ID})
	if err != nil || len(infos.Successes) != 1 {
		t.Fatalf("info = %+v, %v", infos, err)
	}
	got := infos.Successes[0]
	check := func(name string, slots []resourcegroup.Slot, want map[string]float64) {
		t.Helper()
		if v := slotValues(t, slots); !maps.Equal(v, want) {
			t.Errorf("%s = %v, want %v", name, v, want)
		}
	}
	// Every value counts the alive agents that are schedulable, as in main: the alive agent
	// that is not schedulable (info-c), the schedulable agent that is not alive (info-lost) and
	// the one with a node label value the group does not select (info-relabeled) add nothing,
	// so free is capacity minus used.
	check("capacity", got.Capacity, map[string]float64{"t-cpu": 12, "t-mem": 16})
	check("used", got.Used, map[string]float64{"t-cpu": 6, "t-mem": 4})
	check("free", got.Free, map[string]float64{"t-cpu": 6, "t-mem": 12})
	check("maxPerNode", got.MaxPerNode, map[string]float64{"t-cpu": 6, "t-mem": 12})
	if len(got.Used) != 2 || got.Used[0].Name != "t-cpu" || got.Used[1].Name != "t-mem" {
		t.Errorf("slots are not in the order of their rank: %+v", got.Used)
	}
}

// addUser inserts a domain and a user of it, each with its own policies, and returns their ids.
func (e *env) addUser(t *testing.T) (uuid.UUID, uuid.UUID) {
	t.Helper()
	ctx := t.Context()
	var domainID, userID uuid.UUID
	policy := "p-" + uuid.Must(uuid.NewV7()).String()
	if err := e.pool.QueryRow(ctx, `INSERT INTO domains (name, state) VALUES ('d-'||gen_random_uuid()::text, 'ready') RETURNING id`).Scan(&domainID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, `INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
		VALUES ($1, 0, 0, 0, 0)`, policy); err != nil {
		t.Fatal(err)
	}
	if err := e.pool.QueryRow(ctx, `WITH rp AS (INSERT INTO resource_policies (name, default_for_unspecified) VALUES (gen_random_uuid()::text, 'UNLIMITED') RETURNING id),
		sp AS (INSERT INTO storage_policies (name) VALUES (gen_random_uuid()::text) RETURNING id)
		INSERT INTO users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id)
		SELECT 'u-'||gen_random_uuid()::text, gen_random_uuid()::text||'@example.com', $1, 'user', $2, false, rp.id, sp.id FROM rp, sp RETURNING id`, domainID, policy).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	return domainID, userID
}

// addTemplate inserts a session template of the resource group in the state, with a domain and
// a user of its own.
func (e *env) addTemplate(t *testing.T, rg resourcegroup.ResourceGroup, state string) {
	t.Helper()
	ctx := t.Context()
	domainID, userID := e.addUser(t)
	if _, err := e.pool.Exec(ctx, `INSERT INTO session_templates (name, domain_id, user_id, session_type, cluster_mode, state, deleted_at, resource_group_id)
		VALUES ('tpl', $1, $2, 'INTERACTIVE', 'SINGLE_NODE', $3::varchar, CASE WHEN $3::varchar = 'deleted' THEN now() END, $4)`,
		domainID, userID, state, rg.ID.UUID()); err != nil {
		t.Fatal(err)
	}
}

func TestPurgeIsBlockedByASessionTemplate(t *testing.T) {
	for _, state := range []string{"ready", "deleted"} {
		t.Run(state, func(t *testing.T) {
			e := newEnv(t)
			rg := e.create(t, "templated")
			e.addTemplate(t, rg, state)
			if _, err := e.store.Purge(e.admin, rg.ID); !errors.Is(err, errcode.Conflict) {
				t.Errorf("purge with a %s session template: %v, want a conflict", state, err)
			}
		})
	}
}

func TestSearchOrdersAreServedByAnIndex(t *testing.T) {
	pool := dbtest.ReadOnly(t)
	spec, orders := resourcegroupstore.SpecOf(declaringStore(t, pool))
	searchtest.CheckOrderIndexes(t, pool, spec, orders)
}

// userWithUpdate returns the context of a user that is not the superadmin and holds UPDATE on
// every resource group (a role of the global scope).
func (e *env) userWithUpdate(t *testing.T) context.Context {
	t.Helper()
	ctx := t.Context()
	singletons, err := rbacstore.LoadSingletons(ctx, e.pool)
	if err != nil {
		t.Fatal(err)
	}
	_, userID := e.addUser(t)
	var role uuid.UUID
	if err := e.pool.QueryRow(ctx, `INSERT INTO roles (name, source, state, scope_type, scope_id) VALUES ($1, 'custom', 'ready', $2, $3) RETURNING id`,
		"role-"+uuid.Must(uuid.NewV7()).String(), string(singletons.Global.Type), singletons.Global.UUID).Scan(&role); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, `INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, $2, $3, true)`,
		role, string(resourcegroup.Type()), int16(rbac.PermissionUpdate)); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, `INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2)`, userID, role); err != nil {
		t.Fatal(err)
	}
	c := requestctx.WithRequestID(context.Background(), "request-2")
	c = requestctx.WithClientIP(c, netip.MustParseAddr("192.0.2.1"))
	u := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](userID), Role: rbac.User}
	return requestctx.WithActor(c, requestctx.UserActor(u, u))
}

func TestProfileChangeNeedsTheSuperadmin(t *testing.T) {
	e := newEnv(t)
	rg := e.create(t, "gated")
	user := e.userWithUpdate(t)
	other := e.addProfile(t)

	// A user with UPDATE changes the other fields.
	off := false
	if _, err := e.store.Update(user, rg.ID, resourcegroup.UpdateInput{IsPublic: &off}); err != nil {
		t.Fatalf("update of another field: %v", err)
	}
	// The scheduling profile and the session profile are the superadmin's.
	for name, in := range map[string]resourcegroup.UpdateInput{
		"scheduling profile": {SchedulingProfileID: &other},
		"session profile":    {SessionProfileID: patch.Null[entity.SessionProfileID]()},
	} {
		if _, err := e.store.Update(user, rg.ID, in); !errors.Is(err, errcode.Forbidden) {
			t.Errorf("%s by a user: %v, want forbidden", name, err)
		}
		if r, ok := e.audits.last(); !ok || r != audit.Refused {
			t.Errorf("%s audit = %v, want a refusal", name, r)
		}
	}
	if got, err := e.store.Get(e.admin, rg.ID); err != nil || got.SchedulingProfileID != e.profile {
		t.Errorf("after the refusals the profile = %v, %v, want the default %v", got.SchedulingProfileID, err, e.profile)
	}
	if got, err := e.store.Update(e.admin, rg.ID, resourcegroup.UpdateInput{SchedulingProfileID: &other}); err != nil || got.SchedulingProfileID != other {
		t.Errorf("update by the superadmin: %+v, %v", got, err)
	}
}

func TestBulkProfileChangeNeedsTheSuperadmin(t *testing.T) {
	e := newEnv(t)
	plain, gated := e.create(t, "bulk-plain"), e.create(t, "bulk-gated")
	user := e.userWithUpdate(t)
	off := false
	other := e.addProfile(t)
	items := []resourcegroup.UpdateItem{
		{ID: gated.ID, Input: resourcegroup.UpdateInput{SchedulingProfileID: &other}},
		{ID: plain.ID, Input: resourcegroup.UpdateInput{IsPublic: &off}},
	}
	res, err := e.store.PartialBulkUpdate(user, items)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Successes) != 1 || res.Successes[0].ID != plain.ID || len(res.Failed) != 1 ||
		res.Failed[0].ID != gated.ID || !errors.Is(res.Failed[0].Err, errcode.Forbidden) {
		t.Errorf("by a user: %+v", res)
	}
	if got, err := e.store.Get(e.admin, gated.ID); err != nil || got.SchedulingProfileID != e.profile {
		t.Errorf("after the refusal the profile = %v, %v, want the default", got.SchedulingProfileID, err)
	}
	res, err = e.store.PartialBulkUpdate(e.admin, items)
	if err != nil || len(res.Successes) != 2 || len(res.Failed) != 0 || res.Successes[0].ID != gated.ID {
		t.Errorf("by the superadmin: %+v, %v", res, err)
	}
	// The same group in a profile item and in a plain item is invalid input.
	twice := []resourcegroup.UpdateItem{items[0], {ID: gated.ID, Input: resourcegroup.UpdateInput{IsPublic: &off}}}
	if _, err := e.store.PartialBulkUpdate(e.admin, twice); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("a group named twice: %v, want invalid input", err)
	}
}

// addProfile inserts a scheduling profile that is not the default one.
func (e *env) addProfile(t *testing.T) entity.SchedulingProfileID {
	t.Helper()
	var id uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `INSERT INTO scheduling_profiles (name, is_default, scheduler, handler_options)
		VALUES ('other-'||gen_random_uuid()::text, false, 'fifo', '{}') RETURNING id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.SchedulingProfileKind](id)
}

func TestSearchNegationsKeepTheGroupsWithoutASessionProfile(t *testing.T) {
	e := newEnv(t)
	set, none := e.create(t, "profiled"), e.create(t, "unprofiled")
	_, profile := e.addPolicy(t)
	if _, err := e.pool.Exec(t.Context(), `UPDATE resource_groups SET session_profile_id = $2 WHERE id = $1`, set.ID.UUID(), profile.UUID()); err != nil {
		t.Fatal(err)
	}
	id := profile.UUID()
	for name, c := range map[string]struct {
		filter query.UUIDFilter
		want   string
	}{
		"equals":     {query.UUIDFilter{Equals: &id}, set.Name},
		"not equals": {query.UUIDFilter{NotEquals: &id}, none.Name},
		"not in":     {query.UUIDFilter{NotIn: []uuid.UUID{id}}, none.Name},
	} {
		res, err := e.store.GlobalSearch(e.admin, resourcegroup.SearchInput{Filter: resourcegroup.Filter{SessionProfileID: &c.filter}})
		if err != nil || len(res.Items) != 1 || res.Items[0].Name != c.want {
			t.Errorf("%s: search = %+v, %v, want %s", name, res.Items, err, c.want)
		}
	}
}
