package resourceallocationstore

import (
	"errors"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/resourceallocation"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/resourceallocation/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/replicausage"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// kernelIDCol is the kernel_id column with the typed id, which search.In takes.
const kernelIDCol schema.Col[entity.KernelID] = "resource_allocations.kernel_id"

// replicaIDCol is the replica_id column with the typed id, which search.In takes.
const replicaIDCol schema.Col[deployment.ReplicaID] = "resource_allocations.replica_id"

// slotTypeLimit is the page size that reads every slot type: the search limit of a Spec.
const slotTypeLimit = search.DefaultMaxLimit

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	Pipeline pipeline.Env
}

// Store runs the resource allocation searches and the limit computations. Build it with New.
type Store struct {
	env pipeline.Env
	q   *sqlgen.Queries
	// usage reads what the replicas without a session hold against the limits.
	usage *replicausage.Reader
	// spec is of the searches, which read the allocations of kernels alone. aggregateSpec is of
	// the aggregates, which read those of replicas too.
	spec          *search.Spec
	aggregateSpec *search.Spec
	searcher      *search.Searcher[uuid.UUID]
	orders        search.OrderMap[resourceallocation.OrderField]

	slotTypeSearcher *search.Searcher[entity.ResourceSlotTypeID]
}

// New returns the Store. It builds the sqlc queries and the searchers of the tables.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pipeline.Pools == nil:
		return nil, errors.New("resource allocation store: Pools is required")
	case d.Pipeline.Gate == nil:
		return nil, errors.New("resource allocation store: Gate is required")
	case d.Pipeline.Audit == nil:
		return nil, errors.New("resource allocation store: Audit is required")
	case d.Pipeline.Positions == nil:
		return nil, errors.New("resource allocation store: Positions is required")
	}
	options := search.SpecOptions{
		Table: schema.ResourceAllocations, Entity: resourceallocation.Type(),
		ID: schema.ResourceAllocationsID, CreatedAt: schema.ResourceAllocationsCreatedAt,
		Joins: []search.Join{{Local: schema.ResourceAllocationsResourceSlotTypeID, Remote: schema.ResourceSlotTypesID}},
	}
	aggregateSpec, err := search.NewSpec(options)
	if err != nil {
		return nil, err
	}
	// A row of the searches names its kernel, so they do not read the allocations of replicas.
	options.Exclude = search.Not(search.IsNull(kernelIDCol))
	spec, err := search.NewSpec(options)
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
		env:           d.Pipeline,
		usage:         replicausage.New(),
		q:             sqlgen.New(),
		spec:          spec,
		aggregateSpec: aggregateSpec,
		searcher:      search.New(spec, idScanner{}),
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
