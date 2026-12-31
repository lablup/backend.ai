package ingressfrontendstore

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/plan"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

func newUnconnected(t *testing.T) *Store {
	t.Helper()
	s, err := New(Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(nil, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), rbacstore.Singletons{}), Audit: noAudit{}, Positions: writepos.New()},
		Wakeup:   &wakeups{},
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestIngressFilterColumns(t *testing.T) {
	s := newUnconnected(t)
	name, port, at := "app", int64(8000), time.Unix(0, 0)
	entityType := "session"
	searchtest.CheckFilterColumns(t, s.ingressSpec, s.ingressFilters, map[string]searchtest.FilterCase[ingressfrontend.IngressFilter]{
		"TargetEntityType": {
			Filter: ingressfrontend.IngressFilter{TargetEntityType: &query.StringFilter{Equals: &entityType}},
			Want:   search.Match(schema.IngressesEntityType, query.StringFilter{Equals: &entityType}),
		},
		"AppName": {
			Filter: ingressfrontend.IngressFilter{AppName: &query.StringFilter{NotEquals: &name}},
			Want:   ofBackend(search.MatchNullable(schema.IngressBackendsAppName, query.StringFilter{NotEquals: &name})),
		},
		"TargetPort": {
			Filter: ingressfrontend.IngressFilter{TargetPort: &query.IntFilter{NotEquals: &port}},
			Want:   ofBackend(search.IntNullable(schema.IngressBackendsPort, query.IntFilter{NotEquals: &port})),
		},
		"CreatedAt": {
			Filter: ingressfrontend.IngressFilter{CreatedAt: &query.TimeFilter{After: &at}},
			Want:   search.Time(schema.IngressesCreatedAt, query.TimeFilter{After: &at}),
		},
	})
}

// TestIngressSearchPlan checks that an index serves every table of the statements of the ingress
// searches: with sequential scans turned off their plans have none.
func TestIngressSearchPlan(t *testing.T) {
	s := newUnconnected(t)
	pool := dbtest.ReadOnly(t)
	name, port, at := "app", int64(8000), time.Unix(0, 0)
	entityType := "session"
	parents := map[string]search.Cond{
		"all": {},
		"project": search.And(
			ownedByProject(entity.NewID[entity.ProjectKind](uuid.Must(uuid.NewV7()))),
			readableIngress(entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))),
		),
		"deployment": search.And(
			ofTarget(entity.NewID[entity.DeploymentKind](uuid.Must(uuid.NewV7())).Runtime()),
			readableIngress(entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))),
		),
	}
	filters := map[string]ingressfrontend.IngressFilter{
		"none":               {},
		"target entity type": {TargetEntityType: &query.StringFilter{Equals: &entityType}},
		"app name":           {AppName: &query.StringFilter{Equals: &name}},
		"target port":        {TargetPort: &query.IntFilter{Equals: &port}},
		"created at":         {CreatedAt: &query.TimeFilter{After: &at}},
	}
	for parent, where := range parents {
		for filter, f := range filters {
			for _, dir := range []query.Direction{query.Asc, query.Desc} {
				order, err := search.Resolve(s.ingressSpec, s.ingressOrders, []query.Order[ingressfrontend.IngressOrderField]{{Field: ingressfrontend.IngressOrderCreatedAt, Direction: dir}})
				if err != nil {
					t.Fatal(err)
				}
				stmt, err := s.ingressSpec.Statement(search.Query{
					Where: search.And(s.ingressFilters.Cond(f), where), Order: order, Columns: []schema.AnyCol{schema.IngressesID},
				})
				if err != nil {
					t.Fatal(err)
				}
				if scanned := seqScans(t, pool, stmt); len(scanned) != 0 {
					t.Errorf("%s, %s, direction %d has a Seq Scan on %v:\n%s", parent, filter, dir, scanned, stmt.SQL)
				}
			}
		}
	}
}

// seqScans are the tables the plan of the statement scans sequentially with sequential scans off.
func seqScans(t *testing.T, pool *pgxpool.Pool, stmt search.Statement) []string {
	t.Helper()
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	if _, err := tx.Exec(t.Context(), "SET LOCAL enable_seqscan = off"); err != nil {
		t.Fatal(err)
	}
	var raw []byte
	if err := tx.QueryRow(t.Context(), "EXPLAIN (FORMAT JSON) "+stmt.SQL, stmt.Args...).Scan(&raw); err != nil {
		t.Fatalf("explain: %v\n%s", err, stmt.SQL)
	}
	scanned, err := plan.SeqScans(raw)
	if err != nil {
		t.Fatal(err)
	}
	return scanned
}
