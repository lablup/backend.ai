package app

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/api/middleware"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/postgres"
	"github.com/lablup/backend.ai/internal/store/postgres/audit"
	"github.com/lablup/backend.ai/internal/store/postgres/graph"
	"github.com/lablup/backend.ai/internal/store/postgres/history"
	rbacstore "github.com/lablup/backend.ai/internal/store/postgres/rbac"
	domainstore "github.com/lablup/backend.ai/internal/store/postgres/service/domain"
	historystore "github.com/lablup/backend.ai/internal/store/postgres/service/history"
	"github.com/lablup/backend.ai/internal/store/postgres/wakeup"
	"github.com/lablup/backend.ai/internal/store/postgres/writepos"
)

// stores are the stores of the entities that moved, built once at Start and shared by the
// assemblies that mount them.
type stores struct {
	domain  *domainstore.Store
	history *historystore.Store
}

// check returns an error naming the first store that is nil. A nil *Store given to a
// handler or to the resolver is a non-nil interface, so their own checks do not see it.
func (st stores) check() error {
	switch {
	case st.domain == nil:
		return errors.New("the domain store is not built")
	case st.history == nil:
		return errors.New("the history store is not built")
	}
	return nil
}

// newStores builds the stores from the shared objects: the pools, the gate, the audit
// recorder, the permission graph writer, the history writer, the write position recorder and the wake-up notifier.
func newStores(pools *postgres.Pools, gate *rbacstore.Gate, positions *writepos.Recorder, wake *wakeup.Notifier) (stores, error) {
	domain, err := domainstore.New(domainstore.Deps{
		Pools:     pools,
		Gate:      gate,
		Audit:     audit.New(),
		Graph:     graph.New(),
		History:   history.New(),
		Positions: positions,
		Wakeup:    wake,
	})
	if err != nil {
		return stores{}, err
	}
	hist, err := historystore.New(historystore.Deps{Pools: pools, Gate: gate, Positions: positions})
	if err != nil {
		return stores{}, err
	}
	return stores{domain: domain, history: hist}, nil
}

// newPositionReader returns the reader of the write positions for the middleware, or nil
// when no standby is configured: every read then runs on the primary, and the middleware
// would only add a query to each request.
func newPositionReader(pools *postgres.Pools, recorder *writepos.Recorder) middleware.PositionReader {
	if !pools.HasStandby() {
		return nil
	}
	return positionReader{recorder: recorder, pool: pools.Primary()}
}

// positionReader reads the write positions of a user on the primary pool, for the
// middleware that puts them in the request context.
type positionReader struct {
	recorder *writepos.Recorder
	pool     *pgxpool.Pool
}

func (r positionReader) ReadPositions(ctx context.Context, user entity.UserID) (requestctx.WritePositions, error) {
	return r.recorder.Read(ctx, r.pool, user)
}
