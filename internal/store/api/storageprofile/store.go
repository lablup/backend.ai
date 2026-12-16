package storageprofilestore

import (
	"errors"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/storageprofile"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/storageprofile/internal/sqlgen"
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
}

// Store runs the operations of the storage profile entity. Build it with New.
type Store struct {
	std      standard.Env
	rows     storageProfileRows
	graph    *graph.Writer
	global   entity.RuntimeID
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[storageprofile.StorageProfile]
	orders   search.OrderMap[storageprofile.OrderField]
}

// New returns the Store. It builds the sqlc queries and the searcher of the table.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("storage profile store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("storage profile store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("storage profile store: Audit is required")
	case d.Graph == nil:
		return nil, errors.New("storage profile store: Graph is required")
	case d.Positions == nil:
		return nil, errors.New("storage profile store: Positions is required")
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.StorageProfiles,
		Entity:    storageprofile.Type(),
		ID:        schema.StorageProfilesID,
		CreatedAt: schema.StorageProfilesCreatedAt,
	})
	if err != nil {
		return nil, err
	}
	s := &Store{
		std:      standard.Env{Pipeline: pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions}, Graph: d.Graph},
		graph:    d.Graph,
		global:   d.Gate.GlobalID(),
		q:        sqlgen.New(),
		spec:     spec,
		searcher: search.New(spec, scanner{}),
		orders: search.OrderMap[storageprofile.OrderField]{
			storageprofile.OrderCreatedAt: search.Col(schema.StorageProfilesCreatedAt),
			storageprofile.OrderName:      search.Col(schema.StorageProfilesName),
		},
	}
	s.rows = storageProfileRows{s: s}
	return s, nil
}
