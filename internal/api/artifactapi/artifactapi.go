// Package artifactapi holds what the REST handlers and the GraphQL resolvers of the artifact
// registry, the artifact and the artifact revision share: the operations they call and the
// errors of a request that breaks a rule the schema cannot state.
package artifactapi

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/artifact"
	"github.com/lablup/backend.ai/internal/domain/artifactregistry"
	"github.com/lablup/backend.ai/internal/domain/artifactrevision"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// RegistryOps are the operations of the artifact registry the API calls. The store methods
// document the permission and the failures of each.
type RegistryOps interface {
	Create(ctx context.Context, in artifactregistry.CreateInput) (artifactregistry.Registry, error)
	Get(ctx context.Context, id entity.ArtifactRegistryID) (artifactregistry.Registry, error)
	BulkGet(ctx context.Context, ids []entity.ArtifactRegistryID) (query.Partial[entity.ArtifactRegistryID, artifactregistry.Registry], error)
	Update(ctx context.Context, id entity.ArtifactRegistryID, in artifactregistry.UpdateInput) (artifactregistry.Registry, error)
	PartialBulkUpdate(ctx context.Context, items []artifactregistry.UpdateItem) (query.Partial[entity.ArtifactRegistryID, artifactregistry.Registry], error)
	Purge(ctx context.Context, id entity.ArtifactRegistryID) (artifactregistry.Registry, error)
	PartialBulkPurge(ctx context.Context, ids []entity.ArtifactRegistryID) (query.Partial[entity.ArtifactRegistryID, artifactregistry.Registry], error)
	GlobalSearch(ctx context.Context, in artifactregistry.SearchInput) (query.Result[artifactregistry.Registry], error)
	GlobalAggregate(ctx context.Context, in artifactregistry.AggregateInput) (query.AggregateResult, error)
	Types(ctx context.Context) ([]artifactregistry.TypeInfo, error)
	RequestScan(ctx context.Context, in artifactregistry.ScanInput) (artifactregistry.Scan, error)
	GetScan(ctx context.Context, id entity.ArtifactRegistryScanID) (artifactregistry.Scan, error)
	BulkGetScans(ctx context.Context, ids []entity.ArtifactRegistryScanID) (query.Partial[entity.ArtifactRegistryScanID, artifactregistry.Scan], error)
	ListScans(ctx context.Context, in artifactregistry.ScanListInput) (query.Partial[entity.ArtifactRegistryID, artifactregistry.ScanList], error)
}

// ArtifactOps are the operations of the artifact the API calls.
type ArtifactOps interface {
	Get(ctx context.Context, id entity.ArtifactID) (artifact.Artifact, error)
	BulkGet(ctx context.Context, ids []entity.ArtifactID) (query.Partial[entity.ArtifactID, artifact.Artifact], error)
	Update(ctx context.Context, id entity.ArtifactID, in artifact.UpdateInput) (artifact.Artifact, error)
	PartialBulkUpdate(ctx context.Context, items []artifact.UpdateItem) (query.Partial[entity.ArtifactID, artifact.Artifact], error)
	SoftDelete(ctx context.Context, id entity.ArtifactID) (artifact.Artifact, error)
	Restore(ctx context.Context, id entity.ArtifactID) (artifact.Artifact, error)
	PartialBulkSoftDelete(ctx context.Context, ids []entity.ArtifactID) (query.Partial[entity.ArtifactID, artifact.Artifact], error)
	PartialBulkRestore(ctx context.Context, ids []entity.ArtifactID) (query.Partial[entity.ArtifactID, artifact.Artifact], error)
	Purge(ctx context.Context, id entity.ArtifactID) (artifact.Artifact, error)
	PartialBulkPurge(ctx context.Context, ids []entity.ArtifactID) (query.Partial[entity.ArtifactID, artifact.Artifact], error)
	GlobalSearch(ctx context.Context, in artifact.SearchInput) (query.Result[artifact.Artifact], error)
	GlobalAggregate(ctx context.Context, in artifact.AggregateInput) (query.AggregateResult, error)
	ListByRegistry(ctx context.Context, in artifact.RegistryListInput) (query.Partial[entity.ArtifactRegistryID, artifact.RegistryList], error)
}

// RevisionOps are the operations of the artifact revision the API calls.
type RevisionOps interface {
	Get(ctx context.Context, id entity.ArtifactRevisionID) (artifactrevision.Revision, error)
	BulkGet(ctx context.Context, ids []entity.ArtifactRevisionID) (query.Partial[entity.ArtifactRevisionID, artifactrevision.Revision], error)
	Import(ctx context.Context, id entity.ArtifactRevisionID, in artifactrevision.ImportInput) (artifactrevision.Revision, error)
	PartialBulkImport(ctx context.Context, items []artifactrevision.ImportItem) (query.Partial[entity.ArtifactRevisionID, artifactrevision.Revision], error)
	Cancel(ctx context.Context, id entity.ArtifactRevisionID) (artifactrevision.Revision, error)
	Cleanup(ctx context.Context, id entity.ArtifactRevisionID) (artifactrevision.Revision, error)
	PartialBulkCleanup(ctx context.Context, ids []entity.ArtifactRevisionID) (query.Partial[entity.ArtifactRevisionID, artifactrevision.Revision], error)
	Approve(ctx context.Context, id entity.ArtifactRevisionID) (artifactrevision.Revision, error)
	Reject(ctx context.Context, id entity.ArtifactRevisionID) (artifactrevision.Revision, error)
	GlobalSearch(ctx context.Context, in artifactrevision.SearchInput) (query.Result[artifactrevision.Revision], error)
	ListByArtifact(ctx context.Context, in artifactrevision.ArtifactListInput) (query.Partial[entity.ArtifactID, artifactrevision.ArtifactList], error)
}

// UnsupportedIncludeEmpty is the message of an enum group that sets includeEmpty.
const UnsupportedIncludeEmpty = "includeEmpty of a group is not supported"

// UnsupportedRelation is the message of a filter on a relation the search does not read.
const UnsupportedRelation = "a condition on a relation or on settings is not supported"

// RegistryInvalidFilter is the error of a filter operator the registry search does not support.
func RegistryInvalidFilter(msg string) error {
	return errcode.NewEntity(artifactregistry.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

// ArtifactInvalidFilter is RegistryInvalidFilter for the artifact.
func ArtifactInvalidFilter(msg string) error {
	return errcode.NewEntity(artifact.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

// RevisionInvalidFilter is RegistryInvalidFilter for the artifact revision.
func RevisionInvalidFilter(msg string) error {
	return errcode.NewField(artifactrevision.OwnerType(), "revision", errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

// RegistryInvalidInput is the error of a request whose input breaks a rule the schema cannot state.
func RegistryInvalidInput(op errcode.Operation, msg string) error {
	return errcode.NewEntity(artifactregistry.Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// FailureMessage is the reason of an item of a partial bulk operation that failed: the
// message of a 4xx error and the title of a 5xx error, as the problem response shows.
func FailureMessage(err error) string {
	status, body := problem.Of(err)
	if status >= http.StatusInternalServerError || body.Msg == "" {
		return body.Title
	}
	return body.Msg
}
