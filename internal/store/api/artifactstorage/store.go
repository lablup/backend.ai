package artifactstoragestore

import (
	"errors"

	"github.com/lablup/backend.ai/internal/domain/artifactstorage"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/artifactstorage/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// settingsColumn is the `settings` column as the search of the query keys names it.
const settingsColumn schema.Col[entityext.Settings] = "artifact_storages.settings"

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	Pools     *db.Pools
	Gate      *rbacstore.Gate
	Audit     audit.Recorder
	Graph     *graph.Writer
	Positions *writepos.Recorder
	// Registry holds the entity extensions of the storage types.
	Registry *artifactstorage.Registry
}

// Store runs the operations of the artifact storage. Build it with New.
type Store struct {
	std      standard.Env
	rows     storageRows
	graph    *graph.Writer
	global   entity.RuntimeID
	registry *artifactstorage.Registry
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[artifactstorage.Storage]
	orders   search.OrderMap[artifactstorage.OrderField]
}

// New returns the Store. It builds the sqlc queries and the searcher of the table.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("artifact storage store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("artifact storage store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("artifact storage store: Audit is required")
	case d.Graph == nil:
		return nil, errors.New("artifact storage store: Graph is required")
	case d.Positions == nil:
		return nil, errors.New("artifact storage store: Positions is required")
	case d.Registry == nil:
		return nil, errors.New("artifact storage store: Registry is required")
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.ArtifactStorages,
		Entity:    artifactstorage.Type(),
		ID:        schema.ArtifactStoragesID,
		CreatedAt: schema.ArtifactStoragesCreatedAt,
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
		searcher: search.New(spec, storageScanner{}),
		orders: search.OrderMap[artifactstorage.OrderField]{
			artifactstorage.OrderCreatedAt: search.Col(schema.ArtifactStoragesCreatedAt),
			artifactstorage.OrderUpdatedAt: search.Col(schema.ArtifactStoragesUpdatedAt),
			artifactstorage.OrderName:      search.Col(schema.ArtifactStoragesName),
			artifactstorage.OrderType:      search.Col(schema.ArtifactStoragesType),
		},
	}
	s.rows = storageRows{s: s}
	return s, nil
}

// storageColumns are the columns storageScanner reads, in order.
func storageColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.ArtifactStoragesID, schema.ArtifactStoragesName, schema.ArtifactStoragesType,
		schema.ArtifactStoragesSettings, schema.ArtifactStoragesStorageProxyName,
		schema.ArtifactStoragesCredentialID, schema.ArtifactStoragesCreatedAt, schema.ArtifactStoragesUpdatedAt, schema.ArtifactStoragesIsDefault,
	}
}

// storageScanner reads a row of artifact_storages.
type storageScanner struct{}

func (storageScanner) Scan(r search.Row) (artifactstorage.Storage, error) {
	var v artifactstorage.Storage
	var settings []byte
	if err := r.Scan(&v.ID, &v.Name, &v.Type, &settings, &v.StorageProxyName, &v.CredentialID, &v.CreatedAt, &v.UpdatedAt, &v.IsDefault); err != nil {
		return artifactstorage.Storage{}, err
	}
	s, err := entityext.NewSettings(settings)
	if err != nil {
		return artifactstorage.Storage{}, err
	}
	v.Settings = s
	return v, nil
}

// toStorage converts a row of a query. The row types of the queries have the same fields.
func toStorage(r sqlgen.ArtifactStorage) (artifactstorage.Storage, error) {
	s, err := entityext.NewSettings(r.Settings)
	if err != nil {
		return artifactstorage.Storage{}, err
	}
	return artifactstorage.Storage{
		ID:               r.ID,
		Name:             r.Name,
		Type:             r.Type,
		Settings:         s,
		StorageProxyName: r.StorageProxyName,
		CredentialID:     r.CredentialID,
		IsDefault:        r.IsDefault,
		CreatedAt:        r.CreatedAt.Time,
		UpdatedAt:        r.UpdatedAt.Time,
	}, nil
}
