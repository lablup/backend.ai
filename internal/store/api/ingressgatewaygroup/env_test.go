package ingressgatewaygroupstore_test

import (
	"context"
	"net/netip"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgatewaygroupid "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	ingressgatewaygroupstore "github.com/lablup/backend.ai/internal/store/api/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// auditTargets keeps the targets of the last entry.
type auditTargets struct {
	mu   sync.Mutex
	last []entity.RuntimeID
}

func (a *auditTargets) Record(_ context.Context, _ pgx.Tx, e audit.Entry) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.last = e.Targets
	return nil
}

type env struct {
	pool  *pgxpool.Pool
	store *ingressgatewaygroupstore.Store
	audit *auditTargets
	admin context.Context
}

func userCtx(id entity.UserID, role rbac.SystemRole) context.Context {
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	u := requestctx.ActorUser{ID: id, Role: role}
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

// newEnv builds the store on a test database; the test is skipped under -short.
func newEnv(t *testing.T) *env {
	t.Helper()
	pool := dbtest.New(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	rec := &auditTargets{}
	store, err := ingressgatewaygroupstore.New(ingressgatewaygroupstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: rec, Positions: writepos.New()},
		Graph:    graph.New(),
	})
	if err != nil {
		t.Fatal(err)
	}
	admin := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	return &env{pool: pool, store: store, audit: rec, admin: userCtx(admin, rbac.Superadmin)}
}

// input is a valid input of an authenticated group.
func input(name string) ingressgatewaygroup.CreateInput {
	return ingressgatewaygroup.CreateInput{Name: name, Purpose: ingressgatewaygroup.PurposeAuthenticated, Network: ingressgatewaygroup.NetworkExternal}
}

// count is the result of a query that selects one number.
func (e *env) count(t *testing.T, sql string) int {
	t.Helper()
	var n int
	if err := e.pool.QueryRow(t.Context(), sql).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// defaults is the names of the default groups of the authenticated purpose.
func (e *env) defaults(t *testing.T) []string {
	t.Helper()
	rows, err := e.pool.Query(t.Context(), `SELECT name FROM ingress_gateway_groups WHERE is_default AND purpose = 'authenticated'`)
	if err != nil {
		t.Fatal(err)
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return names
}

// allow is the relation that lets holder, a domain or a project, use group. The tests of the
// reads write it as a relation of the row package.
type allow struct {
	group  ingressgatewaygroupid.IngressGatewayGroupID
	holder entity.RuntimeID
}

func (a allow) InsertRelation(ctx context.Context, tx pgx.Tx) (bool, error) {
	_, err := tx.Exec(ctx, `INSERT INTO entity_ingress_gateway_group_relations (ingress_gateway_group_id, entity_type, entity_id) VALUES ($1, $2, $3)`,
		a.group.UUID(), string(a.holder.Type), a.holder.UUID)
	return err == nil, err
}

func (a allow) Pair() row.Pair { return row.Pair{Scope: a.holder, Target: a.group.Runtime()} }

func (allow) Preconditions() []row.Precondition { return nil }

func (e *env) allow(t *testing.T, a allow) {
	t.Helper()
	err := dbtest.InTx(t, e.pool, func(tx pgx.Tx) error {
		_, err := row.CreateRelation(t.Context(), graph.New(), tx, a)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}
