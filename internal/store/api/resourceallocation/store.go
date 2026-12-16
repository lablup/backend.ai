package resourceallocationstore

import (
	"errors"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/resourceallocation"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/resourceallocation/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// kernelIDCol is the kernel_id column with the typed id, which search.In takes.
const kernelIDCol schema.Col[entity.KernelID] = "resource_allocations.kernel_id"

// slotTypeLimit is the page size that reads every slot type: the search limit of a Spec.
const slotTypeLimit = search.DefaultMaxLimit

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	Pools     *db.Pools
	Gate      *rbacstore.Gate
	Audit     audit.Recorder
	Positions *writepos.Recorder
}

// Store runs the resource allocation searches and the limit computations. Build it with New.
type Store struct {
	env      pipeline.Env
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[uuid.UUID]
	orders   search.OrderMap[resourceallocation.OrderField]

	slotTypeSearcher *search.Searcher[entity.ResourceSlotTypeID]
}

// New returns the Store. It builds the sqlc queries and the searchers of the tables.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("resource allocation store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("resource allocation store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("resource allocation store: Audit is required")
	case d.Positions == nil:
		return nil, errors.New("resource allocation store: Positions is required")
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table: schema.ResourceAllocations, Entity: resourceallocation.Type(),
		ID: schema.ResourceAllocationsID, CreatedAt: schema.ResourceAllocationsCreatedAt,
		Joins: []search.Join{{Local: schema.ResourceAllocationsResourceSlotTypeID, Remote: schema.ResourceSlotTypesID}},
	})
	if err != nil {
		return nil, err
	}
	slotTypeSpec, err := search.NewSpec(search.SpecOptions{
		Table: schema.ResourceSlotTypes, Entity: resourceallocation.Type(),
		ID: schema.ResourceSlotTypesID, CreatedAt: schema.ResourceSlotTypesCreatedAt,
	})
	if err != nil {
		return nil, err
	}
	return &Store{
		env:      pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions},
		q:        sqlgen.New(),
		spec:     spec,
		searcher: search.New(spec, idScanner{}),
		orders: search.OrderMap[resourceallocation.OrderField]{
			resourceallocation.OrderCreatedAt: search.Col(schema.ResourceAllocationsCreatedAt),
			resourceallocation.OrderSlotName:  search.Col(schema.ResourceSlotTypesSlotName),
			resourceallocation.OrderRequested: search.Col(schema.ResourceAllocationsRequested),
			resourceallocation.OrderUsed:      search.NullableCol(schema.ResourceAllocationsUsed),
		},
		slotTypeSearcher: search.New(slotTypeSpec, slotTypeScanner{}),
	}, nil
}

// idScanner reads the id of a row. The rows are read by id afterwards.
type idScanner struct{}

func (idScanner) Scan(r search.Row) (uuid.UUID, error) {
	var id uuid.UUID
	err := r.Scan(&id)
	return id, err
}

// slotTypeScanner reads the id of a slot type.
type slotTypeScanner struct{}

func (slotTypeScanner) Scan(r search.Row) (entity.ResourceSlotTypeID, error) {
	var id entity.ResourceSlotTypeID
	err := r.Scan(&id)
	return id, err
}
