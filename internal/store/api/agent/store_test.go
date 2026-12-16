package agentstore_test

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	agentstore "github.com/lablup/backend.ai/internal/store/api/agent"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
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
	ids, err := e.store.InstalledImages(e.admin, got.ID)
	if err != nil || len(ids) != 1 || ids[0] != second {
		t.Fatalf("InstalledImages = %v, %v, want [%v]", ids, err, second)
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
	e := newEnv(t)
	spec, orders := agentstore.SpecOf(e.store)
	searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
}
