package kernelstore

import (
	"errors"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/kernel"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/kernel/internal/sqlgen"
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

// Store runs the kernel searches. Build it with New.
type Store struct {
	env      pipeline.Env
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[uuid.UUID]
	orders   search.OrderMap[kernel.OrderField]
}

// New returns the Store. It builds the sqlc queries and the searcher of the table.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("kernel store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("kernel store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("kernel store: Audit is required")
	case d.Positions == nil:
		return nil, errors.New("kernel store: Positions is required")
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.Kernels,
		Entity:    kernel.Type(),
		ID:        schema.KernelsID,
		CreatedAt: schema.KernelsCreatedAt,
		Scopes:    map[entity.Type]schema.AnyCol{entity.AgentKind{}.Type(): schema.KernelsAgentID},
	})
	if err != nil {
		return nil, err
	}
	return &Store{
		env:      pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions},
		q:        sqlgen.New(),
		spec:     spec,
		searcher: search.New(spec, idScanner{}),
		orders: search.OrderMap[kernel.OrderField]{
			kernel.OrderCreatedAt:      search.Col(schema.KernelsCreatedAt),
			kernel.OrderTerminatedAt:   search.NullableCol(schema.KernelsTerminatedAt),
			kernel.OrderStateChangedAt: search.Col(schema.KernelsStateChangedAt),
			kernel.OrderClusterIdx:     search.Col(schema.KernelsClusterIdx),
		},
	}, nil
}

// idScanner reads the id of a row. The rows are read by id afterwards.
type idScanner struct{}

func (idScanner) Scan(r search.Row) (uuid.UUID, error) {
	var id uuid.UUID
	err := r.Scan(&id)
	return id, err
}
