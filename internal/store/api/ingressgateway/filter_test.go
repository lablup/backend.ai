package ingressgatewaystore

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgatewaygroupid "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/ingressgateway"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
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
	registry, err := ingressgateway.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(nil, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), rbacstore.Singletons{}), Audit: noAudit{}, Positions: writepos.New()},
		Graph:    graph.New(),
		Registry: registry,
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
	searchtest.CheckFilterColumns(t, s.spec, s.filters, map[string]searchtest.FilterCase[ingressgateway.Filter]{
		"IngressGatewayGroupID": {
			Filter: ingressgateway.Filter{IngressGatewayGroupID: &query.UUIDFilter{Equals: &group}},
			Want:   search.Eq(schema.IngressGatewaysIngressGatewayGroupID, entity.NewID[ingressgatewaygroupid.Kind](group)),
		},
		"ExecutionEnvironmentID": {
			Filter: ingressgateway.Filter{ExecutionEnvironmentID: &query.UUIDFilter{Equals: &cluster}},
			Want:   search.Eq(schema.IngressGatewaysExecutionEnvironmentID, entity.NewID[entity.ExecutionEnvironmentKind](cluster)),
		},
		"GatewayName": {
			Filter: ingressgateway.Filter{GatewayName: &query.StringFilter{NotEquals: &name}},
			Want:   search.MatchNullable(schema.IngressGatewaysGatewayName, query.StringFilter{NotEquals: &name}),
		},
		"CreatedAt": {
			Filter: ingressgateway.Filter{CreatedAt: &query.TimeFilter{After: &at}},
			Want:   search.Time(schema.IngressGatewaysCreatedAt, query.TimeFilter{After: &at}),
		},
	})
}

func TestOrdersAreServedByAnIndex(t *testing.T) {
	t.Parallel()
	s := searchStore(t)
	searchtest.CheckOrderIndexes(t, dbtest.ReadOnly(t), s.spec, s.orders)
}
