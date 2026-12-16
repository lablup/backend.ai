package kernelgroupstore

import (
	"errors"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/kernelgroup"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/kernelgroup/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	Pools     *db.Pools
	Gate      *rbacstore.Gate
	Audit     audit.Recorder
	Positions *writepos.Recorder
}

// Store runs the reads under a kernel group. Build it with New.
type Store struct {
	env pipeline.Env
	q   *sqlgen.Queries

	environSpec     *search.Spec
	environSearcher *search.Searcher[uuid.UUID]
	environOrders   search.OrderMap[kernelgroup.EnvironOrderField]

	slotSpec     *search.Spec
	slotSearcher *search.Searcher[uuid.UUID]
	slotOrders   search.OrderMap[kernelgroup.ResourceSlotOrderField]

	mountSpec     *search.Spec
	mountSearcher *search.Searcher[uuid.UUID]
	mountOrders   search.OrderMap[mountOrderField]

	// slotTypeSpec reads the ids of the slot types a slot name filter selects.
	slotTypeSpec     *search.Spec
	slotTypeSearcher *search.Searcher[entity.ResourceSlotTypeID]
}

// mountOrderField is the order field of the mounts: the destination is the only one.
type mountOrderField int

const mountOrderDestination mountOrderField = iota

// New returns the Store. It builds the sqlc queries and the searchers of the tables.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("kernel group store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("kernel group store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("kernel group store: Audit is required")
	case d.Positions == nil:
		return nil, errors.New("kernel group store: Positions is required")
	}
	scope := func(c schema.AnyCol) map[entity.Type]schema.AnyCol {
		return map[entity.Type]schema.AnyCol{kernelgroup.Type(): c}
	}
	environSpec, err := search.NewSpec(search.SpecOptions{
		Table: schema.KernelGroupEnviron, Entity: kernelgroup.Type(),
		Key: []schema.AnyCol{schema.KernelGroupEnvironID}, Scopes: scope(schema.KernelGroupEnvironKernelGroupID),
	})
	if err != nil {
		return nil, err
	}
	slotSpec, err := search.NewSpec(search.SpecOptions{
		Table: schema.KernelGroupResourceSlots, Entity: kernelgroup.Type(),
		Key: []schema.AnyCol{schema.KernelGroupResourceSlotsID}, Scopes: scope(schema.KernelGroupResourceSlotsKernelGroupID),
		Joins: []search.Join{{Local: schema.KernelGroupResourceSlotsResourceSlotTypeID, Remote: schema.ResourceSlotTypesID}},
	})
	if err != nil {
		return nil, err
	}
	mountSpec, err := search.NewSpec(search.SpecOptions{
		Table: schema.KernelGroupVfolderMounts, Entity: kernelgroup.Type(),
		Key: []schema.AnyCol{schema.KernelGroupVfolderMountsID}, Scopes: scope(schema.KernelGroupVfolderMountsKernelGroupID),
	})
	if err != nil {
		return nil, err
	}
	slotTypeSpec, err := search.NewSpec(search.SpecOptions{
		Table: schema.ResourceSlotTypes, Entity: kernelgroup.Type(),
		ID: schema.ResourceSlotTypesID, CreatedAt: schema.ResourceSlotTypesCreatedAt,
	})
	if err != nil {
		return nil, err
	}
	return &Store{
		env: pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions},
		q:   sqlgen.New(),

		environSpec:     environSpec,
		environSearcher: search.New(environSpec, idScanner{}),
		environOrders:   search.OrderMap[kernelgroup.EnvironOrderField]{kernelgroup.EnvironOrderKey: search.Col(schema.KernelGroupEnvironKey)},

		slotSpec:     slotSpec,
		slotSearcher: search.New(slotSpec, idScanner{}),
		slotOrders: search.OrderMap[kernelgroup.ResourceSlotOrderField]{
			kernelgroup.ResourceSlotOrderSlotName: search.Col(schema.ResourceSlotTypesSlotName),
			kernelgroup.ResourceSlotOrderQuantity: search.Col(schema.KernelGroupResourceSlotsQuantity),
		},

		mountSpec:     mountSpec,
		mountSearcher: search.New(mountSpec, idScanner{}),
		mountOrders:   search.OrderMap[mountOrderField]{mountOrderDestination: search.Col(schema.KernelGroupVfolderMountsMountDestination)},

		slotTypeSpec:     slotTypeSpec,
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
