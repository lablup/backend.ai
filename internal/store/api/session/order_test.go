package sessionstore

import (
	"context"
	"maps"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

type noAudit struct{}

func (noAudit) Record(context.Context, pgx.Tx, audit.Entry) error { return nil }

type noWake struct{}

func (noWake) Notify(entity.Type) {}

// The order fields that an index serves. tier, priority, state and requested_starts_at have no
// index on sessions yet.
func TestSearchOrdersAreServedByAnIndex(t *testing.T) {
	pool := dbtest.New(t)
	s, err := New(Deps{
		Pools: &db.Pools{}, Gate: &rbacstore.Gate{}, Audit: noAudit{}, Graph: &graph.Writer{},
		History: &history.Writer{}, Positions: &writepos.Recorder{}, Wakeup: noWake{},
	})
	if err != nil {
		t.Fatal(err)
	}
	indexed := maps.Clone(s.orders)
	for _, f := range []session.OrderField{session.OrderTier, session.OrderPriority, session.OrderState, session.OrderRequestedStartsAt} {
		delete(indexed, f)
	}
	searchtest.CheckOrderIndexes(t, pool, s.spec, indexed)
}
