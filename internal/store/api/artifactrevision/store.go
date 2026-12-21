package artifactrevisionstore

import (
	"encoding/json"
	"errors"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/artifactregistry"
	"github.com/lablup/backend.ai/internal/domain/artifactrevision"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/store/api/artifactrevision/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	Pools     *db.Pools
	Gate      *rbacstore.Gate
	Audit     audit.Recorder
	History   *history.Writer
	Positions *writepos.Recorder
	// Wakeup is told after the commit of a request that a reconciler has to act on.
	Wakeup standard.Waker
	// Extensions are the entity extensions of the registry types.
	Extensions *artifactregistry.Extensions
}

// Store runs the operations of the artifact revision. Build it with New.
type Store struct {
	std      standard.Env
	gate     *rbacstore.Gate
	history  *history.Writer
	exts     *artifactregistry.Extensions
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[artifactrevision.Revision]
	orders   search.OrderMap[artifactrevision.OrderField]
}

// New returns the Store. It builds the sqlc queries and the searcher of the table.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("artifact revision store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("artifact revision store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("artifact revision store: Audit is required")
	case d.History == nil:
		return nil, errors.New("artifact revision store: History is required")
	case d.Positions == nil:
		return nil, errors.New("artifact revision store: Positions is required")
	case d.Wakeup == nil:
		return nil, errors.New("artifact revision store: Wakeup is required")
	case d.Extensions == nil:
		return nil, errors.New("artifact revision store: Extensions is required")
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.ArtifactRevisions,
		Entity:    artifactrevision.Type(),
		ID:        schema.ArtifactRevisionsID,
		CreatedAt: schema.ArtifactRevisionsCreatedAt,
	})
	if err != nil {
		return nil, err
	}
	env := pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions}
	return &Store{
		std:      standard.Env{Pipeline: env, History: d.History, Wakeup: d.Wakeup},
		gate:     d.Gate,
		history:  d.History,
		exts:     d.Extensions,
		q:        sqlgen.New(),
		spec:     spec,
		searcher: search.New(spec, revisionScanner{}),
		orders: search.OrderMap[artifactrevision.OrderField]{
			artifactrevision.OrderCreatedAt: search.Col(schema.ArtifactRevisionsCreatedAt),
			artifactrevision.OrderUpdatedAt: search.Col(schema.ArtifactRevisionsUpdatedAt),
			artifactrevision.OrderState:     search.Col(schema.ArtifactRevisionsState),
			artifactrevision.OrderVersion:   search.Col(schema.ArtifactRevisionsVersion),
			artifactrevision.OrderSizeBytes: search.Col(schema.ArtifactRevisionsSizeBytes),
		},
	}, nil
}

// revisionColumns are the columns revisionScanner reads, in order.
func revisionColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.ArtifactRevisionsID, schema.ArtifactRevisionsArtifactID, schema.ArtifactRevisionsVersion,
		schema.ArtifactRevisionsReadme, schema.ArtifactRevisionsSizeBytes, schema.ArtifactRevisionsDigest,
		schema.ArtifactRevisionsDesiredState, schema.ArtifactRevisionsState, schema.ArtifactRevisionsRemoteState,
		schema.ArtifactRevisionsRemoteRevisionID, schema.ArtifactRevisionsImportID,
		schema.ArtifactRevisionsTargetVfolderID, schema.ArtifactRevisionsStoragePrefix,
		schema.ArtifactRevisionsStorageNamespaceID, schema.ArtifactRevisionsVerificationResult,
		schema.ArtifactRevisionsSourceCreatedAt, schema.ArtifactRevisionsSourceUpdatedAt,
		schema.ArtifactRevisionsCreatedAt, schema.ArtifactRevisionsUpdatedAt,
	}
}

// revisionScanner reads a row of artifact_revisions.
type revisionScanner struct{}

func (revisionScanner) Scan(r search.Row) (artifactrevision.Revision, error) {
	var (
		id           uuid.UUID
		v            artifactrevision.Revision
		desired      *string
		state        string
		remote       *string
		remoteRev    uuid.NullUUID
		importID     uuid.NullUUID
		target       uuid.NullUUID
		namespace    uuid.NullUUID
		verification []byte
	)
	if err := r.Scan(&id, &v.ArtifactID, &v.Version, &v.Readme, &v.SizeBytes, &v.Digest, &desired, &state, &remote,
		&remoteRev, &importID, &target, &v.StoragePrefix, &namespace, &verification,
		&v.SourceCreatedAt, &v.SourceUpdatedAt, &v.CreatedAt, &v.UpdatedAt); err != nil {
		return artifactrevision.Revision{}, err
	}
	v.ID = entity.NewFieldID[entity.ArtifactRevisionKind](id)
	if desired != nil {
		v.DesiredState = artifactrevision.DesiredState(*desired)
	}
	v.State = artifactrevision.State(state)
	if remote != nil {
		rs := artifactrevision.RemoteState(*remote)
		v.RemoteState = &rs
	}
	if remoteRev.Valid {
		u := remoteRev.UUID
		v.RemoteRevisionID = &u
	}
	if importID.Valid {
		u := importID.UUID
		v.ImportID = &u
	}
	if target.Valid {
		t := entity.NewID[entity.VFolderKind](target.UUID)
		v.TargetVFolderID = &t
	}
	if namespace.Valid {
		n := entity.NewID[entity.StorageNamespaceKind](namespace.UUID)
		v.StorageNamespaceID = &n
	}
	v.VerificationResult = json.RawMessage(verification)
	return v, nil
}

// toRevision converts a row of a query.
func toRevision(r sqlgen.GetArtifactRevisionRow) artifactrevision.Revision {
	v := artifactrevision.Revision{
		ID:                 entity.NewFieldID[entity.ArtifactRevisionKind](r.ID),
		ArtifactID:         r.ArtifactID,
		Version:            r.Version,
		State:              artifactrevision.State(r.State),
		TargetVFolderID:    r.TargetVfolderID,
		StorageNamespaceID: r.StorageNamespaceID,
		VerificationResult: json.RawMessage(r.VerificationResult),
		CreatedAt:          r.CreatedAt.Time,
		UpdatedAt:          r.UpdatedAt.Time,
	}
	if r.Readme.Valid {
		v.Readme = &r.Readme.String
	}
	if r.SizeBytes.Valid {
		v.SizeBytes = &r.SizeBytes.Int64
	}
	if r.Digest.Valid {
		v.Digest = &r.Digest.String
	}
	if r.DesiredState.Valid {
		v.DesiredState = artifactrevision.DesiredState(r.DesiredState.String)
	}
	if r.RemoteState.Valid {
		rs := artifactrevision.RemoteState(r.RemoteState.String)
		v.RemoteState = &rs
	}
	if r.RemoteRevisionID.Valid {
		u := r.RemoteRevisionID.UUID
		v.RemoteRevisionID = &u
	}
	if r.ImportID.Valid {
		u := r.ImportID.UUID
		v.ImportID = &u
	}
	if r.StoragePrefix.Valid {
		v.StoragePrefix = &r.StoragePrefix.String
	}
	if r.SourceCreatedAt.Valid {
		t := r.SourceCreatedAt.Time
		v.SourceCreatedAt = &t
	}
	if r.SourceUpdatedAt.Valid {
		t := r.SourceUpdatedAt.Time
		v.SourceUpdatedAt = &t
	}
	return v
}

// uuids are the ids of revisions as the uuids of a query.
func uuids(ids []entity.ArtifactRevisionID) []uuid.UUID {
	out := make([]uuid.UUID, len(ids))
	for i, id := range ids {
		out[i] = id.UUID()
	}
	return out
}
