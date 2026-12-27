package devicemodelstore

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/devicemodel/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	Pools     *db.Pools
	Gate      *rbacstore.Gate
	Audit     audit.Recorder
	Positions *writepos.Recorder
	Graph     *graph.Writer
}

// Store runs the operations of the device model.
type Store struct {
	std      standard.Env
	rows     deviceModelRows
	public   entity.RuntimeID
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[devicemodel.DeviceModel]
	orders   search.OrderMap[devicemodel.OrderField]
	filters  search.FilterSpec[devicemodel.Filter]
}

// New returns the Store. It builds the sqlc queries and the searcher of the table.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("device model store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("device model store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("device model store: Audit is required")
	case d.Positions == nil:
		return nil, errors.New("device model store: Positions is required")
	case d.Graph == nil:
		return nil, errors.New("device model store: Graph is required")
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.DeviceModels,
		Entity:    devicemodel.Type(),
		ID:        schema.DeviceModelsID,
		CreatedAt: schema.DeviceModelsCreatedAt,
	})
	if err != nil {
		return nil, err
	}
	s := &Store{
		std:      standard.Env{Pipeline: pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions}, Graph: d.Graph},
		public:   d.Gate.PublicID(),
		q:        sqlgen.New(),
		spec:     spec,
		searcher: search.New(spec, scanner{}),
		filters:  newFilters(),
		orders: search.OrderMap[devicemodel.OrderField]{
			devicemodel.OrderCreatedAt:   search.Col(schema.DeviceModelsCreatedAt),
			devicemodel.OrderDisplayName: search.Col(schema.DeviceModelsDisplayName),
			devicemodel.OrderUpdatedAt:   search.Col(schema.DeviceModelsUpdatedAt),
		},
	}
	s.rows = deviceModelRows{s: s}
	return s, nil
}

// Get reads one device model.
func (s *Store) Get(ctx context.Context, id devicemodelentity.DeviceModelID) (devicemodel.DeviceModel, error) {
	return standard.Get(ctx, s.std, s.rows, id)
}

// BulkGet reads the device models of ids.
func (s *Store) BulkGet(ctx context.Context, ids []devicemodelentity.DeviceModelID) (query.Partial[devicemodelentity.DeviceModelID, devicemodel.DeviceModel], error) {
	return standard.BulkGet(ctx, s.std, s.rows, ids)
}

// Update changes the display name, the vendor and the generation. It needs the UPDATE of the
// device model.
func (s *Store) Update(ctx context.Context, id devicemodelentity.DeviceModelID, in devicemodel.UpdateInput) (devicemodel.DeviceModel, error) {
	return standard.Update(ctx, s.std, s.rows, devicemodel.UpdateItem{ID: id, Input: in})
}

// PartialBulkUpdate updates each device model of the items.
func (s *Store) PartialBulkUpdate(ctx context.Context, items []devicemodel.UpdateItem) (query.Partial[devicemodelentity.DeviceModelID, devicemodel.DeviceModel], error) {
	return standard.PartialBulkUpdate(ctx, s.std, s.rows, items)
}

// Purge deletes a device model, its names and its graph node at once. It needs the
// HARD_DELETE of the device model. A device model a node device, a kernel, a kernel group, a
// revision or a waiting deployment group component refers to is a Conflict.
func (s *Store) Purge(ctx context.Context, id devicemodelentity.DeviceModelID) (devicemodel.DeviceModel, error) {
	return standard.PurgeNow(ctx, s.std, s.rows, id)
}

// PartialBulkPurge is Purge for each device model of ids.
func (s *Store) PartialBulkPurge(ctx context.Context, ids []devicemodelentity.DeviceModelID) (query.Partial[devicemodelentity.DeviceModelID, devicemodel.DeviceModel], error) {
	return standard.PartialBulkPurgeNow(ctx, s.std, s.rows, ids)
}

// GlobalSearch searches the whole table. The gate is the global READ. It reads from the
// standby when the standby replayed the write positions of the request and records no audit
// entry.
func (s *Store) GlobalSearch(ctx context.Context, in devicemodel.SearchInput) (query.Result[devicemodel.DeviceModel], error) {
	return standard.GlobalSearch(ctx, s.std, s.rows, in)
}

// PublicSearch searches the whole table for an account that may read in the public scope. It
// reads from the standby when the standby replayed the write positions of the request and
// records no audit entry.
func (s *Store) PublicSearch(ctx context.Context, in devicemodel.SearchInput) (query.Result[devicemodel.DeviceModel], error) {
	return pipeline.Read(ctx, s.std.Pipeline, publicSearchRead{s: s, in: in})
}

// publicSearchRead is the read of PublicSearch.
type publicSearchRead struct {
	s  *Store
	in devicemodel.SearchInput
}

func (r publicSearchRead) Requirement() rbac.Requirement {
	return rbac.ScopeRequirement{Op: devicemodel.PublicSearchOperation(), Scopes: []entity.RuntimeID{r.s.public}}
}

func (publicSearchRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r publicSearchRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[devicemodel.DeviceModel], error) {
	q, err := r.s.searchQuery(r.in)
	if err != nil {
		return query.Result[devicemodel.DeviceModel]{}, err
	}
	return r.s.searcher.Global(ctx, tx, q)
}
