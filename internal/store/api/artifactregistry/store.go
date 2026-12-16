package artifactregistrystore

import (
	"errors"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/artifactregistry"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/store/api/artifactregistry/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	Pools     *db.Pools
	Gate      *rbacstore.Gate
	Audit     audit.Recorder
	Graph     *graph.Writer
	History   *history.Writer
	Positions *writepos.Recorder
	// Wakeup is told after the commit of a request that a reconciler has to act on.
	Wakeup standard.Waker
	// Extensions are the entity extensions of the registry types.
	Extensions *artifactregistry.Extensions
}

// Store runs the operations of the artifact registry. Build it with New.
type Store struct {
	std      standard.Env
	gate     *rbacstore.Gate
	rows     registryRows
	global   entity.RuntimeID
	graph    *graph.Writer
	history  *history.Writer
	exts     *artifactregistry.Extensions
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[artifactregistry.Registry]
	orders   search.OrderMap[artifactregistry.OrderField]
	scans    scanSearch
}

// New returns the Store. It builds the sqlc queries and the searchers of the tables.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("artifact registry store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("artifact registry store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("artifact registry store: Audit is required")
	case d.Graph == nil:
		return nil, errors.New("artifact registry store: Graph is required")
	case d.History == nil:
		return nil, errors.New("artifact registry store: History is required")
	case d.Positions == nil:
		return nil, errors.New("artifact registry store: Positions is required")
	case d.Wakeup == nil:
		return nil, errors.New("artifact registry store: Wakeup is required")
	case d.Extensions == nil:
		return nil, errors.New("artifact registry store: Extensions is required")
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.ArtifactRegistries,
		Entity:    artifactregistry.Type(),
		ID:        schema.ArtifactRegistriesID,
		CreatedAt: schema.ArtifactRegistriesCreatedAt,
	})
	if err != nil {
		return nil, err
	}
	scans, err := newScanSearch()
	if err != nil {
		return nil, err
	}
	env := pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions}
	s := &Store{
		std:      standard.Env{Pipeline: env, History: d.History, Wakeup: d.Wakeup, Graph: d.Graph},
		gate:     d.Gate,
		global:   d.Gate.GlobalID(),
		graph:    d.Graph,
		history:  d.History,
		exts:     d.Extensions,
		q:        sqlgen.New(),
		spec:     spec,
		searcher: search.New(spec, registryScanner{}),
		orders: search.OrderMap[artifactregistry.OrderField]{
			artifactregistry.OrderCreatedAt: search.Col(schema.ArtifactRegistriesCreatedAt),
			artifactregistry.OrderUpdatedAt: search.Col(schema.ArtifactRegistriesUpdatedAt),
			artifactregistry.OrderName:      search.Col(schema.ArtifactRegistriesName),
			artifactregistry.OrderType:      search.Col(schema.ArtifactRegistriesType),
		},
		scans: scans,
	}
	s.rows = registryRows{s: s}
	return s, nil
}

// registryColumns are the columns registryScanner reads, in order.
func registryColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.ArtifactRegistriesID, schema.ArtifactRegistriesName, schema.ArtifactRegistriesType,
		schema.ArtifactRegistriesURL, schema.ArtifactRegistriesSettings, schema.ArtifactRegistriesCredentialID,
		schema.ArtifactRegistriesCreatedAt, schema.ArtifactRegistriesUpdatedAt,
	}
}

// registryScanner reads a row of artifact_registries.
type registryScanner struct{}

func (registryScanner) Scan(r search.Row) (artifactregistry.Registry, error) {
	var v artifactregistry.Registry
	var settings []byte
	var cred uuid.NullUUID
	if err := r.Scan(&v.ID, &v.Name, &v.Type, &v.URL, &settings, &cred, &v.CreatedAt, &v.UpdatedAt); err != nil {
		return artifactregistry.Registry{}, err
	}
	s, err := entityext.NewSettings(settings)
	if err != nil {
		return artifactregistry.Registry{}, err
	}
	v.Settings = s
	if cred.Valid {
		id := entity.NewID[entity.CredentialKind](cred.UUID)
		v.CredentialID = &id
	}
	return v, nil
}

// toRegistry converts a row of a query.
func toRegistry(r sqlgen.ArtifactRegistry) (artifactregistry.Registry, error) {
	s, err := entityext.NewSettings(r.Settings)
	if err != nil {
		return artifactregistry.Registry{}, err
	}
	return artifactregistry.Registry{
		ID:           r.ID,
		Name:         r.Name,
		Type:         r.Type,
		URL:          r.Url,
		Settings:     s,
		CredentialID: r.CredentialID,
		CreatedAt:    r.CreatedAt.Time,
		UpdatedAt:    r.UpdatedAt.Time,
	}, nil
}
