package ingressgatewaygroupstore

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgatewaygroupid "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/ingressgatewaygroup"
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
	s, err := New(Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(nil, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), rbacstore.Singletons{}), Audit: noAudit{}, Positions: writepos.New()},
		Graph:    graph.New(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestFilterColumns(t *testing.T) {
	s := searchStore(t)
	name, isDefault, at := "web", true, time.Unix(0, 0)
	purpose := ingressgatewaygroup.PurposePublic
	searchtest.CheckFilterColumns(t, s.spec, s.filters, map[string]searchtest.FilterCase[ingressgatewaygroup.Filter]{
		"Name": {
			Filter: ingressgatewaygroup.Filter{Name: &query.StringFilter{Equals: &name}},
			Want:   search.Match(schema.IngressGatewayGroupsName, query.StringFilter{Equals: &name}),
		},
		"Purpose": {
			Filter: ingressgatewaygroup.Filter{Purpose: &query.EnumFilter[ingressgatewaygroup.Purpose]{Equals: &purpose}},
			Want:   search.Eq(schema.IngressGatewayGroupsPurpose, string(purpose)),
		},
		"IsDefault": {
			Filter: ingressgatewaygroup.Filter{IsDefault: &isDefault},
			Want:   search.Eq(schema.IngressGatewayGroupsIsDefault, isDefault),
		},
		"CreatedAt": {
			Filter: ingressgatewaygroup.Filter{CreatedAt: &query.TimeFilter{After: &at}},
			Want:   search.Time(schema.IngressGatewayGroupsCreatedAt, query.TimeFilter{After: &at}),
		},
	})
}

func TestRelationFilterColumns(t *testing.T) {
	s := searchStore(t)
	t.Run("domains", func(t *testing.T) { checkRelationFilters(t, s.relationSpec, s.domains) })
	t.Run("projects", func(t *testing.T) { checkRelationFilters(t, s.relationSpec, s.projects) })
}

func checkRelationFilters[K ingressgatewaygroup.HolderKind](t *testing.T, spec *search.Spec, h holderSearch[K]) {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	ids := &query.UUIDFilter{Equals: &id}
	searchtest.CheckFilterColumns(t, spec, h.filters, map[string]searchtest.FilterCase[ingressgatewaygroup.RelationFilter]{
		"HolderID": {
			Filter: ingressgatewaygroup.RelationFilter{HolderID: ids},
			Want:   search.Eq(schema.Col[entity.ID[K]](schema.EntityIngressGatewayGroupRelationsEntityID), entity.NewID[K](id)),
		},
		"IngressGatewayGroupID": {
			Filter: ingressgatewaygroup.RelationFilter{IngressGatewayGroupID: ids},
			Want:   search.Eq(schema.EntityIngressGatewayGroupRelationsIngressGatewayGroupID, entity.NewID[ingressgatewaygroupid.Kind](id)),
		},
	})
}

func TestOrdersAreServedByAnIndex(t *testing.T) {
	t.Parallel()
	s := searchStore(t)
	searchtest.CheckOrderIndexes(t, dbtest.ReadOnly(t), s.spec, s.orders)
}
