package app

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/api/exportapi"
	"github.com/lablup/backend.ai/internal/api/middleware"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/registryclient"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/secret"
	vfolderservice "github.com/lablup/backend.ai/internal/service/vfolder"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	domainstore "github.com/lablup/backend.ai/internal/store/api/domain"
	entityextstore "github.com/lablup/backend.ai/internal/store/api/entityext"
	historystore "github.com/lablup/backend.ai/internal/store/api/history"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	storagegroupstore "github.com/lablup/backend.ai/internal/store/api/storagegroup"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
)

// stores are the stores of the entities that moved, built once at Start and shared by the
// assemblies that mount them. The domain, the history and the entity extensions have a field;
// every other entity has a slot (slots.go) that holds its own store.
type stores struct {
	domain    *domainstore.Store
	history   *historystore.Store
	entityExt *entityextstore.Store
	// storage is the store of the storage group slot, which the REST response of the domain reads its
	// assignments from.
	storage *storagegroupstore.Store
	slots   []slot
}

// check returns an error naming the first store that is nil. A nil *Store given to a
// handler or to the resolver is a non-nil interface, so their own checks do not see it.
func (st stores) check() error {
	switch {
	case st.domain == nil:
		return errors.New("the domain store is not built")
	case st.history == nil:
		return errors.New("the history store is not built")
	case st.entityExt == nil:
		return errors.New("the entity extension store is not built")
	case st.storage == nil:
		return errors.New("the storage group store is not built")
	}
	return nil
}

// storeDeps are the shared objects newStores builds the stores from.
type storeDeps struct {
	pools     *db.Pools
	gate      *rbacstore.Gate
	positions *writepos.Recorder
	// audit records the operations of every store.
	audit audit.Recorder
	wake  *wakeup.Notifier
	// registries are the entity extension registries of the entity kinds.
	registries        []entityext.Switchable
	entityExtNotifier *wakeup.Notifier
	// secrets encrypts and decrypts the secret columns: a store with one takes it in its Deps
	// and builds its columns with secretcol.New(pool, col).
	secrets *secret.Pool
	// sessionMetricMaxSessions is Options.SessionMetricMaxSessions.
	sessionMetricMaxSessions int
	// sessionMetricMaxRewrittenBytes is Options.SessionMetricMaxRewrittenBytes.
	sessionMetricMaxRewrittenBytes int
	// registry calls the container registries.
	registry registryclient.Client
	// storageProxies are the Storage Proxies a file token is issued for.
	storageProxies *vfolderservice.Registry
	// publicURL is the public address of the API server, empty when not configured.
	publicURL string
	// export holds the limits of the CSV exports, shared by every tag that exports.
	export *exportapi.Exporter
	// maxMetricCharts is the limit of the metric charts of a user.
	maxMetricCharts int
	// webOrigins are the origins of the WebUI a login may return to, and webDefault is the address
	// it returns to when the request names none (empty is `/`).
	webOrigins []string
	webDefault string
	// domain, history and entityExt are set by newStores before the slots are built.
	domain    *domainstore.Store
	history   *historystore.Store
	entityExt *entityextstore.Store
	// slots is set by newStores; a slot reads another slot through slotOf.
	slots *slotSet
	// env is what the operations of a store run with, built once by newStores from pools, gate,
	// audit and positions.
	env pipeline.Env
}

// newStores builds the stores from the shared objects: the pools, the gate, the audit
// recorder, the permission graph writer, the history writer, the write position recorder, the
// wake-up notifier, the entity extension registries and the secret pool, then asks each slot to
// build its store.
func newStores(d storeDeps) (stores, error) {
	d.env = pipeline.Env{Pools: d.pools, Gate: d.gate, Audit: d.audit, Positions: d.positions}
	domain, err := domainstore.New(domainstore.Deps{
		Pools:     d.pools,
		Gate:      d.gate,
		Audit:     d.audit,
		Graph:     graph.New(),
		History:   history.New(),
		Positions: d.positions,
		Wakeup:    d.wake,
	})
	if err != nil {
		return stores{}, err
	}
	hist, err := historystore.New(historystore.Deps{Pipeline: d.env})
	if err != nil {
		return stores{}, err
	}
	extStore, err := entityextstore.New(entityextstore.Deps{
		Pools:      d.pools,
		Gate:       d.gate,
		Audit:      d.audit,
		Positions:  d.positions,
		Registries: d.registries,
		Notifier:   d.entityExtNotifier,
	})
	if err != nil {
		return stores{}, err
	}
	slots, err := buildSlots(d, domain, hist, extStore)
	if err != nil {
		return stores{}, err
	}
	var storage *storagegroupstore.Store
	for _, sl := range slots {
		if s, ok := sl.(*storageGroupSlot); ok {
			storage = s.store
			break
		}
	}
	return stores{domain: domain, history: hist, entityExt: extStore, storage: storage, slots: slots}, nil
}

// buildSlots builds every slot after the stores of the domain, the history and the entity
// extensions: a slot reads them from d.
func buildSlots(d storeDeps, domain *domainstore.Store, hist *historystore.Store, ext *entityextstore.Store) ([]slot, error) {
	d.domain, d.history, d.entityExt = domain, hist, ext
	slots := newSlots()
	d.slots = newSlotSet(slots)
	if err := d.slots.buildAll(d); err != nil {
		return nil, err
	}
	return slots, nil
}

// newPositionReader returns the reader of the write positions for the middleware, or nil
// when no standby is configured: every read then runs on the primary, and the middleware
// would only add a query to each request.
func newPositionReader(pools *db.Pools, recorder *writepos.Recorder) middleware.PositionReader {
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
