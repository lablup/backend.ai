package storagebackendstore

import (
	"errors"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/storagebackend"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/storagebackend/internal/sqlgen"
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

// Store runs the operations of the storage backend and the storage backend type. Build it
// with New.
type Store struct {
	std          standard.Env
	backends     backendRows
	types        typeRows
	q            *sqlgen.Queries
	backendSpec  *search.Spec
	typeSpec     *search.Spec
	backendFind  *search.Searcher[storagebackend.Backend]
	typeFind     *search.Searcher[storagebackend.BackendType]
	backendOrder search.OrderMap[storagebackend.OrderField]
	typeOrder    search.OrderMap[storagebackend.OrderField]
}

// New returns the Store. It builds the sqlc queries and the searchers of the tables.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("storage backend store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("storage backend store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("storage backend store: Audit is required")
	case d.Positions == nil:
		return nil, errors.New("storage backend store: Positions is required")
	}
	backendSpec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.StorageBackends,
		Entity:    storagebackend.Type(),
		ID:        schema.StorageBackendsID,
		CreatedAt: schema.StorageBackendsCreatedAt,
	})
	if err != nil {
		return nil, err
	}
	typeSpec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.StorageBackendTypes,
		Entity:    storagebackend.TypeType(),
		ID:        schema.StorageBackendTypesID,
		CreatedAt: schema.StorageBackendTypesCreatedAt,
	})
	if err != nil {
		return nil, err
	}
	s := &Store{
		std:         standard.Env{Pipeline: pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions}},
		q:           sqlgen.New(),
		backendSpec: backendSpec,
		typeSpec:    typeSpec,
		backendFind: search.New(backendSpec, backendScanner{}),
		typeFind:    search.New(typeSpec, typeScanner{}),
		backendOrder: search.OrderMap[storagebackend.OrderField]{
			storagebackend.OrderCreatedAt: search.Col(schema.StorageBackendsCreatedAt),
			storagebackend.OrderUpdatedAt: search.Col(schema.StorageBackendsUpdatedAt),
			storagebackend.OrderName:      search.Col(schema.StorageBackendsName),
		},
		typeOrder: search.OrderMap[storagebackend.OrderField]{
			storagebackend.OrderCreatedAt: search.Col(schema.StorageBackendTypesCreatedAt),
			storagebackend.OrderUpdatedAt: search.Col(schema.StorageBackendTypesUpdatedAt),
			storagebackend.OrderName:      search.Col(schema.StorageBackendTypesName),
		},
	}
	s.backends = backendRows{s: s}
	s.types = typeRows{s: s}
	return s, nil
}

func backendColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.StorageBackendsID, schema.StorageBackendsName, schema.StorageBackendsStorageBackendTypeID,
		schema.StorageBackendsCreatedAt, schema.StorageBackendsUpdatedAt,
	}
}

func typeColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.StorageBackendTypesID, schema.StorageBackendTypesName, schema.StorageBackendTypesCapabilities,
		schema.StorageBackendTypesCreatedAt, schema.StorageBackendTypesUpdatedAt,
	}
}

// backendScanner reads a row of storage_backends.
type backendScanner struct{}

func (backendScanner) Scan(r search.Row) (storagebackend.Backend, error) {
	var v storagebackend.Backend
	var typeID [16]byte
	if err := r.Scan(&v.ID, &v.Name, &typeID, &v.CreatedAt, &v.UpdatedAt); err != nil {
		return storagebackend.Backend{}, err
	}
	v.StorageBackendTypeID = entity.NewID[entity.StorageBackendTypeKind](typeID)
	return v, nil
}

// typeScanner reads a row of storage_backend_types.
type typeScanner struct{}

func (typeScanner) Scan(r search.Row) (storagebackend.BackendType, error) {
	var v storagebackend.BackendType
	var id [16]byte
	if err := r.Scan(&id, &v.Name, &v.Capabilities, &v.CreatedAt, &v.UpdatedAt); err != nil {
		return storagebackend.BackendType{}, err
	}
	v.ID = entity.NewID[entity.StorageBackendTypeKind](id)
	if v.Capabilities == nil {
		v.Capabilities = []string{}
	}
	return v, nil
}
