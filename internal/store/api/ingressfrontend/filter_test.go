package ingressfrontendstore

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressfrontendid "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

func TestFilterColumns(t *testing.T) {
	s, err := New(Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(nil, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), rbacstore.Singletons{}), Audit: noAudit{}, Positions: writepos.New()},
		Wakeup:   &wakeups{},
	})
	if err != nil {
		t.Fatal(err)
	}
	id := uuid.Must(uuid.NewV7())
	name, port, at := "app", int64(8443), time.Unix(0, 0)
	state := ingressfrontend.StatePending
	entityType, purpose := "session", ingressfrontend.GroupPurposePublic
	searchtest.CheckFilterColumns(t, s.spec, s.filters, map[string]searchtest.FilterCase[ingressfrontend.Filter]{
		"ID": {
			Filter: ingressfrontend.Filter{ID: &query.UUIDFilter{Equals: &id}},
			Want:   search.Eq(schema.IngressFrontendsID, entity.NewFieldID[ingressfrontendid.Kind](id)),
		},
		"IngressGatewayGroupID": {
			Filter: ingressfrontend.Filter{IngressGatewayGroupID: &query.UUIDFilter{Equals: &id}},
			Want:   search.Eq(schema.IngressFrontendsIngressGatewayGroupID, entity.NewID[ingressgatewaygroup.Kind](id)),
		},
		"State": {
			Filter: ingressfrontend.Filter{State: &query.EnumFilter[ingressfrontend.State]{Equals: &state}},
			Want:   search.Eq(schema.IngressFrontendsState, string(state)),
		},
		"Subdomain": {
			Filter: ingressfrontend.Filter{Subdomain: &query.StringFilter{Equals: &name}},
			Want:   search.Match(schema.IngressFrontendsSubdomain, query.StringFilter{Equals: &name}),
		},
		"Port": {
			Filter: ingressfrontend.Filter{Port: &query.IntFilter{Equals: &port}},
			Want:   search.Int(schema.IngressFrontendsPort, query.IntFilter{Equals: &port}),
		},
		"CreatedAt": {
			Filter: ingressfrontend.Filter{CreatedAt: &query.TimeFilter{After: &at}},
			Want:   search.Time(schema.IngressFrontendsCreatedAt, query.TimeFilter{After: &at}),
		},
		"EntityType": {
			Filter: ingressfrontend.Filter{EntityType: &query.StringFilter{Equals: &entityType}},
			Want: search.Reach([]search.Link{{Child: schema.IngressBackendsIngressID, Parent: schema.IngressFrontendsIngressID}},
				search.Match(schema.IngressBackendsEntityType, query.StringFilter{Equals: &entityType})),
		},
		"IngressGatewayGroupPurpose": {
			Filter: ingressfrontend.Filter{IngressGatewayGroupPurpose: &query.EnumFilter[ingressfrontend.GroupPurpose]{Equals: &purpose}},
			Want: search.Reach([]search.Link{{Child: schema.IngressGatewayGroupsID, Parent: schema.IngressFrontendsIngressGatewayGroupID}},
				search.Eq(schema.IngressGatewayGroupsPurpose, string(purpose))),
		},
	})
}
