package storagenamespacestore

import (
	"errors"

	"github.com/lablup/backend.ai/internal/domain/artifactstorage"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/storagenamespace"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/storagenamespace/internal/sqlgen"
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
	Graph     *graph.Writer
	Positions *writepos.Recorder
	// Registry holds the entity extensions of the storage types, which decide the namespaces.
	Registry *artifactstorage.Registry
}

// Store runs the operations of the storage namespace. Build it with New.
type Store struct {
	std      standard.Env
	rows     namespaceRows
	graph    *graph.Writer
	global   entity.RuntimeID
	registry *artifactstorage.Registry
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[storagenamespace.Namespace]
	orders   search.OrderMap[storagenamespace.OrderField]
}

// New returns the Store. It builds the sqlc queries and the searcher of the table.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("storage namespace store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("storage namespace store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("storage namespace store: Audit is required")
	case d.Graph == nil:
		return nil, errors.New("storage namespace store: Graph is required")
	case d.Positions == nil:
		return nil, errors.New("storage namespace store: Positions is required")
	case d.Registry == nil:
		return nil, errors.New("storage namespace store: Registry is required")
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.StorageNamespaces,
		Entity:    storagenamespace.Type(),
		ID:        schema.StorageNamespacesID,
		CreatedAt: schema.StorageNamespacesCreatedAt,
	})
	if err != nil {
		return nil, err
	}
	s := &Store{
		std:      standard.Env{Pipeline: pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions}, Graph: d.Graph},
		graph:    d.Graph,
		global:   d.Gate.GlobalID(),
		registry: d.Registry,
		q:        sqlgen.New(),
		spec:     spec,
		searcher: search.New(spec, namespaceScanner{}),
		orders: search.OrderMap[storagenamespace.OrderField]{
			storagenamespace.OrderCreatedAt: search.Col(schema.StorageNamespacesCreatedAt),
			storagenamespace.OrderUpdatedAt: search.Col(schema.StorageNamespacesUpdatedAt),
			storagenamespace.OrderNamespace: search.Col(schema.StorageNamespacesNamespace),
		},
	}
	s.rows = namespaceRows{s: s}
	return s, nil
}

// namespaceColumns are the columns namespaceScanner reads, in order.
func namespaceColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.StorageNamespacesID, schema.StorageNamespacesArtifactStorageID, schema.StorageNamespacesNamespace,
		schema.StorageNamespacesCreatedAt, schema.StorageNamespacesUpdatedAt,
	}
}

// namespaceScanner reads a row of storage_namespaces.
type namespaceScanner struct{}

func (namespaceScanner) Scan(r search.Row) (storagenamespace.Namespace, error) {
	var v storagenamespace.Namespace
	err := r.Scan(&v.ID, &v.ArtifactStorageID, &v.Namespace, &v.CreatedAt, &v.UpdatedAt)
	return v, err
}

func toNamespace(r sqlgen.StorageNamespace) storagenamespace.Namespace {
	return storagenamespace.Namespace{
		ID:                r.ID,
		ArtifactStorageID: r.ArtifactStorageID,
		Namespace:         r.Namespace,
		CreatedAt:         r.CreatedAt.Time,
		UpdatedAt:         r.UpdatedAt.Time,
	}
}
