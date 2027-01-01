package sessionstore_test

import (
	"context"
	"math/big"
	"net/netip"
	"reflect"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	sessionstore "github.com/lablup/backend.ai/internal/store/api/session"
	"github.com/lablup/backend.ai/internal/store/api/session/sessionstoretest"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

type dropAudit struct{}

func (dropAudit) Record(context.Context, pgx.Tx, audit.Entry) error { return nil }

// waker counts the wake-ups of the session reconciler and, apart from them, those of the
// routine of the app requests.
type waker struct {
	mu          sync.Mutex
	n           int
	appRequests int
}

func (w *waker) Notify(t entity.Type) {
	w.mu.Lock()
	defer w.mu.Unlock()
	switch t {
	case session.Type():
		w.n++
	case session.AppRequestKind{}.FieldType():
		w.appRequests++
	}
}

func (w *waker) appCount() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.appRequests
}

func (w *waker) count() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.n
}

type env struct {
	*sessionstoretest.World
	store *sessionstore.Store
	wake  *waker
	admin context.Context
}

func userCtx(role rbac.SystemRole, id uuid.UUID) (context.Context, entity.UserID) {
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	user := entity.NewID[entity.UserKind](id)
	u := requestctx.ActorUser{ID: user, Role: role}
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u)), user
}

func newEnv(t *testing.T) *env { return newEnvWithDriver(t, "") }

// newEnvWithDriver is newEnv for a resource group that names the default network driver.
func newEnvWithDriver(t *testing.T, driver string) *env {
	t.Helper()
	pool := dbtest.New(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	gate := rbacstore.NewGate(rbacstore.NewReader(), singletons)
	w := &waker{}
	store, err := sessionstore.New(sessionstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: gate, Audit: dropAudit{}, Positions: writepos.New()},
		Graph:    graph.New(),
		History:  history.New(),
		Wakeup:   w,
	})
	if err != nil {
		t.Fatal(err)
	}
	world := sessionstoretest.New(t, pool)
	if driver != "" {
		world.Exec(t, `UPDATE resource_groups SET network_driver = @driver WHERE id = @id`, pgx.NamedArgs{"driver": driver, "id": world.Group})
	}
	admin, _ := userCtx(rbac.Superadmin, world.User)
	return &env{World: world, store: store, wake: w, admin: admin}
}

func (e *env) historyRows(t *testing.T, id uuid.UUID) int {
	t.Helper()
	var n int
	if err := e.Pool.QueryRow(t.Context(), `SELECT count(*) FROM transition_history WHERE target_id = $1 AND to_state IN ('stopped', 'running')`, id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// add inserts a pending session of the world and returns it with its kernel.
func (e *env) add(t *testing.T, name string) (id, kernel uuid.UUID) {
	t.Helper()
	r := e.Session(t, e.Group, name)
	return r.ID, r.Kernel
}

func (e *env) set(t *testing.T, id uuid.UUID, sql string) {
	t.Helper()
	if _, err := e.Pool.Exec(t.Context(), sql, id); err != nil {
		t.Fatal(err)
	}
}

func firstPage() query.Page {
	limit := 10
	return query.Page{Limit: &limit}
}

func sid(id uuid.UUID) entity.SessionID { return entity.NewID[entity.SessionKind](id) }

func wantKind(t *testing.T, err error, want errcode.Kind) {
	t.Helper()
	if got, _ := errcode.KindOf(err); got != want {
		t.Fatalf("error = %v, want kind %s", err, want)
	}
}

// A stop writes desired_state stopped, records the change and wakes the worker once. The same
// request again writes nothing: no history row and no wake-up.
func TestStopRecordsTheChangeAndRepeatingItChangesNothing(t *testing.T) {
	e := newEnv(t)
	id, _ := e.add(t, "stop")
	e.set(t, id, `UPDATE sessions SET state = 'running' WHERE id = $1`)
	got, err := e.store.Stop(e.admin, sid(id))
	if err != nil || got.DesiredState != session.DesiredStopped {
		t.Fatalf("stop = %+v, %v, want desired_state stopped", got, err)
	}
	if n, w := e.historyRows(t, id), e.wake.count(); n != 1 || w != 1 {
		t.Fatalf("history rows = %d, wake-ups = %d, want 1 and 1", n, w)
	}
	if _, err := e.store.Stop(e.admin, sid(id)); err != nil {
		t.Fatalf("the second stop: %v", err)
	}
	if n, w := e.historyRows(t, id), e.wake.count(); n != 1 || w != 1 {
		t.Fatalf("after the second stop: history rows = %d, wake-ups = %d, want 1 and 1", n, w)
	}
}

// A start of a stopped session writes desired_state running; a start of a session that runs
// already changes nothing.
func TestStartRecordsTheChangeAndRepeatingItChangesNothing(t *testing.T) {
	e := newEnv(t)
	id, _ := e.add(t, "start")
	e.set(t, id, `UPDATE sessions SET state = 'stopped', desired_state = 'stopped' WHERE id = $1`)
	got, err := e.store.Start(e.admin, sid(id))
	if err != nil || got.DesiredState != session.DesiredRunning {
		t.Fatalf("start = %+v, %v, want desired_state running", got, err)
	}
	if n, w := e.historyRows(t, id), e.wake.count(); n != 1 || w != 1 {
		t.Fatalf("history rows = %d, wake-ups = %d, want 1 and 1", n, w)
	}
	if _, err := e.store.Start(e.admin, sid(id)); err != nil {
		t.Fatalf("the second start: %v", err)
	}
	if n, w := e.historyRows(t, id), e.wake.count(); n != 1 || w != 1 {
		t.Fatalf("after the second start: history rows = %d, wake-ups = %d, want 1 and 1", n, w)
	}
}

// A session that is ending is a conflict, a session that is not interactive is invalid input, and
// a start of a session that is not stopping or stopped is a conflict. None writes or wakes.
func TestStopAndStartRefuseWhatTheyCannotChange(t *testing.T) {
	e := newEnv(t)
	ending, _ := e.add(t, "ending")
	e.set(t, ending, `UPDATE sessions SET state = 'terminating', desired_state = 'terminated' WHERE id = $1`)
	_, err := e.store.Stop(e.admin, sid(ending))
	wantKind(t, err, errcode.Conflict)
	_, err = e.store.Start(e.admin, sid(ending))
	wantKind(t, err, errcode.Conflict)

	batch, _ := e.add(t, "batch")
	e.set(t, batch, `UPDATE sessions SET session_type = 'batch' WHERE id = $1`)
	_, err = e.store.Stop(e.admin, sid(batch))
	wantKind(t, err, errcode.InvalidInput)

	pending, _ := e.add(t, "pending")
	e.set(t, pending, `UPDATE sessions SET desired_state = 'stopped' WHERE id = $1`)
	_, err = e.store.Start(e.admin, sid(pending))
	wantKind(t, err, errcode.Conflict)
	if e.wake.count() != 0 {
		t.Errorf("wake-ups = %d, want none", e.wake.count())
	}
}

// member returns the context of a new user with a role of the scope that holds READ on the
// sessions.
func (e *env) member(t *testing.T, scopeType string, scope uuid.UUID) context.Context {
	t.Helper()
	ctx := t.Context()
	var role uuid.UUID
	if err := e.Pool.QueryRow(ctx, `INSERT INTO roles (name, source, state, scope_type, scope_id)
		VALUES ('member-' || $2::uuid::text, 'custom', 'ready', $1, $2::uuid) RETURNING id`, scopeType, scope).Scan(&role); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Pool.Exec(ctx, `INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, $2, $3, true)`,
		role, string(session.Type()), int16(rbac.PermissionRead)); err != nil {
		t.Fatal(err)
	}
	uctx, user := userCtx(rbac.User, e.NewUser(t))
	if _, err := e.Pool.Exec(ctx, `INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2)`, user.UUID(), role); err != nil {
		t.Fatal(err)
	}
	return uctx
}

// The sessions of a domain are those of its projects: a domain with a project finds the session
// of the project, a domain with no project finds none.
func TestDomainScopeSearchReadsTheProjectsOfTheDomain(t *testing.T) {
	e := newEnv(t)
	id, _ := e.add(t, "in-domain")
	domainScope := session.DomainScope(entity.NewID[entity.DomainKind](e.Domain))
	res, err := e.store.ScopedSearch(e.admin, []session.Scope{domainScope}, session.SearchInput{Page: firstPage()})
	if err != nil || res.Total != 1 || res.Items[0].ID.UUID() != id {
		t.Fatalf("search = %+v, %v, want the session of the project", res, err)
	}
	empty := session.DomainScope(entity.NewID[entity.DomainKind](uuid.Must(uuid.NewV7())))
	res, err = e.store.ScopedSearch(e.admin, []session.Scope{empty}, session.SearchInput{Page: firstPage()})
	if err != nil || res.Total != 0 || len(res.Items) != 0 {
		t.Fatalf("search of a domain with no project = %+v, %v, want an empty result", res, err)
	}
}

// Each scope of a scoped aggregate is answered on its own: the scope the caller reads has its
// count, and the one it does not has the error in Err.
func TestScopedAggregatesAnswerEachScopeOnItsOwn(t *testing.T) {
	e := newEnv(t)
	e.add(t, "counted")
	user := e.member(t, "project", e.Project)
	other := session.ProjectScope(entity.NewID[entity.ProjectKind](uuid.Must(uuid.NewV7())))
	own := session.ProjectScope(entity.NewID[entity.ProjectKind](e.Project))
	got, err := e.store.ScopedAggregates(user, session.ScopedAggregateInput{Scopes: []session.Scope{own, other}})
	if err != nil || len(got) != 2 {
		t.Fatalf("aggregates = %+v, %v, want two entries", got, err)
	}
	if got[0].Err != nil || got[0].Result.Total.Count != 1 {
		t.Errorf("own scope = %+v, want a count of 1", got[0])
	}
	wantKind(t, got[1].Err, errcode.Forbidden)
}

// A member of the domain with a role of the domain scope finds the sessions of its projects, and
// a member of another project finds none of them.
func TestDomainScopeSearchOfAMemberOfTheDomain(t *testing.T) {
	e := newEnv(t)
	id, _ := e.add(t, "in-domain")
	scope := []session.Scope{session.DomainScope(entity.NewID[entity.DomainKind](e.Domain))}
	res, err := e.store.ScopedSearch(e.member(t, "domain", e.Domain), scope, session.SearchInput{Page: firstPage()})
	if err != nil || res.Total != 1 || res.Items[0].ID.UUID() != id {
		t.Fatalf("search of a domain member = %+v, %v, want the session", res, err)
	}
	_, err = e.store.ScopedSearch(e.member(t, "project", e.Project), scope, session.SearchInput{Page: firstPage()})
	wantKind(t, err, errcode.Forbidden)
}

// compute is the input of a computeSchedule of the world with the kernels asking cpu each.
func (e *env) compute(mode session.ClusterMode, cpus ...string) session.ComputeInput {
	in := session.ComputeInput{
		ProjectID: entity.NewID[entity.ProjectKind](e.Project), ResourceGroupID: entity.NewID[entity.ResourceGroupKind](e.Group),
		ClusterMode: mode,
	}
	image := entity.NewID[entity.ImageKind](e.Image)
	for _, c := range cpus {
		in.Kernels = append(in.Kernels, session.ComputeKernel{ImageID: &image, Resources: []session.SlotInput{{SlotName: "cpu", Quantity: c}}})
	}
	return in
}

func successes(fits []session.KernelFit) []bool {
	out := make([]bool, len(fits))
	for i, f := range fits {
		out[i] = f.Success
	}
	return out
}

// A resource group the project, the domain and the user may not all use is invalid input, and a
// resource group with no agent that is eligible is a conflict.
func TestComputeScheduleRefusesAnUnusableGroupAndAGroupWithNoNode(t *testing.T) {
	e := newEnv(t)
	in := e.compute(session.SingleNode, "1")
	in.ResourceGroupID = entity.NewID[entity.ResourceGroupKind](e.NewGroup(t, false))
	_, err := e.store.ComputeSchedule(e.admin, in)
	wantKind(t, err, errcode.InvalidInput)
	_, err = e.store.ComputeSchedule(e.admin, e.compute(session.SingleNode, "1"))
	wantKind(t, err, errcode.Conflict)
}

// A single-node request fits the sum of the kernels on one agent; a multi-node request places each
// kernel on the agent that has room, one after the other.
func TestComputeScheduleSingleNodeAndMultiNode(t *testing.T) {
	e := newEnv(t)
	e.Agent(t, e.Group, "x86_64", map[uuid.UUID]string{e.CPU: "4"})
	e.Agent(t, e.Group, "x86_64", map[uuid.UUID]string{e.CPU: "4"})
	single, err := e.store.ComputeSchedule(e.admin, e.compute(session.SingleNode, "3", "3"))
	if err != nil || !reflect.DeepEqual(successes(single), []bool{false, false}) {
		t.Fatalf("single-node = %+v, %v, want both to fail together", single, err)
	}
	multi, err := e.store.ComputeSchedule(e.admin, e.compute(session.MultiNode, "3", "3"))
	if err != nil || !reflect.DeepEqual(successes(multi), []bool{true, true}) {
		t.Fatalf("multi-node = %+v, %v, want both to fit", multi, err)
	}
	third, err := e.store.ComputeSchedule(e.admin, e.compute(session.MultiNode, "3", "3", "3"))
	if err != nil || !reflect.DeepEqual(successes(third), []bool{true, true, false}) {
		t.Fatalf("three kernels = %+v, %v, want the third not to fit", third, err)
	}
}

// A kernel with no slots of its own takes those of the session profile of the resource group.
func TestComputeScheduleFillsTheSlotsFromTheProfile(t *testing.T) {
	e := newEnv(t)
	e.Agent(t, e.Group, "x86_64", map[uuid.UUID]string{e.CPU: "8"})
	var profile uuid.UUID
	e.Scan(t, &profile, `INSERT INTO session_profiles (name, kernel_image_id) VALUES ('sp-'||gen_random_uuid()::text, @p1) RETURNING id`, pgx.NamedArgs{"p1": e.Image})
	e.Exec(t, `INSERT INTO session_profile_kernel_slots (session_profile_id, resource_slot_type_id, quantity) VALUES (@p1, @p2, 5)`, pgx.NamedArgs{"p1": profile, "p2": e.CPU})
	e.Exec(t, `UPDATE resource_groups SET session_profile_id = @p1 WHERE id = @p2`, pgx.NamedArgs{"p1": profile, "p2": e.Group})
	in := e.compute(session.SingleNode, "1")
	in.Kernels = []session.ComputeKernel{{}}
	fits, err := e.store.ComputeSchedule(e.admin, in)
	if err != nil || len(fits) != 1 || !fits[0].Success || len(fits[0].Resources) != 1 || fits[0].Resources[0].SlotName != "cpu" {
		t.Fatalf("fits = %+v, %v, want one kernel that asks the cpu of the profile", fits, err)
	}
	if q, ok := new(big.Rat).SetString(fits[0].Resources[0].Quantity); !ok || q.Cmp(big.NewRat(5, 1)) != 0 {
		t.Errorf("quantity = %s, want 5", fits[0].Resources[0].Quantity)
	}
}

// The required reduction is the shortage against the best fitting agent, in the order of the slots
// the kernel asked, with six decimals; a request is rounded to six decimals first.
func TestComputeScheduleRequiredReduction(t *testing.T) {
	e := newEnv(t)
	e.Agent(t, e.Group, "x86_64", map[uuid.UUID]string{e.CPU: "4", e.Mem: "6"})
	in := e.compute(session.SingleNode, "6.5")
	in.Kernels[0].Resources = append(in.Kernels[0].Resources, session.SlotInput{SlotName: "mem", Quantity: "8"})
	fits, err := e.store.ComputeSchedule(e.admin, in)
	if err != nil || len(fits) != 1 || fits[0].Success {
		t.Fatalf("fits = %+v, %v, want a kernel that does not fit", fits, err)
	}
	want := []session.SlotInput{{SlotName: "cpu", Quantity: "2.500000"}, {SlotName: "mem", Quantity: "2.000000"}}
	if !reflect.DeepEqual(fits[0].RequiredReduction, want) {
		t.Errorf("reduction = %+v, want %+v", fits[0].RequiredReduction, want)
	}
	in = e.compute(session.SingleNode, "4.0000004")
	fits, err = e.store.ComputeSchedule(e.admin, in)
	if err != nil || !fits[0].Success {
		t.Errorf("a request of 4.0000004 = %+v, %v, want to fit like 4.000000 does", fits, err)
	}
}

// The agents a compute schedule places on are the schedulable, alive agents of the resource
// group: an agent that is not schedulable, not alive, of another group or with a node label value
// the group does not select is left out.
func TestComputeScheduleLeavesOutTheAgentsThatCannotTake(t *testing.T) {
	e := newEnv(t)
	roomy := map[uuid.UUID]string{e.CPU: "8"}
	off := e.Agent(t, e.Group, "x86_64", roomy)
	e.Exec(t, `UPDATE agents SET schedulable = false WHERE id = @p1`, pgx.NamedArgs{"p1": off})
	dead := e.Agent(t, e.Group, "x86_64", roomy)
	e.Exec(t, `UPDATE runtime_objects SET observed_state = 'lost' WHERE target_id = @p1`, pgx.NamedArgs{"p1": dead})
	e.Agent(t, e.NewGroup(t, true), "x86_64", roomy)
	unselected := e.Agent(t, e.Group, "x86_64", roomy)
	e.Exec(t, `UPDATE agents SET node_label_value = 'unselected' WHERE id = @p1`, pgx.NamedArgs{"p1": unselected})
	e.Agent(t, e.Group, "x86_64", map[uuid.UUID]string{e.CPU: "2"})
	fits, err := e.store.ComputeSchedule(e.admin, e.compute(session.SingleNode, "4"))
	if err != nil || len(fits) != 1 || fits[0].Success {
		t.Fatalf("fits = %+v, %v, want the kernel not to fit the one agent that can take", fits, err)
	}
	want := []session.SlotInput{{SlotName: "cpu", Quantity: "2.000000"}}
	if !reflect.DeepEqual(fits[0].RequiredReduction, want) {
		t.Errorf("reduction = %+v, want %+v", fits[0].RequiredReduction, want)
	}
}

// A designated agent is picked first, and when the policy is strict it is the only one.
func TestComputeScheduleDesignatedAgents(t *testing.T) {
	e := newEnv(t)
	e.Agent(t, e.Group, "x86_64", map[uuid.UUID]string{e.CPU: "8"})
	named := e.Agent(t, e.Group, "x86_64", map[uuid.UUID]string{e.CPU: "3"})
	designated := []entity.AgentID{entity.NewID[entity.AgentKind](named)}

	first := e.compute(session.MultiNode, "3", "8")
	first.DesignatedAgents = designated
	fits, err := e.store.ComputeSchedule(e.admin, first)
	if err != nil || !reflect.DeepEqual(successes(fits), []bool{true, true}) {
		t.Fatalf("designated first = %+v, %v, want both to fit", fits, err)
	}

	strict := session.AgentStrict
	only := e.compute(session.SingleNode, "4")
	only.DesignatedAgents, only.AgentSelectionPolicy = designated, &strict
	fits, err = e.store.ComputeSchedule(e.admin, only)
	if err != nil || len(fits) != 1 || fits[0].Success {
		t.Fatalf("strict = %+v, %v, want the kernel not to fit the designated agent", fits, err)
	}
	preferred := session.AgentPreferred
	only.AgentSelectionPolicy = &preferred
	fits, err = e.store.ComputeSchedule(e.admin, only)
	if err != nil || !fits[0].Success {
		t.Fatalf("preferred = %+v, %v, want the kernel to fit another agent", fits, err)
	}

	elsewhere := e.Agent(t, e.NewGroup(t, true), "x86_64", map[uuid.UUID]string{e.CPU: "8"})
	only.DesignatedAgents = []entity.AgentID{entity.NewID[entity.AgentKind](elsewhere)}
	_, err = e.store.ComputeSchedule(e.admin, only)
	wantKind(t, err, errcode.InvalidInput)
}
