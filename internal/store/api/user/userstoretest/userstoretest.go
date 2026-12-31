// Package userstoretest builds the user store on a test database for the tests of other
// stores. The gate is the real one. The audit record is dropped.
package userstoretest

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/user"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/clientipmasking/clientipmaskingstoretest"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	userstore "github.com/lablup/backend.ai/internal/store/api/user"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

type dropWake struct{}

func (dropWake) Notify(entity.Type) {}

// New builds the store on pool, which dbtest.New returns with the default user policies in it
// and their graph nodes. audit records the creations when it is not nil.
func New(t *testing.T, pool *pgxpool.Pool, rec audit.Recorder) *userstore.Store {
	t.Helper()
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	if rec == nil {
		rec = clientipmaskingstoretest.Recorder(t)
	}
	s, err := userstore.New(userstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: rec, Positions: writepos.New()},
		Graph:    graph.New(),
		History:  history.New(),
		Wakeup:   dropWake{},
		Hasher:   userstore.PBKDF2Hasher{},
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// Creator is the part of the store the tests call.
type Creator interface {
	Create(ctx context.Context, in user.CreateInput) (user.User, error)
}
