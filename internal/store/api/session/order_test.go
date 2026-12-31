package sessionstore

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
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

func TestSearchOrdersAreServedByAnIndex(t *testing.T) {
	pool := dbtest.New(t)
	s, err := New(Deps{
		Pipeline: pipeline.Env{Pools: &db.Pools{}, Gate: &rbacstore.Gate{}, Audit: noAudit{}, Positions: &writepos.Recorder{}},
		Graph:    &graph.Writer{},
		History:  &history.Writer{},
		Wakeup:   noWake{},
	})
	if err != nil {
		t.Fatal(err)
	}
	searchtest.CheckOrderIndexes(t, pool, s.spec, s.orders)
}
