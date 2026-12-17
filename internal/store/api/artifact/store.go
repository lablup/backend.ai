package artifactstore

import (
	"encoding/json"
	"errors"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/artifact"
	"github.com/lablup/backend.ai/internal/domain/artifactregistry"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/store/api/artifact/internal/sqlgen"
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
	// Extensions are the entity extensions of the registry types, whose query keys a registry
	// condition of a search names.
	Extensions *artifactregistry.Extensions
}

// Store runs the operations of the artifact. Build it with New.
type Store struct {
	std      standard.Env
	rows     artifactRows
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[artifact.Artifact]
	orders   search.OrderMap[artifact.OrderField]
	// queryKeys are the settings keys of a registry a search takes an equality condition on.
	queryKeys *artifactregistry.Extensions
}

// New returns the Store. It builds the sqlc queries and the searcher of the table.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("artifact store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("artifact store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("artifact store: Audit is required")
	case d.Graph == nil:
		return nil, errors.New("artifact store: Graph is required")
	case d.History == nil:
		return nil, errors.New("artifact store: History is required")
	case d.Positions == nil:
		return nil, errors.New("artifact store: Positions is required")
	case d.Wakeup == nil:
		return nil, errors.New("artifact store: Wakeup is required")
	case d.Extensions == nil:
		return nil, errors.New("artifact store: Extensions is required")
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.Artifacts,
		Entity:    artifact.Type(),
		ID:        schema.ArtifactsID,
		CreatedAt: schema.ArtifactsCreatedAt,
	})
	if err != nil {
		return nil, err
	}
	env := pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions}
	s := &Store{
		queryKeys: d.Extensions,
		std:       standard.Env{Pipeline: env, History: d.History, Wakeup: d.Wakeup, Graph: d.Graph},
		q:         sqlgen.New(),
		spec:      spec,
		searcher:  search.New(spec, artifactScanner{}),
		orders: search.OrderMap[artifact.OrderField]{
			artifact.OrderCreatedAt: search.Col(schema.ArtifactsCreatedAt),
			artifact.OrderUpdatedAt: search.Col(schema.ArtifactsUpdatedAt),
			artifact.OrderScannedAt: search.Col(schema.ArtifactsScannedAt),
			artifact.OrderName:      search.Col(schema.ArtifactsName),
			artifact.OrderType:      search.Col(schema.ArtifactsType),
		},
	}
	s.rows = artifactRows{s: s}
	return s, nil
}

// artifactColumns are the columns artifactScanner reads, in order.
func artifactColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.ArtifactsID, schema.ArtifactsType, schema.ArtifactsName, schema.ArtifactsRegistryID,
		schema.ArtifactsSourceRegistryType, schema.ArtifactsSourceRegistryID, schema.ArtifactsDescription,
		schema.ArtifactsReadonly, schema.ArtifactsExtra, schema.ArtifactsState, schema.ArtifactsDeletedAt,
		schema.ArtifactsScannedAt, schema.ArtifactsCreatedAt, schema.ArtifactsUpdatedAt,
	}
}

// artifactScanner reads a row of artifacts.
type artifactScanner struct{}

func (artifactScanner) Scan(r search.Row) (artifact.Artifact, error) {
	var v artifact.Artifact
	var state string
	var extra []byte
	if err := r.Scan(&v.ID, &v.Type, &v.Name, &v.RegistryID, &v.SourceRegistryType, &v.SourceRegistryID, &v.Description,
		&v.Readonly, &extra, &state, &v.DeletedAt, &v.ScannedAt, &v.CreatedAt, &v.UpdatedAt); err != nil {
		return artifact.Artifact{}, err
	}
	v.Extra = json.RawMessage(extra)
	v.State = lifecycle.State(state)
	return v, nil
}

// toArtifact converts a row of a query.
func toArtifact(r sqlgen.GetArtifactRow) artifact.Artifact {
	v := artifact.Artifact{
		ID:         r.ID,
		Type:       r.Type,
		Name:       r.Name,
		RegistryID: r.RegistryID,
		Readonly:   r.Readonly,
		Extra:      json.RawMessage(r.Extra),
		State:      lifecycle.State(r.State),
		ScannedAt:  r.ScannedAt.Time,
		CreatedAt:  r.CreatedAt.Time,
		UpdatedAt:  r.UpdatedAt.Time,
	}
	if r.SourceRegistryType.Valid {
		v.SourceRegistryType = &r.SourceRegistryType.String
	}
	if r.SourceRegistryID.Valid {
		id := r.SourceRegistryID.UUID
		v.SourceRegistryID = &id
	}
	if r.Description.Valid {
		v.Description = &r.Description.String
	}
	if r.DeletedAt.Valid {
		t := r.DeletedAt.Time
		v.DeletedAt = &t
	}
	return v
}

// registryUUIDs are the ids of registries as the uuids of a query.
func registryUUIDs(ids []entity.ArtifactRegistryID) []uuid.UUID {
	out := make([]uuid.UUID, len(ids))
	for i, id := range ids {
		out[i] = id.UUID()
	}
	return out
}
