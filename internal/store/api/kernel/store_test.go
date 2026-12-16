package kernelstore

import (
	"context"
	"net/netip"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/kernel"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

type noAudit struct{}

func (noAudit) Record(context.Context, pgx.Tx, audit.Entry) error { return nil }

// scopeGrants gives READ on the sessions in the scopes it names.
type scopeGrants struct {
	governed map[entity.RuntimeID]rbac.Permission
}

func (scopeGrants) Owned(_ context.Context, _ pgx.Tx, _ requestctx.ActorUser, ids []entity.RuntimeID) (map[entity.RuntimeID]rbac.Permission, error) {
	return make(map[entity.RuntimeID]rbac.Permission, len(ids)), nil
}

func (g scopeGrants) Governed(_ context.Context, _ pgx.Tx, _ requestctx.ActorUser, q rbacstore.ScopeQuery) (map[entity.RuntimeID]rbac.Permission, error) {
	out := make(map[entity.RuntimeID]rbac.Permission, len(q.Scopes))
	for _, sc := range q.Scopes {
		out[sc] = g.governed[sc]
	}
	return out, nil
}

// env is a store over one session with a current and an earlier kernel on two agents.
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
	e := &env{
		pool:    pool,
		agentA:  entity.NewID[entity.AgentKind](uuid.Must(uuid.NewV7())),
		agentB:  entity.NewID[entity.AgentKind](uuid.Must(uuid.NewV7())),
		current: uuid.Must(uuid.NewV7()), old: uuid.Must(uuid.NewV7()),
	}
	session, group := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	err := pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
		for _, st := range []struct {
			sql  string
			args []any
		}{
			{`SET LOCAL session_replication_role = replica`, nil},
			{`INSERT INTO sessions (id, name, session_type, tier, cluster_size, resource_group_id, project_id, state, agent_selection_policy, handler_options, desired_state, state_changed_at, updated_at)
			  VALUES ($1, gen_random_uuid()::text, 'interactive', 0, 1, $2, $2, 'running', 'strict', '{}', 'running', now(), now())`, []any{session, uuid.Must(uuid.NewV7())}},
			{`INSERT INTO kernel_groups (id, session_id, role, replica_count) VALUES ($1, $2, 'main', 1)`, []any{group, session}},
			{`INSERT INTO kernels (id, session_id, kernel_group_id, agent_id, cluster_idx, local_rank, cluster_hostname, state, is_current, state_changed_at, updated_at)
			  VALUES ($1, $2, $3, $4, 1, 0, 'main1', 'running', true, now(), now())`, []any{e.current, session, group, e.agentA.UUID()}},
			{`INSERT INTO kernels (id, session_id, kernel_group_id, agent_id, cluster_idx, local_rank, cluster_hostname, state, is_current, state_changed_at, updated_at)
			  VALUES ($1, $2, $3, $4, 1, 0, 'main1', 'terminated', false, now(), now())`, []any{e.old, session, group, e.agentB.UUID()}},
		} {
			if _, err := tx.Exec(t.Context(), st.sql, st.args...); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	global := entity.RuntimeID{Type: rbacstore.GlobalType, UUID: uuid.Must(uuid.NewV7())}
	grants := scopeGrants{governed: map[entity.RuntimeID]rbac.Permission{e.agentA.Runtime(): rbac.PermissionRead}}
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

func TestNewBuildsTheSearchSpec(t *testing.T) {
	if _, err := New(Deps{
		Pools: db.NewPools(nil, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), rbacstore.Singletons{}),
		Audit: noAudit{}, Positions: writepos.New(),
	}); err != nil {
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
