package kernelstore

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/kernel"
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

// env is a store over one session with a current and an earlier kernel on two agents. The rows
// are real rows with their nodes in the permission graph.
type env struct {
	pool  *pgxpool.Pool
	store *Store
	user  context.Context
	admin context.Context
	// agentA runs the current kernel; agentB, which the user may not read, the earlier one.
	agentA, agentB entity.AgentID
	current, old   uuid.UUID
}

func newEnv(t *testing.T) *env {
	t.Helper()
	pool := dbtest.New(t)
	f := sessionstoretest.NewFixture(t, pool)
	domain := f.Domain()
	project, user, group := f.Project(domain), f.User(domain), f.Group("kernels")
	e := &env{pool: pool, agentA: f.Agent(group), agentB: f.Agent(group)}
	session := f.Session(sessionstoretest.SessionSpec{Project: project, User: user, Group: group})
	e.current, _ = f.Kernel(sessionstoretest.KernelSpec{Session: session, Agent: &e.agentA})
	e.old, _ = f.Kernel(sessionstoretest.KernelSpec{Session: session, Agent: &e.agentB, State: "terminated", Earlier: true})
	f.Grant(user, e.agentA.Runtime(), entity.SessionKind{}.Type(), rbac.PermissionRead)
	s, err := New(Deps{Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: f.Gate(), Audit: noAudit{}, Positions: writepos.New()}})
	if err != nil {
		t.Fatal(err)
	}
	e.store = s
	e.user = sessionstoretest.Actor(user, rbac.User)
	e.admin = sessionstoretest.Actor(user, rbac.Superadmin)
	return e
}

func TestNewBuildsTheSearchSpec(t *testing.T) {
	if _, err := New(Deps{Pipeline: pipeline.Env{
		Pools: db.NewPools(nil, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), rbacstore.Singletons{}),
		Audit: noAudit{}, Positions: writepos.New(),
	}}); err != nil {
		t.Fatal(err)
	}
}

// A search with no condition on the state returns the current kernels; a condition on the state
// returns the earlier kernels too.
func TestSearchReturnsCurrentKernelsUnlessTheStateIsNamed(t *testing.T) {
	e := newEnv(t)
	res, err := e.store.Search(e.admin, kernel.SearchInput{})
	if err != nil || res.Total != 1 || res.Items[0].ID.UUID() != e.current || res.Items[0].ClusterRole != "main" {
		t.Fatalf("Search = %+v, %v; want the current kernel", res, err)
	}
	terminated := "terminated"
	res, err = e.store.Search(e.admin, kernel.SearchInput{Filter: kernel.Filter{State: &query.EnumFilter[string]{Equals: &terminated}}})
	if err != nil || res.Total != 1 || res.Items[0].ID.UUID() != e.old {
		t.Fatalf("Search state = terminated: %+v, %v; want the earlier kernel", res, err)
	}
	running := "running"
	res, err = e.store.Search(e.admin, kernel.SearchInput{Filter: kernel.Filter{Or: []kernel.Filter{
		{State: &query.EnumFilter[string]{Equals: &terminated}}, {State: &query.EnumFilter[string]{Equals: &running}},
	}}})
	if err != nil || res.Total != 2 {
		t.Fatalf("Search state = terminated or running: %+v, %v; want both", res, err)
	}
}

func TestSearchFilters(t *testing.T) {
	e := newEnv(t)
	id := e.agentA.UUID()
	res, err := e.store.Search(e.admin, kernel.SearchInput{Filter: kernel.Filter{AgentID: &query.UUIDFilter{Equals: &id}}})
	if err != nil || res.Total != 1 || res.Items[0].ID.UUID() != e.current {
		t.Fatalf("Search by agent = %+v, %v", res, err)
	}
	res, err = e.store.Search(e.admin, kernel.SearchInput{Filter: kernel.Filter{Not: []kernel.Filter{{AgentID: &query.UUIDFilter{Equals: &id}}}}})
	if err != nil || res.Total != 0 {
		t.Fatalf("Search not agent A = %+v, %v; want none of the current kernels", res, err)
	}
}

// The global search is for a superadmin; a user reads the kernels of the agents it holds the
// READ of the sessions in.
func TestSearchIsGated(t *testing.T) {
	e := newEnv(t)
	if _, err := e.store.Search(e.user, kernel.SearchInput{}); err == nil {
		t.Fatal("Search by a user with no global grant succeeded")
	}
	res, err := e.store.SearchOfAgent(e.user, []entity.AgentID{e.agentA}, kernel.SearchInput{})
	if err != nil || res.Total != 1 || res.Items[0].ID.UUID() != e.current {
		t.Fatalf("SearchOfAgent = %+v, %v; want the kernel of agent A", res, err)
	}
	if _, err := e.store.SearchOfAgent(e.user, []entity.AgentID{e.agentB}, kernel.SearchInput{}); err == nil {
		t.Fatal("SearchOfAgent of an agent the user may not read succeeded")
	}
}

func TestOrdersUseAnIndex(t *testing.T) {
	e := newEnv(t)
	spec, orders := SpecOf(e.store)
	searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
}

func TestNewRequiresTheValuesOfTheEnv(t *testing.T) {
	full := pipeline.Env{
		Pools:     db.NewPools(nil, nil, nil, ""),
		Gate:      rbacstore.NewGate(rbacstore.NewReader(), rbacstore.Singletons{}),
		Audit:     noAudit{},
		Positions: writepos.New(),
	}
	for name, drop := range map[string]func(*pipeline.Env){
		"Pools":     func(e *pipeline.Env) { e.Pools = nil },
		"Gate":      func(e *pipeline.Env) { e.Gate = nil },
		"Audit":     func(e *pipeline.Env) { e.Audit = nil },
		"Positions": func(e *pipeline.Env) { e.Positions = nil },
	} {
		env := full
		drop(&env)
		if _, err := New(Deps{Pipeline: env}); err == nil || !strings.Contains(err.Error(), name+" is required") {
			t.Errorf("no %s: New = %v, want the error that it is required", name, err)
		}
	}
	if _, err := New(Deps{Pipeline: full}); err != nil {
		t.Errorf("complete env: %v", err)
	}
}
