package ingressstore

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgroupid "github.com/lablup/backend.ai/internal/domain/entity/ingressgroup"
	"github.com/lablup/backend.ai/internal/domain/ingress"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

type noAudit struct{}

func (noAudit) Record(context.Context, pgx.Tx, audit.Entry) error { return nil }

func searchStore(t *testing.T) *Store {
	t.Helper()
	registry, err := ingress.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(Deps{
		Pools: db.NewPools(nil, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), rbacstore.Singletons{}),
		Audit: noAudit{}, Graph: graph.New(), Positions: writepos.New(), Registry: registry,
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestFilterColumns(t *testing.T) {
	s := searchStore(t)
	group, cluster := uuid.MustParse("00000000-0000-0000-0000-000000000001"), uuid.MustParse("00000000-0000-0000-0000-000000000002")
	name, at := "gw", time.Unix(0, 0)
	searchtest.CheckFilterColumns(t, s.spec, s.filters, map[string]searchtest.FilterCase[ingress.Filter]{
		"IngressGroupID": {
			Filter: ingress.Filter{IngressGroupID: &query.UUIDFilter{Equals: &group}},
			Want:   search.Eq(schema.IngressesIngressGroupID, entity.NewID[ingressgroupid.Kind](group)),
		},
		"ExecutionEnvironmentID": {
			Filter: ingress.Filter{ExecutionEnvironmentID: &query.UUIDFilter{Equals: &cluster}},
			Want:   search.Eq(schema.IngressesExecutionEnvironmentID, entity.NewID[entity.ExecutionEnvironmentKind](cluster)),
		},
		"GatewayName": {
			Filter: ingress.Filter{GatewayName: &query.StringFilter{NotEquals: &name}},
			Want:   search.MatchNullable(schema.IngressesGatewayName, query.StringFilter{NotEquals: &name}),
		},
		"CreatedAt": {
			Filter: ingress.Filter{CreatedAt: &query.TimeFilter{After: &at}},
			Want:   search.Time(schema.IngressesCreatedAt, query.TimeFilter{After: &at}),
		},
	})
}

func TestOrdersAreServedByAnIndex(t *testing.T) {
	t.Parallel()
	s := searchStore(t)
	searchtest.CheckOrderIndexes(t, dbtest.ReadOnly(t), s.spec, s.orders)
}
