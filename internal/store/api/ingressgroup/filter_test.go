package ingressgroupstore

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/ingressgroup"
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
	s, err := New(Deps{
		Pools: db.NewPools(nil, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), rbacstore.Singletons{}),
		Audit: noAudit{}, Graph: graph.New(), Positions: writepos.New(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestFilterColumns(t *testing.T) {
	s := searchStore(t)
	name, isDefault, at := "web", true, time.Unix(0, 0)
	purpose := ingressgroup.PurposePublic
	searchtest.CheckFilterColumns(t, s.spec, s.filters, map[string]searchtest.FilterCase[ingressgroup.Filter]{
		"Name": {
			Filter: ingressgroup.Filter{Name: &query.StringFilter{Equals: &name}},
			Want:   search.Match(schema.IngressGroupsName, query.StringFilter{Equals: &name}),
		},
		"Purpose": {
			Filter: ingressgroup.Filter{Purpose: &query.EnumFilter[ingressgroup.Purpose]{Equals: &purpose}},
			Want:   search.Eq(schema.IngressGroupsPurpose, string(purpose)),
		},
		"IsDefault": {
			Filter: ingressgroup.Filter{IsDefault: &isDefault},
			Want:   search.Eq(schema.IngressGroupsIsDefault, isDefault),
		},
		"CreatedAt": {
			Filter: ingressgroup.Filter{CreatedAt: &query.TimeFilter{After: &at}},
			Want:   search.Time(schema.IngressGroupsCreatedAt, query.TimeFilter{After: &at}),
		},
	})
}

func TestOrdersAreServedByAnIndex(t *testing.T) {
	t.Parallel()
	s := searchStore(t)
	searchtest.CheckOrderIndexes(t, dbtest.ReadOnly(t), s.spec, s.orders)
}
