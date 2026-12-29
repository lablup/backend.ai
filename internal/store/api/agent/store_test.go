package agentstore_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/session"
	agentstore "github.com/lablup/backend.ai/internal/store/api/agent"
	"github.com/lablup/backend.ai/internal/store/api/clientipmasking/clientipmaskingstoretest"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/api/session/sessionstoretest"
)

func epoch() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }

func report(name string, at time.Time) agent.Report {
	return agent.Report{
		Name: name, ObservedAt: at, Status: agent.StatusAlive, Architecture: "x86_64", Version: "1.0",
		Capacities: []agent.Capacity{{SlotName: "cpu", Capacity: "4"}},
	}
}

// image inserts a ready image of the architecture x86_64 and returns its id.
func (e *env) image(t *testing.T, name string) entity.ImageID {
	t.Helper()
	var id uuid.UUID
	err := e.pool.QueryRow(t.Context(),
		`WITH r AS (INSERT INTO container_registries (registry_name, url, type) VALUES ($1, $2, 'docker') RETURNING id),
		n AS (INSERT INTO container_registry_namespaces (registry_id, namespace) SELECT id, 'lib' FROM r RETURNING id)
		INSERT INTO images (name, registry, project, image, tag, namespace_id, architecture, config_digest, size_bytes, type, labels)
		SELECT $1, 'registry.example.com', 'lib', $1, 'latest', n.id, 'x86_64', repeat('a', 72), 1, 'COMPUTE', '{}'::json FROM n
		RETURNING id`, name, "https://"+name+".example.com").Scan(&id)
	if err != nil {
		t.Fatalf("image %s: %v", name, err)
	}
	return entity.NewID[entity.ImageKind](id)
}

func (e *env) agentByName(t *testing.T, name string) agent.Agent {
	t.Helper()
	res, err := e.store.GlobalSearch(e.admin, agent.SearchInput{Filter: agent.Filter{Name: &query.StringFilter{Equals: &name}}})
	if err != nil || len(res.Items) != 1 {
		t.Fatalf("GlobalSearch(%s) = %+v, %v", name, res, err)
	}
	return res.Items[0]
}

func TestReportTwiceKeepsTheLastReport(t *testing.T) {
	e := newEnv(t)
	e.image(t, "first")
	second := e.image(t, "second")

	r1 := report("agent-1", epoch())
	r1.Images = &agent.ImageList{Images: []agent.ImageRef{{Name: "first", Architecture: "x86_64"}}}
	res, err := e.reporter.Report(t.Context(), r1)
	if err != nil || !res.Registered || !res.Applied {
		t.Fatalf("first report = %+v, %v", res, err)
	}
	r2 := report("agent-1", epoch().Add(time.Minute))
	r2.Capacities = []agent.Capacity{{SlotName: "cpu", Capacity: "8"}, {SlotName: "mem", Capacity: "16"}}
	r2.Images = &agent.ImageList{Images: []agent.ImageRef{{Name: "second", Architecture: "x86_64"}}}
	if res, err = e.reporter.Report(t.Context(), r2); err != nil || res.Registered || !res.Applied {
		t.Fatalf("second report = %+v, %v", res, err)
	}
	got := e.agentByName(t, "agent-1")
	if got.Status != agent.StatusAlive || len(got.Resources) != 2 || got.Resources[0].Capacity != "8" || got.Resources[1].Capacity != "16" {
		t.Fatalf("agent = %+v", got)
	}
	rows, err := e.pool.Query(t.Context(), `SELECT image_id FROM agent_image_relations WHERE agent_id = $1`, got.ID.UUID())
	if err != nil {
		t.Fatal(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil || len(ids) != 1 || ids[0] != second.UUID() {
		t.Fatalf("installed images = %v, %v, want [%v]", ids, err, second)
	}
}

func TestStaleReportIsDropped(t *testing.T) {
	e := newEnv(t)
	if _, err := e.reporter.Report(t.Context(), report("agent-1", epoch().Add(time.Minute))); err != nil {
		t.Fatal(err)
	}
	old := report("agent-1", epoch())
	old.Capacities = []agent.Capacity{{SlotName: "cpu", Capacity: "99"}}
	res, err := e.reporter.Report(t.Context(), old)
	if err != nil || res.Applied {
		t.Fatalf("stale report = %+v, %v, want dropped", res, err)
	}
	if got := e.agentByName(t, "agent-1"); got.Resources[0].Capacity != "4" {
		t.Fatalf("capacity = %s, want 4", got.Resources[0].Capacity)
	}
}

func TestPurgeRefusesAnAliveAgent(t *testing.T) {
	e := newEnv(t)
	if _, err := e.reporter.Report(t.Context(), report("agent-1", epoch())); err != nil {
		t.Fatal(err)
	}
	a := e.agentByName(t, "agent-1")
	if _, err := e.store.Purge(e.admin, a.ID); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("Purge of an ALIVE agent = %v, want Conflict", err)
	}
	if _, err := e.pool.Exec(t.Context(), `UPDATE runtime_objects SET observed_state = 'lost' WHERE target_id = $1`, a.ID.UUID()); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Purge(e.admin, a.ID); err != nil {
		t.Fatalf("Purge of a LOST agent = %v", err)
	}
	if _, err := e.store.Get(e.admin, a.ID); !errors.Is(err, errcode.NotFound) {
		t.Fatalf("Get after the purge = %v, want NotFound", err)
	}
	var n int
	if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM runtime_objects WHERE target_id = $1`, a.ID.UUID()).Scan(&n); err != nil || n != 0 {
		t.Fatalf("runtime objects after the purge = %d, %v", n, err)
	}
}

func TestMoveRecordsOneAuditRecordOfTheAgent(t *testing.T) {
	e := newEnv(t)
	other := e.resourceGroup(t, "other", false)
	if _, err := e.reporter.Report(t.Context(), report("agent-1", epoch())); err != nil {
		t.Fatal(err)
	}
	a := e.agentByName(t, "agent-1")
	singletons, err := rbacstore.LoadSingletons(t.Context(), e.pool)
	if err != nil {
		t.Fatal(err)
	}
	store := buildStoreWithAudit(t, e.pool, singletons, clientipmaskingstoretest.Recorder(t))
	if _, err := store.Move(e.admin, agent.MoveInput{ID: a.ID, ResourceGroupID: other, Policy: agent.PolicyTerminate}); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM audit_logs WHERE entity_type = 'agent' AND entity_id = $1`, a.ID.UUID()).Scan(&n); err != nil || n != 1 {
		t.Fatalf("audit records of the agent = %d, %v, want 1", n, err)
	}
}

func TestMoveChangesGroupAndRefusesActiveKernels(t *testing.T) {
	e := newEnv(t)
	other := e.resourceGroup(t, "other", false)
	if _, err := e.reporter.Report(t.Context(), report("agent-1", epoch())); err != nil {
		t.Fatal(err)
	}
	a := e.agentByName(t, "agent-1")
	res, err := e.store.Move(e.admin, agent.MoveInput{ID: a.ID, ResourceGroupID: other, Policy: agent.PolicyTerminate})
	if err != nil || res.Agent.ResourceGroupID != other {
		t.Fatalf("Move = %+v, %v", res, err)
	}
	if _, err := e.store.Move(e.user, agent.MoveInput{ID: a.ID, ResourceGroupID: e.group, Policy: agent.PolicyTerminate}); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("Move by a user = %v, want Forbidden", err)
	}
	if _, err := e.store.Move(e.admin, agent.MoveInput{ID: a.ID, ResourceGroupID: e.group, Policy: agent.PolicyReschedule}); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("Move with RESCHEDULE = %v, want InvalidInput", err)
	}
	// The group of an agent with a node label value follows the label of its node.
	if _, err := e.pool.Exec(t.Context(), `UPDATE agents SET node_label_value = 'pool-a' WHERE id = $1`, a.ID.UUID()); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Move(e.admin, agent.MoveInput{ID: a.ID, ResourceGroupID: e.group, Policy: agent.PolicyTerminate, Force: true}); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("Move of an agent with a node label value = %v, want Conflict", err)
	}
}

func TestSearchAggregateAndStatusFilter(t *testing.T) {
	e := newEnv(t)
	for _, n := range []string{"a-1", "a-2"} {
		if _, err := e.reporter.Report(t.Context(), report(n, epoch())); err != nil {
			t.Fatal(err)
		}
	}
	lost := agent.StatusLost
	if _, err := e.pool.Exec(t.Context(), `UPDATE runtime_objects SET observed_state = 'lost' WHERE external_id = 'a-2'`); err != nil {
		t.Fatal(err)
	}
	res, err := e.store.GlobalSearch(e.admin, agent.SearchInput{Filter: agent.Filter{Status: &query.EnumFilter[agent.Status]{Equals: &lost}}})
	if err != nil || res.Total != 1 || res.Items[0].Name != "a-2" {
		t.Fatalf("lost agents = %+v, %v", res, err)
	}
	agg, err := e.store.GlobalAggregate(e.admin, agent.AggregateInput{GroupBy: []query.Group[agent.GroupField]{{Field: agent.GroupStatus}}})
	if err != nil || agg.Total.Count != 2 || len(agg.Groups) != 2 {
		t.Fatalf("GlobalAggregate = %+v, %v", agg, err)
	}
	scoped, err := e.store.ScopedSearch(e.admin, agent.Scope{ResourceGroups: []entity.ResourceGroupID{e.group}}, agent.SearchInput{})
	if err != nil || scoped.Total != 2 {
		t.Fatalf("ScopedSearch = %+v, %v", scoped, err)
	}
}

func TestResourcesOfAgents(t *testing.T) {
	e := newEnv(t)
	if _, err := e.reporter.Report(t.Context(), report("agent-1", epoch())); err != nil {
		t.Fatal(err)
	}
	a := e.agentByName(t, "agent-1")
	res, err := e.store.ResourceGlobalSearch(e.admin, agent.ResourceSearchInput{})
	if err != nil || res.Total != 1 || res.Items[0].SlotName != "cpu" || res.Items[0].Free != "4" {
		t.Fatalf("ResourceGlobalSearch = %+v, %v", res, err)
	}
	scoped, err := e.store.ResourceScopedSearch(e.admin, agent.ResourceScopedSearchInput{Agents: []entity.AgentID{a.ID}})
	if err != nil || scoped.Total != 1 {
		t.Fatalf("ResourceScopedSearch = %+v, %v", scoped, err)
	}
	agg, err := e.store.ResourceGlobalAggregate(e.admin, agent.ResourceAggregateInput{GroupBy: []query.Group[agent.ResourceGroupField]{{Field: agent.ResourceGroupSlotName}}})
	if err != nil || agg.Total.Count != 1 || len(agg.Groups) != 1 || agg.Groups[0].Keys[0].Text == nil || *agg.Groups[0].Keys[0].Text != "cpu" {
		t.Fatalf("ResourceGlobalAggregate = %+v, %v", agg, err)
	}
}

func TestOrderIndexes(t *testing.T) {
	pool := dbtest.ReadOnly(t)
	spec, orders := agentstore.SpecOf(buildStore(t, pool, rbacstore.Singletons{}))
	searchtest.CheckOrderIndexes(t, pool, spec, orders)
}

func TestResourceOrderIndexes(t *testing.T) {
	pool := dbtest.ReadOnly(t)
	spec, orders := agentstore.ResourceSpecOf(buildStore(t, pool, rbacstore.Singletons{}))
	searchtest.CheckOrderIndexes(t, pool, spec, orders)
}

// holdBy inserts an unfinished session of the default resource group that holds the agent: by a
// running kernel when kernel is set, else by a designation.
func (e *env) holdBy(t *testing.T, id entity.AgentID, kernel bool) uuid.UUID {
	t.Helper()
	session, group, k := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	err := pgx.BeginFunc(t.Context(), e.pool, func(tx pgx.Tx) error {
		stmts := []struct {
			sql  string
			args []any
		}{
			{`SET LOCAL session_replication_role = replica`, nil},
			{`INSERT INTO sessions (id, name, session_type, tier, cluster_size, resource_group_id, project_id, state, agent_selection_policy, handler_options, desired_state, state_changed_at, updated_at)
			  VALUES ($1, 'held', 'interactive', 0, 1, $2, $3, 'running', 'strict', '{}', 'running', now(), now())`, []any{session, e.group.UUID(), uuid.Must(uuid.NewV7())}},
		}
		if kernel {
			stmts = append(stmts,
				struct {
					sql  string
					args []any
				}{`INSERT INTO kernel_groups (id, session_id, role, replica_count) VALUES ($1, $2, 'main', 1)`, []any{group, session}},
				struct {
					sql  string
					args []any
				}{`INSERT INTO kernels (id, session_id, kernel_group_id, agent_id, cluster_idx, local_rank, cluster_hostname, state, is_current, state_changed_at, updated_at)
				   VALUES ($1, $2, $3, $4, 1, 0, 'main1', 'running', true, now(), now())`, []any{k, session, group, id.UUID()}})
		} else {
			stmts = append(stmts, struct {
				sql  string
				args []any
			}{`INSERT INTO session_agent_relations (session_id, agent_id) VALUES ($1, $2)`, []any{session, id.UUID()}})
		}
		for _, st := range stmts {
			if _, err := tx.Exec(t.Context(), st.sql, st.args...); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return session
}

func TestMoveRefusesAgentHeldBySessions(t *testing.T) {
	for name, kernel := range map[string]bool{"kernel": true, "designation": false} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			other := e.resourceGroup(t, "other", false)
			if _, err := e.reporter.Report(t.Context(), report("agent-1", epoch())); err != nil {
				t.Fatal(err)
			}
			a := e.agentByName(t, "agent-1")
			session := e.holdBy(t, a.ID, kernel)
			if _, err := e.store.Move(e.admin, agent.MoveInput{ID: a.ID, ResourceGroupID: other, Policy: agent.PolicyTerminate}); !errors.Is(err, errcode.Conflict) {
				t.Fatalf("Move of a held agent = %v, want Conflict", err)
			}
			res, err := e.store.Move(e.admin, agent.MoveInput{ID: a.ID, ResourceGroupID: other, Policy: agent.PolicyTerminate, Force: true})
			if err != nil || len(res.TerminatingSessionIDs) != 1 || res.TerminatingSessionIDs[0] != session {
				t.Fatalf("forced Move = %+v, %v, want session %v terminating", res, err, session)
			}
		})
	}
}

func TestPurgeRefusesRestartingAndKernelHeldAgents(t *testing.T) {
	e := newEnv(t)
	if _, err := e.reporter.Report(t.Context(), report("agent-1", epoch())); err != nil {
		t.Fatal(err)
	}
	a := e.agentByName(t, "agent-1")
	set := func(state string) {
		t.Helper()
		if _, err := e.pool.Exec(t.Context(), `UPDATE runtime_objects SET observed_state = $2 WHERE target_id = $1`, a.ID.UUID(), state); err != nil {
			t.Fatal(err)
		}
	}
	set("restarting")
	if _, err := e.store.Purge(e.admin, a.ID); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("Purge of a RESTARTING agent = %v, want Conflict", err)
	}
	set("lost")
	e.holdBy(t, a.ID, true)
	if _, err := e.store.Purge(e.admin, a.ID); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("Purge of an agent kernels refer to = %v, want Conflict", err)
	}
}

func TestReportAfterMarkLostMakesTheAgentAlive(t *testing.T) {
	e := newEnv(t)
	if _, err := e.reporter.Report(t.Context(), report("agent-1", epoch())); err != nil {
		t.Fatal(err)
	}
	n, err := e.reporter.MarkLost(t.Context(), epoch().Add(time.Hour), 10)
	if err != nil || n != 1 {
		t.Fatalf("MarkLost = %d, %v, want 1", n, err)
	}
	if got := e.agentByName(t, "agent-1"); got.Status != agent.StatusLost {
		t.Fatalf("status = %s, want lost", got.Status)
	}
	res, err := e.reporter.Report(t.Context(), report("agent-1", epoch().Add(time.Minute)))
	if err != nil || !res.Applied || !res.StatusChanged {
		t.Fatalf("report after MarkLost = %+v, %v", res, err)
	}
	if got := e.agentByName(t, "agent-1"); got.Status != agent.StatusAlive {
		t.Fatalf("status = %s, want alive", got.Status)
	}
}

func TestReportNamesNoGroupGoesToTheDefaultGroup(t *testing.T) {
	e := newEnv(t)
	if _, err := e.reporter.Report(t.Context(), report("agent-1", epoch())); err != nil {
		t.Fatal(err)
	}
	if got := e.agentByName(t, "agent-1"); got.ResourceGroupID != e.group {
		t.Fatalf("group = %v, want the default %v", got.ResourceGroupID, e.group)
	}
	if _, err := e.pool.Exec(t.Context(), `UPDATE resource_groups SET is_default = false`); err != nil {
		t.Fatal(err)
	}
	if _, err := e.reporter.Report(t.Context(), report("agent-2", epoch())); !errors.Is(err, errcode.NotFound) {
		t.Fatalf("report with no default group = %v, want NotFound", err)
	}
}

// TestResourceParentFilters covers the three shapes of the agent ids the parent filters select:
// a group with a status, a status alone, and schedulable alone.
func TestResourceParentFilters(t *testing.T) {
	e := newEnv(t)
	other := e.resourceGroup(t, "other", false)
	for _, n := range []string{"a-1", "a-2", "a-3"} {
		if _, err := e.reporter.Report(t.Context(), report(n, epoch())); err != nil {
			t.Fatal(err)
		}
	}
	for _, sql := range []string{
		`UPDATE agents SET resource_group_id = '` + other.UUID().String() + `' WHERE name = 'a-2'`,
		`UPDATE agents SET schedulable = false WHERE name = 'a-3'`,
		`UPDATE runtime_objects SET observed_state = 'lost' WHERE external_id IN ('a-2', 'a-3')`,
	} {
		if _, err := e.pool.Exec(t.Context(), sql); err != nil {
			t.Fatal(err)
		}
	}
	names := func(f agent.ResourceFilter) []string {
		t.Helper()
		res, err := e.store.ResourceGlobalSearch(e.admin, agent.ResourceSearchInput{Filter: f})
		if err != nil {
			t.Fatalf("ResourceGlobalSearch(%+v) = %v", f, err)
		}
		var out []string
		for _, it := range res.Items {
			out = append(out, e.agentName(t, it.AgentID))
		}
		slices.Sort(out)
		return out
	}
	group := e.group.UUID()
	alive, lost, no := agent.StatusAlive, agent.StatusLost, false
	cases := []struct {
		name string
		f    agent.ResourceFilter
		want []string
	}{
		{"group and status", agent.ResourceFilter{ResourceGroupID: &query.UUIDFilter{Equals: &group}, Status: &query.EnumFilter[agent.Status]{Equals: &alive}}, []string{"a-1"}},
		{"status only", agent.ResourceFilter{Status: &query.EnumFilter[agent.Status]{Equals: &lost}}, []string{"a-2", "a-3"}},
		{"schedulable only", agent.ResourceFilter{Schedulable: &no}, []string{"a-3"}},
	}
	for _, c := range cases {
		if got := names(c.f); !slices.Equal(got, c.want) {
			t.Errorf("%s = %v, want %v", c.name, got, c.want)
		}
	}
}

func (e *env) agentName(t *testing.T, id entity.AgentID) string {
	t.Helper()
	got, err := e.store.Get(e.admin, id)
	if err != nil {
		t.Fatal(err)
	}
	return got.Name
}

// A designation by a session of the group the agent moves to does not hold the agent.
func TestMoveIgnoresADesignationOfTheSameGroup(t *testing.T) {
	e := newEnv(t)
	other := e.resourceGroup(t, "other", false)
	if _, err := e.reporter.Report(t.Context(), report("agent-1", epoch())); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(t.Context(), `UPDATE agents SET resource_group_id = $1`, other.UUID()); err != nil {
		t.Fatal(err)
	}
	a := e.agentByName(t, "agent-1")
	e.holdBy(t, a.ID, false)
	res, err := e.store.Move(e.admin, agent.MoveInput{ID: a.ID, ResourceGroupID: e.group, Policy: agent.PolicyTerminate})
	if err != nil || len(res.ConflictingSessionIDs) != 0 {
		t.Fatalf("Move to the group of the session = %+v, %v, want no conflict", res, err)
	}
}

func TestSessionOrderIndexes(t *testing.T) {
	pool := dbtest.ReadOnly(t)
	spec, orders := agentstore.SessionSpecOf(buildStore(t, pool, rbacstore.Singletons{}))
	searchtest.CheckOrderIndexes(t, pool, spec, orders)
}

// The sessions of an agent are the sessions with a current kernel on it, and a user without the
// READ of the sessions in the scope of the agent is refused.
func TestSearchSessionsOfAnAgent(t *testing.T) {
	e := newEnv(t)
	for _, name := range []string{"agent-1", "agent-2"} {
		if _, err := e.reporter.Report(t.Context(), report(name, epoch())); err != nil {
			t.Fatal(err)
		}
	}
	a, b := e.agentByName(t, "agent-1"), e.agentByName(t, "agent-2")
	onA, onB := e.holdBy(t, a.ID, true), e.holdBy(t, b.ID, true)
	res, err := e.store.SearchSessions(e.admin, []entity.AgentID{a.ID}, session.SearchInput{})
	if err != nil || res.Total != 1 || res.Items[0].ID.UUID() != onA {
		t.Fatalf("SearchSessions(agent-1) = %+v, %v; want the session on agent-1", res, err)
	}
	res, err = e.store.SearchSessions(e.admin, []entity.AgentID{a.ID, b.ID}, session.SearchInput{})
	if err != nil || res.Total != 2 {
		t.Fatalf("SearchSessions(both) = %+v, %v; want 2", res, err)
	}
	state := session.State("running")
	res, err = e.store.SearchSessions(e.admin, []entity.AgentID{b.ID}, session.SearchInput{Filter: session.Filter{State: &query.EnumFilter[session.State]{Equals: &state}}})
	if err != nil || res.Total != 1 || res.Items[0].ID.UUID() != onB {
		t.Fatalf("SearchSessions(agent-2, running) = %+v, %v", res, err)
	}
	if _, err := e.store.SearchSessions(e.user, []entity.AgentID{a.ID}, session.SearchInput{}); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("SearchSessions by a user = %v, want Forbidden", err)
	}
	if _, err := e.store.SearchSessions(e.admin, nil, session.SearchInput{}); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("SearchSessions with no agent = %v, want InvalidInput", err)
	}
}

// The sessions of an agent are read under the permission graph: the agent and the sessions have
// their nodes, and the user holds the READ of the sessions through a role in the scope of the
// agent. Without that role the search is refused, and a session with no kernel on the agent is
// not listed.
func TestSearchSessionsOfAnAgentThroughTheGraph(t *testing.T) {
	e := newEnv(t)
	for _, name := range []string{"agent-1", "agent-2"} {
		if _, err := e.reporter.Report(t.Context(), report(name, epoch())); err != nil {
			t.Fatal(err)
		}
	}
	a, b := e.agentByName(t, "agent-1"), e.agentByName(t, "agent-2")
	f := sessionstoretest.NewFixture(t, e.pool)
	f.Provision(a.ID.Runtime())
	f.Provision(b.ID.Runtime())
	domain := f.Domain()
	project, user := f.Project(domain), f.User(domain)
	onA := f.Session(sessionstoretest.SessionSpec{Project: project, User: user, Group: e.group})
	onB := f.Session(sessionstoretest.SessionSpec{Project: project, User: user, Group: e.group})
	f.Kernel(sessionstoretest.KernelSpec{Session: onA, Agent: &a.ID})
	f.Kernel(sessionstoretest.KernelSpec{Session: onB, Agent: &b.ID})
	ctx := sessionstoretest.Actor(user, rbac.User)
	if _, err := e.store.SearchSessions(ctx, []entity.AgentID{a.ID}, session.SearchInput{}); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("SearchSessions without a role in the agent = %v, want Forbidden", err)
	}
	f.Grant(user, a.ID.Runtime(), entity.SessionKind{}.Type(), rbac.PermissionRead)
	res, err := e.store.SearchSessions(ctx, []entity.AgentID{a.ID}, session.SearchInput{})
	if err != nil || res.Total != 1 || res.Items[0].ID != onA {
		t.Fatalf("SearchSessions(agent-1) = %+v, %v; want the session on agent-1", res, err)
	}
	if _, err := e.store.SearchSessions(ctx, []entity.AgentID{a.ID, b.ID}, session.SearchInput{}); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("SearchSessions(both) with a role in one agent = %v, want Forbidden", err)
	}
}

// An agent is found by its kernels and by the sessions of its kernels.
func TestSearchAgentsByTheirKernelsAndSessions(t *testing.T) {
	e := newEnv(t)
	for _, name := range []string{"agent-1", "agent-2", "agent-3"} {
		if _, err := e.reporter.Report(t.Context(), report(name, epoch())); err != nil {
			t.Fatal(err)
		}
	}
	a, b := e.agentByName(t, "agent-1"), e.agentByName(t, "agent-2")
	onA, onB := e.holdBy(t, a.ID, true), e.holdBy(t, b.ID, true)
	names := func(f agent.Filter) []string {
		t.Helper()
		res, err := e.store.GlobalSearch(e.admin, agent.SearchInput{Filter: f})
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, it := range res.Items {
			out = append(out, it.Name)
		}
		slices.Sort(out)
		return out
	}
	running, none := "running", false
	cases := []struct {
		name string
		f    agent.Filter
		want []string
	}{
		{"kernels some of a session", agent.Filter{Kernels: &query.Relation[agent.KernelFilter]{
			Some: &agent.KernelFilter{SessionID: &query.UUIDFilter{Equals: &onA}}}}, []string{"agent-1"}},
		{"kernels some in a state", agent.Filter{Kernels: &query.Relation[agent.KernelFilter]{
			Some: &agent.KernelFilter{State: &query.EnumFilter[string]{Equals: &running}}}}, []string{"agent-1", "agent-2"}},
		{"kernels exists false", agent.Filter{Kernels: &query.Relation[agent.KernelFilter]{Exists: &none}}, []string{"agent-3"}},
		{"sessions some by id", agent.Filter{Sessions: &query.Relation[agent.SessionFilter]{
			Some: &agent.SessionFilter{EntityID: &query.UUIDFilter{Equals: &onB}}}}, []string{"agent-2"}},
		{"sessions some in a state", agent.Filter{Sessions: &query.Relation[agent.SessionFilter]{
			Some: &agent.SessionFilter{State: &query.EnumFilter[string]{Equals: &running}}}}, []string{"agent-1", "agent-2"}},
		{"sessions none by id", agent.Filter{Sessions: &query.Relation[agent.SessionFilter]{
			None: &agent.SessionFilter{EntityID: &query.UUIDFilter{Equals: &onB}}}}, []string{"agent-1", "agent-3"}},
		{"sessions exists false", agent.Filter{Sessions: &query.Relation[agent.SessionFilter]{Exists: &none}}, []string{"agent-3"}},
	}
	for _, c := range cases {
		if got := names(c.f); !slices.Equal(got, c.want) {
			t.Errorf("%s = %v, want %v", c.name, got, c.want)
		}
	}
}

// A scoped search reads the sessions and kernels of the relations only among those the caller may
// read: a session of another user never matches, and an agent whose only match is unreadable
// satisfies `every` and `none` as an agent with no session. A mode that names a state also reads
// the kernel of an earlier run (`earlier`, not current) of a readable session.
func TestScopedSearchRelationsReadOnlyReadableSessions(t *testing.T) {
	e := newEnv(t)
	for _, name := range []string{"agent-1", "agent-2", "agent-3"} {
		if _, err := e.reporter.Report(t.Context(), report(name, epoch())); err != nil {
			t.Fatal(err)
		}
	}
	a, b := e.agentByName(t, "agent-1"), e.agentByName(t, "agent-2")
	f := sessionstoretest.NewFixture(t, e.pool)
	f.Provision(a.ID.Runtime())
	f.Provision(b.ID.Runtime())
	domain := f.Domain()
	project, user := f.Project(domain), f.User(domain)
	onA := f.Session(sessionstoretest.SessionSpec{Project: project, User: user, Group: e.group})
	otherProject := f.Project(domain)
	onB := f.Session(sessionstoretest.SessionSpec{Project: otherProject, User: user, Group: e.group})
	f.Kernel(sessionstoretest.KernelSpec{Session: onA, Agent: &a.ID})
	f.Kernel(sessionstoretest.KernelSpec{Session: onB, Agent: &b.ID})
	// A session of the user's agent-1 whose only kernel is an earlier, terminated run.
	earlier := f.Session(sessionstoretest.SessionSpec{Project: project, User: user, Group: e.group})
	f.Kernel(sessionstoretest.KernelSpec{Session: earlier, Agent: &a.ID, State: "terminated", Earlier: true})
	// The user reads the agents of the group and the sessions of the first project: onA and the
	// earlier session. onB is in another project.
	f.Grant(user, e.group.Runtime(), entity.AgentKind{}.Type(), rbac.PermissionRead)
	f.Grant(user, project.Runtime(), entity.SessionKind{}.Type(), rbac.PermissionRead)
	ctx := sessionstoretest.Actor(user, rbac.User)
	scope := agent.Scope{ResourceGroups: []entity.ResourceGroupID{e.group}}
	names := func(ctx context.Context, f agent.Filter) []string {
		t.Helper()
		res, err := e.store.ScopedSearch(ctx, scope, agent.SearchInput{Filter: f})
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, it := range res.Items {
			out = append(out, it.Name)
		}
		slices.Sort(out)
		return out
	}
	idB := onB.UUID()
	sessionsOf := func(r query.Relation[agent.SessionFilter]) agent.Filter { return agent.Filter{Sessions: &r} }
	kernelsOf := func(r query.Relation[agent.KernelFilter]) agent.Filter { return agent.Filter{Kernels: &r} }
	onlyB := &agent.SessionFilter{EntityID: &query.UUIDFilter{Equals: &idB}}
	kernelOfB := &agent.KernelFilter{SessionID: &query.UUIDFilter{Equals: &idB}}
	none := false
	idEarlier, terminated := earlier.UUID(), "terminated"
	earlierKernel := &agent.KernelFilter{SessionID: &query.UUIDFilter{Equals: &idEarlier}}
	earlierTerminated := &agent.KernelFilter{SessionID: &query.UUIDFilter{Equals: &idEarlier}, State: &query.EnumFilter[string]{Equals: &terminated}}
	cases := []struct {
		name        string
		f           agent.Filter
		admin, user []string
	}{
		{"kernels some naming the terminated state", kernelsOf(query.Relation[agent.KernelFilter]{Some: earlierTerminated}), []string{"agent-1"}, []string{"agent-1"}},
		{"kernels some of an earlier kernel without a state", kernelsOf(query.Relation[agent.KernelFilter]{Some: earlierKernel}), nil, nil},
		{"sessions some", sessionsOf(query.Relation[agent.SessionFilter]{Some: onlyB}), []string{"agent-2"}, nil},
		{"sessions none", sessionsOf(query.Relation[agent.SessionFilter]{None: onlyB}), []string{"agent-1", "agent-3"}, []string{"agent-1", "agent-2", "agent-3"}},
		{"sessions every", sessionsOf(query.Relation[agent.SessionFilter]{Every: onlyB}), []string{"agent-2", "agent-3"}, []string{"agent-2", "agent-3"}},
		{"sessions exists false", sessionsOf(query.Relation[agent.SessionFilter]{Exists: &none}), []string{"agent-3"}, []string{"agent-2", "agent-3"}},
		{"kernels some", kernelsOf(query.Relation[agent.KernelFilter]{Some: kernelOfB}), []string{"agent-2"}, nil},
		{"kernels every", kernelsOf(query.Relation[agent.KernelFilter]{Every: kernelOfB}), []string{"agent-2", "agent-3"}, []string{"agent-2", "agent-3"}},
	}
	for _, c := range cases {
		if got := names(e.admin, c.f); !slices.Equal(got, c.admin) {
			t.Errorf("%s as a superadmin = %v, want %v", c.name, got, c.admin)
		}
		if got := names(ctx, c.f); !slices.Equal(got, c.user) {
			t.Errorf("%s as the user = %v, want %v", c.name, got, c.user)
		}
	}
}

// Each of some, every and none that names no state reads the current kernels only, and a mode
// that names a state reads every kernel, whatever the other modes do.
func TestKernelRelationDefaultsTheStateForEachMode(t *testing.T) {
	e := newEnv(t)
	if _, err := e.reporter.Report(t.Context(), report("agent-1", epoch())); err != nil {
		t.Fatal(err)
	}
	a := e.agentByName(t, "agent-1")
	old := e.holdBy(t, a.ID, true)
	if _, err := e.pool.Exec(t.Context(), `UPDATE kernels SET is_current = false, state = 'terminated', terminated_at = now() WHERE session_id = $1`, old); err != nil {
		t.Fatal(err)
	}
	count := func(r query.Relation[agent.KernelFilter]) int {
		t.Helper()
		res, err := e.store.GlobalSearch(e.admin, agent.SearchInput{Filter: agent.Filter{Kernels: &r}})
		if err != nil {
			t.Fatal(err)
		}
		return len(res.Items)
	}
	terminated := "terminated"
	ofOld := &agent.KernelFilter{SessionID: &query.UUIDFilter{Equals: &old}}
	inState := &agent.KernelFilter{State: &query.EnumFilter[string]{Equals: &terminated}}
	yes := true
	cases := []struct {
		name string
		r    query.Relation[agent.KernelFilter]
		want int
	}{
		{"some without a state skips the old kernel", query.Relation[agent.KernelFilter]{Some: ofOld}, 0},
		{"some with a state reads it", query.Relation[agent.KernelFilter]{Some: inState}, 1},
		{"exists skips it", query.Relation[agent.KernelFilter]{Exists: &yes}, 0},
		{"none without a state skips it while some with a state reads it", query.Relation[agent.KernelFilter]{Some: inState, None: ofOld}, 1},
		{"every without a state skips it", query.Relation[agent.KernelFilter]{Every: &agent.KernelFilter{SessionID: &query.UUIDFilter{NotEquals: &old}}}, 1},
	}
	for _, c := range cases {
		if got := count(c.r); got != c.want {
			t.Errorf("%s = %d agents, want %d", c.name, got, c.want)
		}
	}
}

// The list of the agents under resource groups has no scope to decide the sessions, so it
// refuses the sessions and kernels filter.
func TestListUnderGroupsRefusesRelationFilters(t *testing.T) {
	e := newEnv(t)
	yes := true
	sessions := &query.Relation[agent.SessionFilter]{Exists: &yes}
	kernels := &query.Relation[agent.KernelFilter]{Exists: &yes}
	for name, f := range map[string]agent.Filter{
		"sessions": {Sessions: sessions},
		"kernels":  {Kernels: kernels},
		"nested":   {Or: []agent.Filter{{Schedulable: &yes}, {Not: []agent.Filter{{Sessions: sessions}}}}},
	} {
		got, err := e.store.ListUnderGroups(e.admin, agent.GroupListInput{
			Groups:      []entity.ResourceGroupID{e.group},
			SearchInput: agent.SearchInput{Filter: f},
		})
		if !errors.Is(err, errcode.InvalidInput) || got != nil {
			t.Errorf("%s: ListUnderGroups = %v, %v, want no result and InvalidInput", name, got, err)
		}
	}
}
