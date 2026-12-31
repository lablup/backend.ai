package ingressfrontendstore

import (
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// TestGatewayIngressSearchPlan checks that an index serves every table of the statements of the
// ingress searches of an ingress gateway group and of an ingress gateway.
func TestGatewayIngressSearchPlan(t *testing.T) {
	s := newUnconnected(t)
	pool := dbtest.ReadOnly(t)
	group := entity.NewID[ingressgatewaygroup.Kind](uuid.Must(uuid.NewV7()))
	env := entity.NewID[entity.ExecutionEnvironmentKind](uuid.Must(uuid.NewV7()))
	readable := readableIngress(entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())))
	for parent, where := range map[string]search.Cond{
		"group":   search.And(usesGroup(group), readable),
		"gateway": search.And(usesGroup(group), runsIn(env), readable),
	} {
		for _, dir := range []query.Direction{query.Asc, query.Desc} {
			order, err := search.Resolve(s.ingressSpec, s.ingressOrders, []query.Order[ingressfrontend.IngressOrderField]{{Field: ingressfrontend.IngressOrderCreatedAt, Direction: dir}})
			if err != nil {
				t.Fatal(err)
			}
			stmt, err := s.ingressSpec.Statement(search.Query{Where: where, Order: order, Columns: []schema.AnyCol{schema.IngressesID}})
			if err != nil {
				t.Fatal(err)
			}
			if scanned := seqScans(t, pool, stmt); len(scanned) != 0 {
				t.Errorf("%s, direction %d has a Seq Scan on %v:\n%s", parent, dir, scanned, stmt.SQL)
			}
		}
	}
}
